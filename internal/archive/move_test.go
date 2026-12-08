package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestConfirmedMovePreservesIdentity(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	oldPath := filepath.Join(root, "old.log")
	newPath := filepath.Join(root, "new.log")
	check(t, os.WriteFile(oldPath, []byte("original"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	old := files[0]
	group, err := s.CreateGroup(ctx, "原档案")
	check(t, err)
	check(t, s.AddMember(ctx, group.ID, old.OriginalFileID))
	baseline, err := s.VerifyFile(ctx, old.ID)
	check(t, err)
	check(t, os.Rename(oldPath, newPath))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 2 || files[0].ObservationState != "unseen_unverified" {
		t.Fatal(files)
	}
	target := files[1]
	// 旧位置重新出现时，即使内容相同也拒绝确认移动。
	check(t, os.WriteFile(oldPath, []byte("original"), 0600))
	if _, err = s.ConfirmMove(ctx, old.ID, target.ID); err == nil {
		t.Fatal("旧位置存在仍确认移动")
	}
	check(t, os.Remove(oldPath))
	move, err := s.ConfirmMove(ctx, old.ID, target.ID)
	check(t, err)
	if move.OriginalFileID != old.OriginalFileID || move.SourceVerificationID != baseline.ID || move.NewVersionID == target.VersionID {
		t.Fatal(move)
	}
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 1 || files[0].ID != target.ID || files[0].OriginalFileID != old.OriginalFileID {
		t.Fatal(files)
	}
	members, err := s.Members(ctx, group.ID, 0, 100)
	check(t, err)
	if len(members) != 1 || members[0].OriginalFileID != old.OriginalFileID || members[0].EndedAt != nil {
		t.Fatal(members)
	}
	moves, err := s.Moves(ctx, 0, 100)
	check(t, err)
	if len(moves) != 1 || moves[0] != move {
		t.Fatal(moves)
	}
	rows, err := s.ListFileReview(ctx, "no_baseline", 0, 100)
	check(t, err)
	if len(rows) != 0 {
		t.Fatal("移动引用实际基准且旧位置退役", rows)
	}
	v, err := s.VerifyFile(ctx, target.ID)
	check(t, err)
	if v.Outcome != "match" || v.Digest != baseline.Digest {
		t.Fatal(v)
	}
	_, err = s.ScanRegistered(ctx, scan.StorageID, true)
	check(t, err)
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 1 || files[0].OriginalFileID != old.OriginalFileID {
		t.Fatal(files)
	}
	got, err := os.ReadFile(newPath)
	check(t, err)
	if string(got) != "original" {
		t.Fatal("原件被修改")
	}
}

func TestMoveRejectsMissingEvidenceOrIndependentTarget(t *testing.T) {
	for _, mode := range []string{"no-baseline", "different-bytes", "independent-target"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			data, root := t.TempDir(), t.TempDir()
			oldPath := filepath.Join(root, "old.log")
			newPath := filepath.Join(root, "new.log")
			check(t, os.WriteFile(oldPath, []byte("one"), 0600))
			s, err := Open(ctx, data)
			check(t, err)
			defer s.Close()
			scan, err := s.Scan(ctx, root, false)
			check(t, err)
			files, err := s.List(ctx, 0, 100)
			check(t, err)
			old := files[0]
			if mode != "no-baseline" {
				_, err = s.VerifyFile(ctx, old.ID)
				check(t, err)
			}
			check(t, os.Rename(oldPath, newPath))
			if mode == "different-bytes" {
				check(t, os.WriteFile(newPath, []byte("two"), 0600))
			}
			_, err = s.ScanRegistered(ctx, scan.StorageID, false)
			check(t, err)
			files, err = s.List(ctx, 0, 100)
			check(t, err)
			target := files[1]
			if mode == "independent-target" {
				g, err := s.CreateGroup(ctx, "独立来源")
				check(t, err)
				check(t, s.AddMember(ctx, g.ID, target.OriginalFileID))
			}
			if _, err = s.ConfirmMove(ctx, old.ID, target.ID); err == nil {
				t.Fatal("错误确认移动")
			}
			moves, err := s.Moves(ctx, 0, 100)
			check(t, err)
			after, err := s.List(ctx, 0, 100)
			check(t, err)
			if len(moves) != 0 || len(after) != 2 || after[0] != files[0] || after[1] != target {
				t.Fatal(moves, after)
			}
		})
	}
}
