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
