package archive

import (
	"context"
	"errors"
	"strings"
	"time"
)

type Group struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	SourceKind      string `json:"source_kind"`
	CollectionState string `json:"collection_state"`
}

type Member struct {
	ID             int64   `json:"id"`
	OriginalFileID int64   `json:"original_file_id"`
	ConfirmedAt    string  `json:"confirmed_at"`
	EndedAt        *string `json:"ended_at"`
}

// 档案由用户明确登记；目录名称、标签及字节重复不决定来源身份。
func (s *Store) CreateGroup(ctx context.Context, name string) (Group, error) {
	return createGroup(ctx, s.db, name)
}

func createGroup(ctx context.Context, db releaseWriter, name string) (Group, error) {
	g := Group{Name: strings.TrimSpace(name), SourceKind: "unknown", CollectionState: "unknown"}
	if g.Name == "" || len(g.Name) > 4096 {
		return g, errors.New("档案名称无效")
	}
	res, err := db.ExecContext(ctx, "INSERT INTO archive(name,created_at) VALUES(?,?)", g.Name, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return g, err
	}
	g.ID, err = res.LastInsertId()
	return g, err
}

// 成员绑定登记身份而非路径；同路径新文件不会继承旧档案关系。
// 重复添加幂等，解除关系保留历史；不触碰原件。
func (s *Store) AddMember(ctx context.Context, groupID, fileID int64) error {
	return s.AddMembers(ctx, groupID, []int64{fileID})
}

