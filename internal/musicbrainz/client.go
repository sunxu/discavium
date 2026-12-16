// Package musicbrainz 仅处理已批准的核心文字资料，不写入本地业务事实。
package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/sunxu/discavium/internal/externalid"
)

const endpoint = "https://musicbrainz.org/ws/2/"
const maxBody = 4 << 20

type ErrorKind string

const (
	Invalid     ErrorKind = "invalid"
	Disabled    ErrorKind = "disabled"
	Busy        ErrorKind = "busy"
	Unavailable ErrorKind = "unavailable"
	RateLimited ErrorKind = "rate_limited"
	Permission  ErrorKind = "permission"
	Review      ErrorKind = "source_review"
	Malformed   ErrorKind = "malformed"
	Transport   ErrorKind = "transport"
	Canceled    ErrorKind = "canceled"
)

type Error struct {
	Kind   ErrorKind
	Status int
}

func (e *Error) Error() string {
	// 不回显外部正文、请求查询或私人输入。
	return fmt.Sprintf("MusicBrainz: %s (HTTP %d)", e.Kind, e.Status)
}

// 全进程共享请求起始间隔；取消的等待不占用未来请求名额。
type limiter struct {
	mu   sync.Mutex
	next time.Time
}

func (l *limiter) wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		now := time.Now()
		delay := l.next.Sub(now)
		if delay <= 0 {
			l.next = now.Add(time.Second)
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		if err := sleep(ctx, delay); err != nil {
			return err
		}
	}
}

var sharedLimiter limiter

type Client struct {
	http  *http.Client
	agent string
	wait  func(context.Context) error
	pause func(context.Context, time.Duration) error
}

// NewClient 构造客户端不发起请求；联系入口须为明确 HTTPS URL。
// 当前增量不注册后台任务或自动读取原始档案。
func NewClient(enabled bool, version, contact string) (*Client, error) {
	if !enabled {
		return nil, &Error{Kind: Disabled}
	}
	u, err := url.Parse(contact)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!validText(version, 64) || !validText(contact, 512) || strings.ContainsAny(version, " ()/") {
		return nil, &Error{Kind: Invalid}
	}
	return &Client{
		http:  &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		agent: "Discavium/" + version + " (" + contact + ")",
		wait:  sharedLimiter.wait,
		pause: sleep,
	}, nil
}

func validText(v string, limit int) bool {
	return strings.TrimSpace(v) != "" && len(v) <= limit && !strings.ContainsFunc(v, unicode.IsControl)
}

type SearchQuery struct {
	Title     string
	Artist    string
	Catalog   string
	Barcode   string
	GroupMBID string
	Offset    int
}

func lucene(v string) string {
	// 用户值只进入带引号的字段，不允许自定义 Lucene 表达式。
	var out strings.Builder
	for _, r := range v {
		if strings.ContainsRune(`+-&|!(){}[]^"~*?:\/`, r) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return "\"" + out.String() + "\""
}

func searchURL(q SearchQuery) (string, error) {
	if q.GroupMBID != "" {
		if !validID(q.GroupMBID) || q.Offset < 0 || q.Offset > 1000000 || q.Title != "" || q.Artist != "" || q.Catalog != "" || q.Barcode != "" {
			return "", &Error{Kind: Invalid}
		}
		values := url.Values{"fmt": {"json"}, "release-group": {q.GroupMBID}, "inc": {"artist-credits+labels+media+release-groups"}, "limit": {"20"}, "offset": {strconv.Itoa(q.Offset)}}
		return endpoint + "release?" + values.Encode(), nil
	}
	if q.Offset < 0 || q.Offset > 1000 {
		return "", &Error{Kind: Invalid}
	}
	parts := []string{}
	for _, field := range []struct{ key, value string }{{"release", q.Title}, {"artist", q.Artist}, {"catno", q.Catalog}, {"barcode", q.Barcode}} {
		value := strings.TrimSpace(field.value)
		if value == "" {
			continue
		}
		if !validText(value, 256) {
			return "", &Error{Kind: Invalid}
		}
		parts = append(parts, field.key+":"+lucene(value))
	}
	if len(parts) == 0 {
		return "", &Error{Kind: Invalid}
	}
	v := url.Values{"fmt": {"json"}, "query": {strings.Join(parts, " AND ")}, "limit": {"20"}, "offset": {strconv.Itoa(q.Offset)}}
	return endpoint + "release?" + v.Encode(), nil
}

func validID(id string) bool {
	return externalid.ValidMusicBrainzID(id)
}

func (c *Client) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	var out SearchResult
	u, err := searchURL(q)
	if err != nil {
		return out, err
	}
	if q.GroupMBID != "" {
		var page struct {
			Count    *int            `json:"release-count"`
			Offset   *int            `json:"release-offset"`
			Releases []SearchRelease `json:"releases"`
		}
		if err = c.get(ctx, u, &page); err != nil {
			return SearchResult{}, err
		}
		out = SearchResult{Count: page.Count, Offset: page.Offset, Releases: page.Releases}
	} else if err = c.get(ctx, u, &out); err != nil {
		return SearchResult{}, err
	}
	if out.Count == nil || out.Offset == nil || *out.Count < 0 || *out.Offset != q.Offset || out.Releases == nil || len(out.Releases) > 20 {
		return SearchResult{}, &Error{Kind: Malformed}
	}
	if q.GroupMBID != "" && (q.Offset+len(out.Releases) > *out.Count || len(out.Releases) == 0 && q.Offset < *out.Count) {
		return SearchResult{}, &Error{Kind: Malformed}
	}
	seen := map[string]bool{}
	for _, r := range out.Releases {
		if !validRelease(r.Release) || q.GroupMBID != "" && r.ReleaseGroup != nil && r.ReleaseGroup.ID != q.GroupMBID || seen[r.ID] || r.Score != nil && (*r.Score < 0 || *r.Score > 100) {
			return SearchResult{}, &Error{Kind: Malformed}
		}
		seen[r.ID] = true
	}
	return out, nil
}

