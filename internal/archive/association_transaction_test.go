package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// 未来审核凭据及多轨关系必须复用相同事务；任一失败不得留下半成品。
func TestAssociationTransactionPrimitives(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), tagFixture(t, []string{"TITLE=First"}), 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 10)
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "release"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	link, err := confirmArchiveReleaseTx(ctx, tx, g.ID, r.ID, "partial")
	check(t, err)
	asset, err := confirmTrackAssetTx(ctx, tx, track.ID, link, members[0].ID, files[0].VersionID)
	check(t, err)
	again, err := confirmTrackAssetTx(ctx, tx, track.ID, link, members[0].ID, files[0].VersionID)
	check(t, err)
	if again != asset {
		t.Fatal("事务内重复关联", again, asset)
	}
	if _, err = confirmTrackAssetTx(ctx, tx, track.ID+1000, link, members[0].ID, files[0].VersionID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未拒绝其他曲目", err)
	}
	check(t, tx.Rollback())
	links, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 10)
	check(t, err)
	assets, err := s.TrackAssetLinks(ctx, track.ID, 0, 10)
	check(t, err)
	if len(links) != 0 || len(assets) != 0 {
		t.Fatal("事务回滚后存在关系", links, assets)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM audio_asset").Scan(&count))
	if count != 0 {
		t.Fatal("事务回滚后存在资产", count)
	}
}
