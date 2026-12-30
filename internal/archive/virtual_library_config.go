package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunxu/discavium/internal/virtualname"
)

// VirtualLibrarySettings 只保存当前管理配置，不保存目标路径、准备结果或已挂载树。
type VirtualLibrarySettings struct {
	Strategy     string            `json:"strategy"`
	Unset        string            `json:"unset"`
	Availability string            `json:"availability"`
	ArtistID     int64             `json:"artist_id"`
	AlbumKind    string            `json:"album_kind"`
	AlbumID      int64             `json:"album_id"`
	ReleaseID    int64             `json:"release_id"`
	Holding      string            `json:"holding"`
	Naming       virtualname.Rules `json:"naming"`
}

type VirtualLibraryConfig struct {
	ID       int64                  `json:"id"`
	Revision int64                  `json:"revision"`
	Name     string                 `json:"name"`
	Settings VirtualLibrarySettings `json:"settings"`
}

func DefaultVirtualLibrarySettings() VirtualLibrarySettings {
	n, _ := virtualname.Preset("simple")
	return VirtualLibrarySettings{Strategy: "all", Unset: "all", Availability: "available", Naming: n}
}

func (v VirtualLibrarySettings) validate() error {
	if (v.Strategy != "all" && v.Strategy != "preferred") ||
		(v.Unset != "all" && v.Unset != "unique_available") ||
		(v.Availability != "available" && v.Availability != "complete") ||
		v.ArtistID < 0 || v.AlbumID < 0 || v.ReleaseID < 0 ||
		(v.AlbumKind == "" && v.AlbumID != 0) ||
		(v.AlbumKind != "" && (v.AlbumID <= 0 || v.AlbumKind != "group" && v.AlbumKind != "release")) {
		return ErrInvalidReleaseData
	}
	switch v.Holding {
	case "", "held", "not_held", "unassociated", "unknown", "former", "lost":
	default:
		return ErrInvalidReleaseData
	}
	if _, err := virtualname.CompileRules(v.Naming); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidReleaseData, err)
	}
	return nil
}

func (v VirtualLibrarySettings) releaseQuery() ReleaseQuery {
	q := ReleaseQuery{ArtistID: v.ArtistID, ID: v.ReleaseID, Holding: v.Holding}
	if v.AlbumKind == "group" {
		q.GroupID = v.AlbumID
	} else if v.AlbumKind == "release" {
		q.ID, q.Ungrouped = v.AlbumID, true
	}
	return q
}

func validateLibraryFilterIdentities(ctx context.Context, tx *sql.Tx, v VirtualLibrarySettings) error {
	for _, item := range []struct {
		id    int64
		query string
	}{
		{v.ArtistID, "SELECT EXISTS(SELECT 1 FROM artist WHERE id=?)"},
		{v.ReleaseID, "SELECT EXISTS(SELECT 1 FROM release WHERE id=?)"},
	} {
		if item.id == 0 {
			continue
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, item.query, item.id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrReleaseConflict
		}
	}
	if v.AlbumKind == "group" {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM release_group WHERE id=?)", v.AlbumID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrReleaseConflict
		}
		if v.ReleaseID > 0 {
			r, err := readRelease(ctx, tx, v.ReleaseID)
			if err != nil {
				return err
			}
			if r.GroupID == nil || *r.GroupID != v.AlbumID {
				return ErrReleaseConflict
			}
		}
	}
	if v.AlbumKind == "release" {
		r, err := readRelease(ctx, tx, v.AlbumID)
		if err != nil {
			return err
		}
		if r.GroupID != nil || v.ReleaseID > 0 && v.ReleaseID != r.ID {
			return ErrReleaseConflict
		}
	}
	// 合法零范围允许保存；不以持有或可用性拒绝明确身份。
	return nil
}

func libraryName(name string) (string, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", "", ErrInvalidReleaseData
	}
	return name, virtualname.CompareKey(name), nil
}

func scanVirtualLibraryConfig(row interface{ Scan(...any) error }) (VirtualLibraryConfig, error) {
	var c VirtualLibraryConfig
	var key, raw string
	if err := row.Scan(&c.ID, &c.Name, &key, &c.Revision, &raw); err != nil {
		return c, err
	}
	name, expectedKey, err := libraryName(c.Name)
	if err != nil || name != c.Name || key != expectedKey || c.ID <= 0 || c.Revision <= 0 {
		return VirtualLibraryConfig{}, ErrReleaseConflict
	}
	if err = json.Unmarshal([]byte(raw), &c.Settings); err != nil {
		return VirtualLibraryConfig{}, err
	}
	return c, c.Settings.validate()
}

const virtualLibraryColumns = "id,name,name_key,revision,settings_json"

func readVirtualLibraryConfig(ctx context.Context, db metadataReader, id int64) (VirtualLibraryConfig, error) {
	if id <= 0 {
		return VirtualLibraryConfig{}, ErrInvalidReleaseData
	}
	return scanVirtualLibraryConfig(db.QueryRowContext(ctx, "SELECT "+virtualLibraryColumns+" FROM virtual_library_config WHERE id=?", id))
}

func (s *Store) VirtualLibraryConfig(ctx context.Context, id int64) (VirtualLibraryConfig, error) {
	return readVirtualLibraryConfig(ctx, s.db, id)
}

