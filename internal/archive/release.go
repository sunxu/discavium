package archive

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

var ErrInvalidReleaseData = errors.New("发行资料参数无效")
var ErrReleaseConflict = errors.New("发行资料已变化或不存在")

func releaseUpdateResult(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrReleaseConflict
	}
	return nil
}

func validReleaseText(v string) bool {
	return len(v) <= 4096 && strings.TrimSpace(v) != ""
}

func validOptionalReleaseText(v *string) bool {
	return v == nil || validReleaseText(*v)
}

func validReleaseNumber(v *int64) bool {
	return v == nil || *v > 0
}

func validReleasePage(after int64, limit int) bool {
	return after >= 0 && limit >= 1 && limit <= 500
}

type Artist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (s *Store) CreateArtist(ctx context.Context, v Artist) (Artist, error) {
	return createArtist(ctx, s.db, v)
}

func createArtist(ctx context.Context, db releaseWriter, v Artist) (Artist, error) {
	if v.ID != 0 || !validReleaseText(v.Name) {
		return Artist{}, ErrInvalidReleaseData
	}
	res, err := db.ExecContext(ctx, "INSERT INTO artist(name) VALUES(?)", v.Name)
	if err != nil {
		return Artist{}, err
	}
	v.ID, err = res.LastInsertId()
	return v, err
}

func (s *Store) Artist(ctx context.Context, id int64) (Artist, error) {
	var v Artist
	if id <= 0 {
		return v, ErrInvalidReleaseData
	}
	err := s.db.QueryRowContext(ctx, "SELECT id,name FROM artist WHERE id=?", id).Scan(&v.ID, &v.Name)
	return v, err
}