// AddMembers 只接受人工确认的明确 ID 清单，不按目录自动关联。
// 一次有界事务：任一 ID 无效则整批回滚。
func (s *Store) AddMembers(ctx context.Context, groupID int64, fileIDs []int64) error {
	if groupID <= 0 || len(fileIDs) < 1 || len(fileIDs) > 500 {
		return errors.New("档案 ID 或批量成员数量无效")
	}
	for _, id := range fileIDs {
		if id <= 0 {
			return errors.New("文件 ID 无效")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	for _, id := range fileIDs {
		_, err = tx.ExecContext(ctx, "INSERT INTO archive_member(archive_id,original_file_id,confirmed_at) VALUES(?,?,?) ON CONFLICT(archive_id,original_file_id) WHERE ended_at IS NULL DO NOTHING", groupID, id, stamp)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) RemoveMember(ctx context.Context, groupID, fileID int64) error {
	res, err := s.db.ExecContext(ctx, "UPDATE archive_member SET ended_at=? WHERE archive_id=? AND original_file_id=? AND ended_at IS NULL", time.Now().UTC().Format(time.RFC3339Nano), groupID, fileID)
	if err != nil {
		return err
	}
	return exactlyOne(res)
}

// EndMember 解除明确选中的关系记录，而非该文件后来重建的关系。
func (s *Store) EndMember(ctx context.Context, groupID, memberID int64) error {
	res, err := s.db.ExecContext(ctx, "UPDATE archive_member SET ended_at=? WHERE archive_id=? AND id=? AND ended_at IS NULL", time.Now().UTC().Format(time.RFC3339Nano), groupID, memberID)
	if err != nil {
		return err
	}
	return exactlyOne(res)
}

func (s *Store) Groups(ctx context.Context, after int64, limit int) ([]Group, error) {
	if after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("分页参数无效")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,source_kind,collection_state FROM archive WHERE id>? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Group, 0)
	for rows.Next() {
		var g Group
		if err = rows.Scan(&g.ID, &g.Name, &g.SourceKind, &g.CollectionState); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

const additionalSourceCondition = `EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id
			WHERE m.archive_id=a.id AND m.ended_at IS NULL AND v.format IN ('flac','wav','ape'))
		AND EXISTS(SELECT 1 FROM archive_release_link ar WHERE ar.archive_id=a.id AND ar.ended_at IS NULL
			AND NOT EXISTS(SELECT 1 FROM track_asset_link l JOIN archive_member m ON m.id=l.archive_member_id
				WHERE l.archive_release_link_id=ar.id AND l.ended_at IS NULL AND m.ended_at IS NULL AND m.archive_id=a.id)
			AND EXISTS(SELECT 1 FROM archive_release_link other JOIN track_asset_link l ON l.archive_release_link_id=other.id
				JOIN archive_member m ON m.id=l.archive_member_id AND m.archive_id=other.archive_id
				WHERE other.release_id=ar.release_id AND other.archive_id<>a.id AND other.ended_at IS NULL
					AND l.ended_at IS NULL AND m.ended_at IS NULL))`

// PendingGroups 按当前登记事实分页；不扫描、不判断现场可用性，不把未知持有等同于未识别。
func (s *Store) PendingGroups(ctx context.Context, kind string, after int64, limit int) ([]Group, error) {
	if after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("分页参数无效")
	}
	var condition string
	switch kind {
	case "unidentified":
		condition = `NOT EXISTS(SELECT 1 FROM archive_release_link ar WHERE ar.archive_id=a.id AND ar.ended_at IS NULL)`
	case "additional_source":
		condition = additionalSourceCondition
	default:
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT a.id,a.name,a.source_kind,a.collection_state FROM archive a WHERE a.id>? AND "+condition+" ORDER BY a.id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Group, 0)
	for rows.Next() {
		var g Group
		if err = rows.Scan(&g.ID, &g.Name, &g.SourceKind, &g.CollectionState); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) Members(ctx context.Context, groupID, after int64, limit int) ([]Member, error) {
	if groupID <= 0 || after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("参数无效")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,original_file_id,confirmed_at,ended_at FROM archive_member WHERE archive_id=? AND id>? ORDER BY id LIMIT ?", groupID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Member, 0)
	for rows.Next() {
		var m Member
		if err = rows.Scan(&m.ID, &m.OriginalFileID, &m.ConfirmedAt, &m.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MemberEvidence presents only registered evidence. A representative location is
// not a selected source; multiple locations remain explicitly ambiguous.
type MemberEvidence struct {
	Member
	LocationCount    int64  `json:"location_count"`
	StorageID        int64  `json:"storage_id"`
	RelativePath     string `json:"relative_path"`
	Format           string `json:"format"`
	Size             int64  `json:"size"`
	ObservationState string `json:"observation_state"`
}

func (s *Store) MemberEvidencePage(ctx context.Context, groupID, after int64, limit int) ([]MemberEvidence, error) {
	if groupID <= 0 || after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("参数无效")
	}
	// Resolve only the requested page. The content-version and binding indexes
	// bound the location lookup to the member's registered identity.
	rows, err := s.db.QueryContext(ctx, `WITH page AS (
		SELECT id, original_file_id, confirmed_at, ended_at FROM archive_member
		WHERE archive_id=? AND id>? ORDER BY id LIMIT ?
	), locations AS (
		SELECT p.id AS member_id, l.storage_id,l.relative_path, v.format, v.byte_length, b.observation_state,
			COUNT(*) OVER (PARTITION BY p.id) AS location_count,
			ROW_NUMBER() OVER (PARTITION BY p.id ORDER BY l.id) AS rn
		FROM page p
		JOIN content_version v ON v.original_file_id=p.original_file_id
		JOIN location_binding b ON b.version_id=v.id AND b.ended_at IS NULL
		JOIN file_location l ON l.id=b.location_id AND l.retired_at IS NULL
	)
	SELECT p.id,p.original_file_id,p.confirmed_at,p.ended_at,
		COALESCE(l.location_count,0),COALESCE(l.storage_id,0),COALESCE(l.relative_path,''),COALESCE(l.format,''),
		COALESCE(l.byte_length,0),COALESCE(l.observation_state,'')
	FROM page p LEFT JOIN locations l ON l.member_id=p.id AND l.rn=1 ORDER BY p.id`, groupID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MemberEvidence, 0)
	for rows.Next() {
		var m MemberEvidence
		if err = rows.Scan(&m.ID, &m.OriginalFileID, &m.ConfirmedAt, &m.EndedAt, &m.LocationCount, &m.StorageID, &m.RelativePath, &m.Format, &m.Size, &m.ObservationState); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