func (s *Store) VirtualLibraryConfigs(ctx context.Context, after int64, limit int) ([]VirtualLibraryConfig, error) {
	if !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+virtualLibraryColumns+" FROM virtual_library_config WHERE id>? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]VirtualLibraryConfig, 0, limit)
	for rows.Next() {
		c, err := scanVirtualLibraryConfig(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func namingNamespace(n virtualname.Rules) string {
	raw, _ := json.Marshal(n)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

// SaveVirtualLibraryConfig 对当前修订执行比较写入；ID=0 才能新建。
// 保存或改名不生成音频、不发布挂载，不修改最近成功路径。
func (s *Store) SaveVirtualLibraryConfig(ctx context.Context, c VirtualLibraryConfig) (VirtualLibraryConfig, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return VirtualLibraryConfig{}, err
	}
	defer tx.Rollback()
	out, err := saveVirtualLibraryConfigTx(ctx, tx, c)
	if err != nil {
		return VirtualLibraryConfig{}, err
	}
	return out, tx.Commit()
}

func saveVirtualLibraryConfigTx(ctx context.Context, tx *sql.Tx, c VirtualLibraryConfig) (VirtualLibraryConfig, error) {
	name, key, err := libraryName(c.Name)
	if err != nil || c.ID < 0 || c.Revision < 0 || (c.ID == 0) != (c.Revision == 0) {
		return VirtualLibraryConfig{}, ErrInvalidReleaseData
	}
	if err = c.Settings.validate(); err != nil {
		return VirtualLibraryConfig{}, err
	}
	if err = validateLibraryFilterIdentities(ctx, tx, c.Settings); err != nil {
		return VirtualLibraryConfig{}, err
	}
	c.Name = name
	var conflict bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM virtual_library_config WHERE name_key=? AND id<>?)", key, c.ID).Scan(&conflict); err != nil {
		return VirtualLibraryConfig{}, err
	}
	if conflict {
		return VirtualLibraryConfig{}, ErrReleaseConflict
	}
	raw, err := json.Marshal(c.Settings)
	if err != nil {
		return VirtualLibraryConfig{}, err
	}
	if c.ID == 0 {
		res, err := tx.ExecContext(ctx, "INSERT INTO virtual_library_config(name,name_key,revision,settings_json) VALUES(?,?,1,?)", name, key, string(raw))
		if err != nil {
			return VirtualLibraryConfig{}, err
		}
		c.ID, err = res.LastInsertId()
		c.Revision = 1
		return c, err
	}
	old, err := readVirtualLibraryConfig(ctx, tx, c.ID)
	if err != nil {
		return VirtualLibraryConfig{}, err
	}
	if c.Revision != old.Revision {
		return VirtualLibraryConfig{}, ErrReleaseConflict
	}
	if old.Name == name && old.Settings == c.Settings {
		return old, nil
	}
	res, err := tx.ExecContext(ctx, "UPDATE virtual_library_config SET name=?,name_key=?,revision=revision+1,settings_json=? WHERE id=? AND revision=?", name, key, string(raw), c.ID, c.Revision)
	if err != nil {
		return VirtualLibraryConfig{}, err
	}
	if err = releaseUpdateResult(res); err != nil {
		return VirtualLibraryConfig{}, err
	}
	c.Revision++
	if old.Settings.Naming != c.Settings.Naming {
		// 模板已明确保存为新命名空间，旧稀疏分配不能复用。
		if _, err = tx.ExecContext(ctx, "DELETE FROM virtual_library_name_reservation WHERE config_id=?", c.ID); err != nil {
			return VirtualLibraryConfig{}, err
		}
	}
	return c, nil
}

func (s *Store) CopyVirtualLibraryConfig(ctx context.Context, id, expectedRevision int64) (VirtualLibraryConfig, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return VirtualLibraryConfig{}, err
	}
	defer tx.Rollback()
	c, err := readVirtualLibraryConfig(ctx, tx, id)
	if err != nil {
		return VirtualLibraryConfig{}, err
	}
	if c.Revision != expectedRevision {
		return VirtualLibraryConfig{}, ErrReleaseConflict
	}
	base := []rune(c.Name)
	if len(base) > 65 {
		base = base[:65]
	}
	c.ID, c.Revision = 0, 0
	for i := 1; i <= 100000; i++ {
		c.Name = string(base) + " 副本"
		if i > 1 {
			c.Name += fmt.Sprintf(" %d", i)
		}
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM virtual_library_config WHERE name_key=?)", virtualname.CompareKey(c.Name)).Scan(&exists); err != nil {
			return VirtualLibraryConfig{}, err
		}
		if !exists {
			out, err := saveVirtualLibraryConfigTx(ctx, tx, c)
			if err != nil {
				return VirtualLibraryConfig{}, err
			}
			return out, tx.Commit()
		}
	}
	return VirtualLibraryConfig{}, ErrReleaseConflict
}

// DeleteVirtualLibraryConfig 必须由持有实际挂载操作门的控制器调用，传入当前实际配置身份。
// 不能从选中的草稿或最近路径推断当前挂载身份。
func (s *Store) DeleteVirtualLibraryConfig(ctx context.Context, id, revision, mountedConfigID int64) error {
	if id <= 0 || revision <= 0 || mountedConfigID < 0 {
		return ErrInvalidReleaseData
	}
	if id == mountedConfigID {
		return ErrReleaseConflict
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM virtual_library_config WHERE id=? AND revision=?", id, revision)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

func (s *Store) LastVirtualLibraryMountPath(ctx context.Context) (string, error) {
	var path string
	err := s.db.QueryRowContext(ctx, "SELECT path FROM virtual_library_last_mount WHERE singleton=1").Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return MountPathIdentity(path), err
}

// RememberVirtualLibraryMountPath 仅供确认实际新挂载成功的控制器调用。
func (s *Store) RememberVirtualLibraryMountPath(ctx context.Context, path string) error {
	path = MountPathIdentity(path)
	if strings.TrimSpace(path) == "" || !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		return ErrInvalidReleaseData
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO virtual_library_last_mount(singleton,path) VALUES(1,?) ON CONFLICT(singleton) DO UPDATE SET path=excluded.path", path)
	return err
}
