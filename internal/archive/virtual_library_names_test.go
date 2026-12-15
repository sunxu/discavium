package archive

import (
	"database/sql"
	"testing"

	"github.com/sunxu/discavium/internal/virtualname"
)

func TestLibraryNameReservationTransaction(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
	check(t, err)
	cfg := configs[0]
	makeRelease := func() (Release, VirtualFile) {
		t.Helper()
		r, err := s.CreateRelease(ctx, Release{Title: "Album"})
		check(t, err)
		one := int64(1)
		d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
		check(t, err)
		title := "Song"
		tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one, Title: &title})
		check(t, err)
		check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{DeclaredTotal: &one}))
		return r, VirtualFile{TrackID: tr.ID}
	}
	a, af := makeRelease()
	_, bf := makeRelease()
	count := func() int {
		t.Helper()
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM virtual_library_name_reservation WHERE config_id=?", cfg.ID).Scan(&n))
		return n
	}
	plan := func(files []VirtualFile, write bool, prior []virtualname.Reservation) virtualname.PathPlan {
		t.Helper()
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: !write})
		check(t, err)
		defer tx.Rollback()
		p, err := planLibraryNamesTx(ctx, tx, cfg, files, prior)
		check(t, err)
		if write {
			check(t, saveLibraryNameReservationsTx(ctx, tx, cfg, p.Reservations))
		}
		check(t, tx.Commit())
		return p
	}
	one := plan([]VirtualFile{af}, true, nil)
	if count() != 0 || len(one.Files) != 1 {
		t.Fatal("普通路径产生记录")
	}
	preview := plan([]VirtualFile{af, bf}, false, one.Assignments)
	if count() != 0 || len(preview.Reservations) != 2 {
		t.Fatal("预览写入或遗漏碰撞记录")
	}
	full := plan([]VirtualFile{af, bf}, true, one.Assignments)
	if count() != 2 || len(full.Files) != 2 {
		t.Fatal("成功准备未保存必要占位", full)
	}
	filtered := plan([]VirtualFile{bf}, true, nil)
	if count() != 2 || len(filtered.Files) != 1 {
		t.Fatal("筛除基础拥有者丢失记录")
	}
	// 被筛除对象改名，下一次准备重验基础；另一参与者不自动缩短。
	a.Title = "New Album"
	check(t, s.UpdateRelease(ctx, a))
	after := plan([]VirtualFile{bf}, true, nil)
	if count() != 1 || after.Files[0].Path != filtered.Files[0].Path {
		t.Fatal("范围外基础变化未清理或余项自动缩短")
	}
	// 模板变化按新命名空间清理，配置改名则保留。
	cfg.Name = "Renamed"
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	check(t, err)
	if count() != 1 {
		t.Fatal("配置改名清除稀疏记录")
	}
	cfg.Settings.Naming, err = virtualname.Preset("artistflat")
	check(t, err)
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	check(t, err)
	if count() != 0 {
		t.Fatal("模板变化保留旧命名空间")
	}
}
