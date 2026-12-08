package musicbrainz

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// 缓存仅存在于当前进程，独立于已采用资料。失败不是空结果，不缓存错误。
// 保存序列化后的白名单值，避免调用者修改缓存对象。
const (
	cacheEntries = 64
	cacheBytes   = 16 << 20
	searchTTL    = 10 * time.Minute
	emptyTTL     = time.Minute
	detailTTL    = time.Hour
)

type SourceResult[T any] struct {
	Value     T      `json:"value"`
	FetchedAt string `json:"fetched_at"`
	Cached    bool   `json:"cached"`
}

type cacheEntry struct {
	raw     []byte
	fetched time.Time
	expires time.Time
}

type queryClient interface {
	Search(context.Context, SearchQuery) (SearchResult, error)
	Lookup(context.Context, string) (Release, error)
}

// Service 由本机管理服务持有；禁用会取消在途查询、清空缓存及失效旧结果。
type Service struct {
	mu      sync.Mutex
	client  queryClient
	session context.Context
	cancel  context.CancelFunc
	busy    bool
	entries map[string]cacheEntry
	bytes   int
	now     func() time.Time
}

type ServiceStatus struct {
	Enabled      bool `json:"enabled"`
	Busy         bool `json:"busy"`
	CacheEntries int  `json:"cache_entries"`
	CacheBytes   int  `json:"cache_bytes"`
}

func NewService() *Service {
	return &Service{entries: make(map[string]cacheEntry), now: time.Now}
}

// NewDefaultService 创建默认可用的应用客户端；构造不发送 HTTP 请求。
func NewDefaultService(version string) (*Service, error) {
	s := NewService()
	if err := s.Enable(version, "https://github.com/sunxu/discavium/issues"); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) Status() ServiceStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(s.now())
	return ServiceStatus{s.client != nil, s.busy, len(s.entries), s.bytes}
}

func (s *Service) Enable(version, contact string) error {
	client, err := NewClient(true, version, contact)
	if err != nil {
		return err
	}
	s.enable(client)
	return nil
}

func (s *Service) enable(client queryClient) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		return
	}
	s.client = client
	s.session, s.cancel = context.WithCancel(context.Background())
}

func (s *Service) Disable() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.client, s.session, s.cancel = nil, nil, nil
	s.entries = make(map[string]cacheEntry)
	s.bytes = 0
	// 在途旧查询完成前保留槽位，不因禁用/启用而叠加外部请求。
}

func (s *Service) prune(now time.Time) {
	for key, entry := range s.entries {
		if !now.Before(entry.expires) {
			delete(s.entries, key)
			s.bytes -= len(entry.raw)
		}
	}
}

func (s *Service) store(key string, entry cacheEntry) {
	if len(entry.raw) > cacheBytes {
		return
	}
	for len(s.entries) >= cacheEntries || s.bytes+len(entry.raw) > cacheBytes {
		var oldest string
		for k, v := range s.entries {
			if oldest == "" || v.fetched.Before(s.entries[oldest].fetched) {
				oldest = k
			}
		}
		s.bytes -= len(s.entries[oldest].raw)
		delete(s.entries, oldest)
	}
	s.entries[key] = entry
	s.bytes += len(entry.raw)
}

func load[T any](ctx context.Context, s *Service, key string, fetch func(context.Context, queryClient) (T, time.Duration, error)) (SourceResult[T], error) {
	var out SourceResult[T]
	s.mu.Lock()
	if s.client == nil {
		s.mu.Unlock()
		return out, &Error{Kind: Disabled}
	}
	if ctx.Err() != nil {
		s.mu.Unlock()
		return out, &Error{Kind: Canceled}
	}
	s.prune(s.now())
	if entry, ok := s.entries[key]; ok {
		s.mu.Unlock()
		if err := json.Unmarshal(entry.raw, &out.Value); err != nil {
			return SourceResult[T]{}, &Error{Kind: Malformed}
		}
		out.FetchedAt, out.Cached = entry.fetched.UTC().Format(time.RFC3339Nano), true
		return out, nil
	}
	if s.busy {
		s.mu.Unlock()
		return out, &Error{Kind: Busy}
	}
	client, session := s.client, s.session
	s.busy = true
	s.mu.Unlock()
	callCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(session, cancel)
	defer cancel()
	defer stop()
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	value, ttl, err := fetch(callCtx, client)
	s.mu.Lock()
	defer s.mu.Unlock()
	if session.Err() != nil || callCtx.Err() != nil {
		return out, &Error{Kind: Canceled}
	}
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return out, &Error{Kind: Malformed}
	}
	now := s.now()
	s.prune(now)
	s.store(key, cacheEntry{raw: raw, fetched: now, expires: now.Add(ttl)})
	out.Value, out.FetchedAt = value, now.UTC().Format(time.RFC3339Nano)
	return out, nil
}

func (s *Service) Search(ctx context.Context, q SearchQuery) (SourceResult[SearchResult], error) {
	key, err := searchURL(q)
	if err != nil {
		return SourceResult[SearchResult]{}, err
	}
	return load(ctx, s, key, func(ctx context.Context, client queryClient) (SearchResult, time.Duration, error) {
		r, err := client.Search(ctx, q)
		ttl := searchTTL
		if len(r.Releases) == 0 {
			ttl = emptyTTL
		}
		return r, ttl, err
	})
}

func (s *Service) Lookup(ctx context.Context, id string) (SourceResult[Release], error) {
	id = strings.TrimSpace(id)
	if !validID(id) {
		return SourceResult[Release]{}, &Error{Kind: Invalid}
	}
	return load(ctx, s, "detail:"+id, func(ctx context.Context, client queryClient) (Release, time.Duration, error) {
		r, err := client.Lookup(ctx, id)
		return r, detailTTL, err
	})
}

// WithCachedDetail 只使用当前授权会话中尚未过期的可信详情，不联网。
// 在短确认事务内保持会话锁，禁用与确认具有明确顺序；不得在回调中发网络请求。
func (s *Service) WithCachedDetail(ctx context.Context, id string, use func(SourceResult[Release]) error) error {
	if !validID(id) {
		return &Error{Kind: Invalid}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return &Error{Kind: Canceled}
	}
	if s.client == nil {
		return &Error{Kind: Disabled}
	}
	s.prune(s.now())
	entry, ok := s.entries["detail:"+id]
	if !ok {
		return &Error{Kind: Review}
	}
	var out SourceResult[Release]
	if err := json.Unmarshal(entry.raw, &out.Value); err != nil || out.Value.ID != id || !out.Value.ValidCore() {
		return &Error{Kind: Malformed}
	}
	out.FetchedAt, out.Cached = entry.fetched.UTC().Format(time.RFC3339Nano), true
	return use(out)
}