func (s *Store) UpdateArtist(ctx context.Context, v Artist) error {
	if v.ID <= 0 || !validReleaseText(v.Name) {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, "UPDATE artist SET name=? WHERE id=?", v.Name, v.ID)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

func (s *Store) Artists(ctx context.Context, after int64, limit int) ([]Artist, error) {
	return s.SearchArtists(ctx, "", after, limit)
}

func (s *Store) SearchArtists(ctx context.Context, query string, after int64, limit int) ([]Artist, error) {
	query = strings.TrimSpace(query)
	if !validReleasePage(after, limit) || len(query) > 4096 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,name FROM artist WHERE id>? AND (?='' OR instr(lower(name),lower(?))>0) ORDER BY id LIMIT ?", after, query, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Artist, 0)
	for rows.Next() {
		var v Artist
		if err = rows.Scan(&v.ID, &v.Name); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type ReleaseGroup struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

func (s *Store) CreateReleaseGroup(ctx context.Context, v ReleaseGroup) (ReleaseGroup, error) {
	return createReleaseGroup(ctx, s.db, v)
}

func createReleaseGroup(ctx context.Context, db releaseWriter, v ReleaseGroup) (ReleaseGroup, error) {
	if v.ID != 0 || !validReleaseText(v.Title) {
		return ReleaseGroup{}, ErrInvalidReleaseData
	}
	res, err := db.ExecContext(ctx, "INSERT INTO release_group(title) VALUES(?)", v.Title)
	if err != nil {
		return ReleaseGroup{}, err
	}
	v.ID, err = res.LastInsertId()
	return v, err
}

func (s *Store) ReleaseGroup(ctx context.Context, id int64) (ReleaseGroup, error) {
	var v ReleaseGroup
	if id <= 0 {
		return v, ErrInvalidReleaseData
	}
	err := s.db.QueryRowContext(ctx, "SELECT id,title FROM release_group WHERE id=?", id).Scan(&v.ID, &v.Title)
	return v, err
}

func (s *Store) UpdateReleaseGroup(ctx context.Context, v ReleaseGroup) error {
	if v.ID <= 0 || !validReleaseText(v.Title) {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, "UPDATE release_group SET title=? WHERE id=?", v.Title, v.ID)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

func (s *Store) ReleaseGroups(ctx context.Context, after int64, limit int) ([]ReleaseGroup, error) {
	return s.SearchReleaseGroups(ctx, "", after, limit)
}

func (s *Store) SearchReleaseGroups(ctx context.Context, query string, after int64, limit int) ([]ReleaseGroup, error) {
	query = strings.TrimSpace(query)
	if !validReleasePage(after, limit) || len(query) > 4096 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,title FROM release_group WHERE id>? AND (?='' OR instr(lower(title),lower(?))>0) ORDER BY id LIMIT ?", after, query, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReleaseGroup, 0)
	for rows.Next() {
		var v ReleaseGroup
		if err = rows.Scan(&v.ID, &v.Title); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// 复用单实体写入与审核录入短事务；不引入通用存储层。
type releaseWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func validReleaseDate(v *string) bool {
	if v == nil {
		return true
	}
	var layout string
	switch len(*v) {
	case 4:
		layout = "2006"
	case 7:
		layout = "2006-01"
	case 10:
		layout = "2006-01-02"
	default:
		return false
	}
	t, err := time.Parse(layout, *v)
	return err == nil && t.Year() > 0 && t.Format(layout) == *v
}

type Release struct {
	ID            int64   `json:"id"`
	GroupID       *int64  `json:"group_id"`
	Title         string  `json:"title"`
	Edition       *string `json:"edition"`
	Date          *string `json:"release_date"`
	Label         *string `json:"label"`
	CatalogNumber *string `json:"catalog_number"`
}

func (s *Store) CreateRelease(ctx context.Context, v Release) (Release, error) {
	return createRelease(ctx, s.db, v)
}

func createRelease(ctx context.Context, db releaseWriter, v Release) (Release, error) {
	if v.ID != 0 || !validReleaseNumber(v.GroupID) || !validReleaseText(v.Title) || !validOptionalReleaseText(v.Edition) || !validReleaseDate(v.Date) || !validOptionalReleaseText(v.Label) || !validOptionalReleaseText(v.CatalogNumber) {
		return Release{}, ErrInvalidReleaseData
	}
	res, err := db.ExecContext(ctx, "INSERT INTO release(group_id,title,edition,release_date,label,catalog_number) VALUES(?,?,?,?,?,?)", v.GroupID, v.Title, v.Edition, v.Date, v.Label, v.CatalogNumber)
	if err != nil {
		return Release{}, err
	}
	v.ID, err = res.LastInsertId()
	return v, err
}

func (s *Store) Release(ctx context.Context, id int64) (Release, error) {
	return readRelease(ctx, s.db, id)
}

func readRelease(ctx context.Context, db metadataReader, id int64) (Release, error) {
	var v Release
	if id <= 0 {
		return v, ErrInvalidReleaseData
	}
	err := db.QueryRowContext(ctx, "SELECT id,group_id,title,edition,release_date,label,catalog_number FROM release WHERE id=?", id).Scan(&v.ID, &v.GroupID, &v.Title, &v.Edition, &v.Date, &v.Label, &v.CatalogNumber)
	return v, err
}

func (s *Store) UpdateRelease(ctx context.Context, v Release) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = updateReleaseTx(ctx, tx, v); err != nil {
		return err
	}
	return tx.Commit()
}

func updateReleaseTx(ctx context.Context, tx *sql.Tx, v Release) error {
	if v.ID <= 0 || !validReleaseNumber(v.GroupID) || !validReleaseText(v.Title) || !validOptionalReleaseText(v.Edition) || !validReleaseDate(v.Date) || !validOptionalReleaseText(v.Label) || !validOptionalReleaseText(v.CatalogNumber) {
		return ErrInvalidReleaseData
	}
	old, err := readRelease(ctx, tx, v.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReleaseConflict
		}
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE release SET title=?,edition=?,release_date=?,label=?,catalog_number=? WHERE id=? AND group_id IS ?", v.Title, v.Edition, v.Date, v.Label, v.CatalogNumber, v.ID, v.GroupID)
	if err != nil {
		return err
	}
	if err = releaseUpdateResult(res); err != nil {
		return err
	}
	_, err = appendMetadataChanges(ctx, tx, "release_id", v.ID, []fieldChange{
		{"title", old.Title, v.Title},
		{"edition", old.Edition, v.Edition},
		{"release_date", old.Date, v.Date},
		{"label", old.Label, v.Label},
		{"catalog_number", old.CatalogNumber, v.CatalogNumber},
	})
	return err
}

func (s *Store) Releases(ctx context.Context, after int64, limit int) ([]Release, error) {
	return s.SearchReleases(ctx, "", after, limit)
}

// 普通发行版列表和挂载范围选择共享完全相同的搜索语义。
const releaseSearchSQL = ` FROM release WHERE id>?
 AND (?='' OR instr(lower(title),lower(?))>0 OR instr(lower(coalesce(edition,'')),lower(?))>0 OR instr(lower(coalesce(label,'')),lower(?))>0 OR instr(lower(coalesce(catalog_number,'')),lower(?))>0)
 ORDER BY id LIMIT ?`

func (s *Store) SearchReleases(ctx context.Context, query string, after int64, limit int) ([]Release, error) {
	return readSearchReleases(ctx, s.db, query, after, limit)
}

func readSearchReleases(ctx context.Context, db metadataQuerier, query string, after int64, limit int) ([]Release, error) {
	query = strings.TrimSpace(query)
	if !validReleasePage(after, limit) || len(query) > 4096 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := db.QueryContext(ctx, `SELECT id,group_id,title,edition,release_date,label,catalog_number`+releaseSearchSQL, after, query, query, query, query, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Release, 0)
	for rows.Next() {
		var v Release
		if err = rows.Scan(&v.ID, &v.GroupID, &v.Title, &v.Edition, &v.Date, &v.Label, &v.CatalogNumber); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// MountReleaseSelection 一次读取明确的发行版 ID 集合；超限时拒绝整个选择，
// 不静默截断，不改变发布状态。挂载仍重新核验曲目及固定来源。
func (s *Store) MountReleaseSelection(ctx context.Context, query string) ([]int64, error) {
	return s.mountReleaseSelection(ctx, query, MaxVirtualSnapshotReleases)
}

func (s *Store) mountReleaseSelection(ctx context.Context, query string, limit int) ([]int64, error) {
	query = strings.TrimSpace(query)
	if len(query) > 4096 || limit <= 0 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id"+releaseSearchSQL, 0, query, query, query, query, query, limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if len(ids) == limit {
			return nil, ErrInvalidReleaseData
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type Disc struct {
	ID        int64   `json:"id"`
	ReleaseID int64   `json:"release_id"`
	Number    *int64  `json:"number"`
	RawNumber *string `json:"raw_number"`
}

func (s *Store) CreateDisc(ctx context.Context, v Disc) (Disc, error) {
	return createDisc(ctx, s.db, v)
}

func createDisc(ctx context.Context, db releaseWriter, v Disc) (Disc, error) {
	if v.ID != 0 || v.ReleaseID <= 0 || !validReleaseNumber(v.Number) || !validOptionalReleaseText(v.RawNumber) {
		return Disc{}, ErrInvalidReleaseData
	}
	res, err := db.ExecContext(ctx, "INSERT INTO disc(release_id,number,raw_number) VALUES(?,?,?)", v.ReleaseID, v.Number, v.RawNumber)
	if err != nil {
		return Disc{}, err
	}
	v.ID, err = res.LastInsertId()
	return v, err
}

func (s *Store) Disc(ctx context.Context, id int64) (Disc, error) {
	return readDisc(ctx, s.db, id)
}

func readDisc(ctx context.Context, db metadataReader, id int64) (Disc, error) {
	var v Disc
	if id <= 0 {
		return v, ErrInvalidReleaseData
	}
	err := db.QueryRowContext(ctx, "SELECT id,release_id,number,raw_number FROM disc WHERE id=?", id).Scan(&v.ID, &v.ReleaseID, &v.Number, &v.RawNumber)
	return v, err
}

func (s *Store) UpdateDisc(ctx context.Context, v Disc) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = updateDiscTx(ctx, tx, v); err != nil {
		return err
	}
	return tx.Commit()
}

func updateDiscTx(ctx context.Context, tx *sql.Tx, v Disc) error {
	if v.ID <= 0 || v.ReleaseID <= 0 || !validReleaseNumber(v.Number) || !validOptionalReleaseText(v.RawNumber) {
		return ErrInvalidReleaseData
	}
	old, err := readDisc(ctx, tx, v.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReleaseConflict
		}
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE disc SET number=?,raw_number=? WHERE id=? AND release_id IS ?", v.Number, v.RawNumber, v.ID, v.ReleaseID)
	if err != nil {
		return err
	}
	if err = releaseUpdateResult(res); err != nil {
		return err
	}
	_, err = appendMetadataChanges(ctx, tx, "disc_id", v.ID, []fieldChange{
		{"number", old.Number, v.Number},
		{"raw_number", old.RawNumber, v.RawNumber},
	})
	return err
}

func (s *Store) Discs(ctx context.Context, parentID, after int64, limit int) ([]Disc, error) {
	return readDiscs(ctx, s.db, parentID, after, limit)
}

func readDiscs(ctx context.Context, db metadataQuerier, parentID, after int64, limit int) ([]Disc, error) {
	if parentID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := db.QueryContext(ctx, "SELECT id,release_id,number,raw_number FROM disc WHERE release_id=? AND id>? ORDER BY id LIMIT ?", parentID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Disc, 0)
	for rows.Next() {
		var v Disc
		if err = rows.Scan(&v.ID, &v.ReleaseID, &v.Number, &v.RawNumber); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type ReleaseTrack struct {
	ID        int64   `json:"id"`
	DiscID    int64   `json:"disc_id"`
	Number    *int64  `json:"number"`
	RawNumber *string `json:"raw_number"`
	Title     *string `json:"title"`
}

func (s *Store) CreateReleaseTrack(ctx context.Context, v ReleaseTrack) (ReleaseTrack, error) {
	return createReleaseTrack(ctx, s.db, v)
}

func createReleaseTrack(ctx context.Context, db releaseWriter, v ReleaseTrack) (ReleaseTrack, error) {
	if v.ID != 0 || v.DiscID <= 0 || !validReleaseNumber(v.Number) || !validOptionalReleaseText(v.RawNumber) || !validOptionalReleaseText(v.Title) {
		return ReleaseTrack{}, ErrInvalidReleaseData
	}
	res, err := db.ExecContext(ctx, "INSERT INTO release_track(disc_id,number,raw_number,title) VALUES(?,?,?,?)", v.DiscID, v.Number, v.RawNumber, v.Title)
	if err != nil {
		return ReleaseTrack{}, err
	}
	v.ID, err = res.LastInsertId()
	return v, err
}

func (s *Store) ReleaseTrack(ctx context.Context, id int64) (ReleaseTrack, error) {
	return readReleaseTrack(ctx, s.db, id)
}

func readReleaseTrack(ctx context.Context, db metadataReader, id int64) (ReleaseTrack, error) {
	var v ReleaseTrack
	if id <= 0 {
		return v, ErrInvalidReleaseData
	}
	err := db.QueryRowContext(ctx, "SELECT id,disc_id,number,raw_number,title FROM release_track WHERE id=?", id).Scan(&v.ID, &v.DiscID, &v.Number, &v.RawNumber, &v.Title)
	return v, err
}

func (s *Store) UpdateReleaseTrack(ctx context.Context, v ReleaseTrack) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = updateReleaseTrackTx(ctx, tx, v); err != nil {
		return err
	}
	return tx.Commit()
}

func updateReleaseTrackTx(ctx context.Context, tx *sql.Tx, v ReleaseTrack) error {
	if v.ID <= 0 || v.DiscID <= 0 || !validReleaseNumber(v.Number) || !validOptionalReleaseText(v.RawNumber) || !validOptionalReleaseText(v.Title) {
		return ErrInvalidReleaseData
	}
	old, err := readReleaseTrack(ctx, tx, v.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReleaseConflict
		}
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE release_track SET number=?,raw_number=?,title=? WHERE id=? AND disc_id IS ?", v.Number, v.RawNumber, v.Title, v.ID, v.DiscID)
	if err != nil {
		return err
	}
	if err = releaseUpdateResult(res); err != nil {
		return err
	}
	_, err = appendMetadataChanges(ctx, tx, "track_id", v.ID, []fieldChange{
		{"number", old.Number, v.Number},
		{"raw_number", old.RawNumber, v.RawNumber},
		{"title", old.Title, v.Title},
	})
	return err
}

func (s *Store) ReleaseTracks(ctx context.Context, parentID, after int64, limit int) ([]ReleaseTrack, error) {
	return readReleaseTracks(ctx, s.db, parentID, after, limit)
}

func readReleaseTracks(ctx context.Context, db metadataQuerier, parentID, after int64, limit int) ([]ReleaseTrack, error) {
	if parentID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := db.QueryContext(ctx, "SELECT id,disc_id,number,raw_number,title FROM release_track WHERE disc_id=? AND id>? ORDER BY id LIMIT ?", parentID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReleaseTrack, 0)
	for rows.Next() {
		var v ReleaseTrack
		if err = rows.Scan(&v.ID, &v.DiscID, &v.Number, &v.RawNumber, &v.Title); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type Recording struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

func (s *Store) CreateRecording(ctx context.Context, v Recording) (Recording, error) {
	return createRecording(ctx, s.db, v)
}

func createRecording(ctx context.Context, db releaseWriter, v Recording) (Recording, error) {
	if v.ID != 0 || !validReleaseText(v.Title) {
		return Recording{}, ErrInvalidReleaseData
	}
	res, err := db.ExecContext(ctx, "INSERT INTO recording(title) VALUES(?)", v.Title)
	if err != nil {
		return Recording{}, err
	}
	v.ID, err = res.LastInsertId()
	return v, err
}

func (s *Store) Recording(ctx context.Context, id int64) (Recording, error) {
	var v Recording
	if id <= 0 {
		return v, ErrInvalidReleaseData
	}
	err := s.db.QueryRowContext(ctx, "SELECT id,title FROM recording WHERE id=?", id).Scan(&v.ID, &v.Title)
	return v, err
}

func (s *Store) UpdateRecording(ctx context.Context, v Recording) error {
	if v.ID <= 0 || !validReleaseText(v.Title) {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, "UPDATE recording SET title=? WHERE id=?", v.Title, v.ID)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

func (s *Store) Recordings(ctx context.Context, after int64, limit int) ([]Recording, error) {
	return s.SearchRecordings(ctx, "", after, limit)
}

func (s *Store) SearchRecordings(ctx context.Context, query string, after int64, limit int) ([]Recording, error) {
	query = strings.TrimSpace(query)
	if !validReleasePage(after, limit) || len(query) > 4096 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,title FROM recording WHERE id>? AND (?='' OR instr(lower(title),lower(?))>0) ORDER BY id LIMIT ?", after, query, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Recording, 0)
	for rows.Next() {
		var v Recording
		if err = rows.Scan(&v.ID, &v.Title); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
