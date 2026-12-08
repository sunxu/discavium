package archive

import (
	"context"
	"strings"
)

// 仅供问题页展示的当前登记资料，不属于已发布快照的冻结事实。
type VirtualIssueIdentity struct {
	ReleaseTitle string  `json:"release_title"`
	DiscNumber   *int64  `json:"disc_number"`
	DiscRaw      *string `json:"disc_raw_number"`
	TrackNumber  *int64  `json:"track_number"`
	TrackRaw     *string `json:"track_raw_number"`
	TrackTitle   *string `json:"track_title"`
}

type VirtualIssueDisplay struct {
	VirtualIssue
	Current *VirtualIssueIdentity `json:"current,omitempty"`
}

// 只读取当前问题页的登记身份；不修改快照、问题原因、游标或投影。
func (s *Store) DescribeVirtualIssues(ctx context.Context, issues []VirtualIssue) ([]VirtualIssueDisplay, error) {
	if len(issues) > 500 {
		return nil, ErrInvalidReleaseData
	}
	out := make([]VirtualIssueDisplay, len(issues))
	if len(issues) == 0 {
		return out, nil
	}
	args := make([]any, len(issues))
	for i, issue := range issues {
		args[i] = issue.TrackID
		out[i].VirtualIssue = issue
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,r.title,d.number,d.raw_number,t.number,t.raw_number,t.title
FROM release_track t JOIN disc d ON d.id=t.disc_id JOIN release r ON r.id=d.release_id
WHERE t.id IN (`+strings.Repeat("?,", len(args)-1)+`?)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	identities := make(map[int64]*VirtualIssueIdentity, len(issues))
	for rows.Next() {
		var id int64
		v := new(VirtualIssueIdentity)
		if err := rows.Scan(&id, &v.ReleaseTitle, &v.DiscNumber, &v.DiscRaw, &v.TrackNumber, &v.TrackRaw, &v.TrackTitle); err != nil {
			return nil, err
		}
		identities[id] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Current = identities[out[i].TrackID]
	}
	return out, nil
}