func (c *Client) Lookup(ctx context.Context, id string) (Release, error) {
	var out Release
	if !validID(id) {
		return out, &Error{Kind: Invalid}
	}
	q := url.Values{"fmt": {"json"}, "inc": {"artist-credits+labels+recordings+release-groups+media"}}
	if err := c.get(ctx, endpoint+"release/"+id+"?"+q.Encode(), &out); err != nil {
		return Release{}, err
	}
	if out.ID != id || !validRelease(out) {
		return Release{}, &Error{Kind: Malformed}
	}
	return out, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// 过长 Retry-After 直接返回可识别失败，不提前再次请求。
func retryDelay(value string, attempt int, now time.Time) (time.Duration, bool) {
	d := time.Second << attempt
	if value == "" {
		return d, true
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds < 0 || seconds > 60 {
			return 0, false
		}
		d = max(d, time.Duration(seconds)*time.Second)
	} else if at, err := http.ParseTime(value); err == nil {
		d = max(d, at.Sub(now))
	} else {
		return 0, false
	}
	return d, d <= 60*time.Second
}

func (c *Client) get(ctx context.Context, target string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for attempt := 0; attempt < 3; attempt++ {
		if err := c.wait(ctx); err != nil {
			return &Error{Kind: Canceled}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return &Error{Kind: Invalid}
		}
		req.Header.Set("User-Agent", c.agent)
		req.Header.Set("Accept", "application/json")
		res, err := c.http.Do(req)
		var failure *Error
		var retry bool
		var after string
		if err != nil {
			if ctx.Err() != nil {
				return &Error{Kind: Canceled}
			}
			var ne net.Error
			retry = errors.As(err, &ne) && ne.Timeout()
			failure = &Error{Kind: Transport}
		} else {
			after = res.Header.Get("Retry-After")
			if res.StatusCode == http.StatusOK {
				raw, readErr := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
				res.Body.Close()
				if ctx.Err() != nil {
					return &Error{Kind: Canceled}
				}
				if readErr == nil {
					if len(raw) > maxBody || json.Unmarshal(raw, out) != nil {
						return &Error{Kind: Malformed, Status: res.StatusCode}
					}
					return nil
				}
				var ne net.Error
				retry = errors.As(readErr, &ne) && ne.Timeout()
				failure = &Error{Kind: Transport, Status: res.StatusCode}
			} else {
				res.Body.Close()
				failure = &Error{Kind: Unavailable, Status: res.StatusCode}
				switch {
				case res.StatusCode == 429:
					failure.Kind, retry = RateLimited, true
				case res.StatusCode == 503:
					retry = true
				case res.StatusCode == 401 || res.StatusCode == 403:
					failure.Kind = Permission
				case res.StatusCode == 404 || res.StatusCode >= 300 && res.StatusCode < 400:
					failure.Kind = Review
				}
			}
		}
		delay, ok := retryDelay(after, attempt, time.Now())
		if !retry || !ok || attempt == 2 {
			return failure
		}
		if err := c.pause(ctx, delay); err != nil {
			return &Error{Kind: Canceled}
		}
	}
	return &Error{Kind: Unavailable}
}
