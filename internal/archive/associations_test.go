package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestManualAssociations(t *testing.T) {
	ctx := context.Background()
	dir, parent := t.TempDir(), t.TempDir()
	root := filepath.Join(parent, "music")
	check(t, os.Mkdir(root, 0700))
	var stream [34]byte
	binary.BigEndian.PutUint64(stream[10:18], uint64(44100)<<44|1<<41|15<<36|44100)
	original := append([]byte("fLaC"), 0x80, 0, 0, 34)
	original = append(original, stream[:]...)
	original = append(original, 0xff, 0xf8, 0)
	path := filepath.Join(root, "track.flac")
	check(t, os.WriteFile(path, original, 0600))
	s, err := Open(ctx, dir)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 1 || scan.ParseErrors != 0 {
		t.Fatal(scan, files)
	}
	f := files[0]
	selected, err := s.ListOriginalFile(ctx, f.OriginalFileID, 0, 1)
	check(t, err)
	if len(selected) != 1 || selected[0] != f {
		t.Fatal("原始文件候选错误", selected)
	}
	selected, err = s.ListOriginalFile(ctx, f.OriginalFileID, f.ID, 1)
	check(t, err)
	if len(selected) != 0 {
		t.Fatal("候选分页未遵守游标", selected)
	}
	selected, err = s.ListOriginalFile(ctx, f.OriginalFileID+1, 0, 50)
	check(t, err)
	if len(selected) != 0 {
		t.Fatal("候选混入其他文件", selected)
	}
	if _, err := s.ListOriginalFile(ctx, 0, 0, 50); err == nil {
		t.Fatal("接受无效文件ID")
	}
	g, err := s.CreateGroup(ctx, "archive")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	m := members[0].ID
	r, err := s.CreateRelease(ctx, Release{Title: "release"})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "other"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	links, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 100)
	check(t, err)
	if len(links) != 0 {
		t.Fatal("扫描自动产生归属", links)
	}
	ar, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
	check(t, err)
	ar2, err := s.ConfirmArchiveRelease(ctx, g.ID, r2.ID, "unknown")
	check(t, err)
	again, err := s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "partial")
	check(t, err)
	if again != ar {
		t.Fatal("重复归属", again, ar)
	}
	if _, err = s.ConfirmArchiveRelease(ctx, g.ID, r.ID, "whole"); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("静默改变声明范围", err)
	}
	if _, err = s.ConfirmTrackAsset(ctx, track.ID, ar2, m, f.VersionID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受跨发行版音轨", err)
	}
	link, err := s.ConfirmTrackAsset(ctx, track.ID, ar, m, f.VersionID)
	check(t, err)
	again, err = s.ConfirmTrackAsset(ctx, track.ID, ar, m, f.VersionID)
	check(t, err)
	if again != link {
		t.Fatal("重复音轨关系")
	}
	assertState := func(state string) {
		t.Helper()
		rows, err := s.TrackAssetLinks(ctx, track.ID, 0, 100)
		check(t, err)
		if len(rows) != 1 || rows[0].ID != link || rows[0].ContentVersionID != f.VersionID || rows[0].StartFrame != 0 || rows[0].EndFrame != 44100 || rows[0].ObservationState != state {
			t.Fatal(state, rows)
		}
	}
	assertState("observed_unverified")
	rc, err := s.CreateRecording(ctx, Recording{Title: "recording"})
	check(t, err)
	recLink, err := s.ConfirmTrackRecording(ctx, track.ID, rc.ID, 1)
	check(t, err)
	again, err = s.ConfirmTrackRecording(ctx, track.ID, rc.ID, 1)
	check(t, err)
	if again != recLink {
		t.Fatal("重复录音关系")
	}
	check(t, s.EndTrackRecording(ctx, recLink))
	recordings, err := s.TrackRecordingLinks(ctx, track.ID, 0, 100)
	check(t, err)
	if len(recordings) != 1 || recordings[0].EndedAt == nil {
		t.Fatal("录音历史丢失")
	}
	got, err := os.ReadFile(path)
	check(t, err)
	if !bytes.Equal(original, got) {
		t.Fatal("管理操作修改原件")
	}
	moved := filepath.Join(parent, "offline")
	check(t, os.Rename(root, moved))
	if _, err = s.ScanRegistered(ctx, scan.StorageID, false); err == nil {
		t.Fatal("离线扫描成功")
	}
	assertState("not_currently_observed")
	links, err = s.ArchiveReleaseLinks(ctx, r.ID, 0, 100)
	check(t, err)
	if len(links) != 1 || links[0].EndedAt != nil {
		t.Fatal("离线撤销归属")
	}
	check(t, os.Rename(moved, root))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	assertState("observed_unverified")
	// 同路径内容替换不能将旧关系迁移到新版本。
	check(t, os.WriteFile(path, append(original, 1), 0600))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	assertState("historical_version")
	if _, err = s.ConfirmTrackAsset(ctx, track.ID, ar, m, f.VersionID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧版本仍可确认", err)
	}
	// 新版本需明确登记新成员、重新确认；校验冲突后拒绝再确认。
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 1 || files[0].VersionID == f.VersionID || files[0].OriginalFileID == f.OriginalFileID {
		t.Fatal("替换后身份未分离", files)
	}
	replacement := files[0]
	selected, err = s.ListOriginalFile(ctx, f.OriginalFileID, 0, 50)
	check(t, err)
	if len(selected) != 0 {
		t.Fatal("替换后旧身份候选指向新版本", selected)
	}
	selected, err = s.ListOriginalFile(ctx, replacement.OriginalFileID, 0, 50)
	check(t, err)
	if len(selected) != 1 || selected[0] != replacement {
		t.Fatal("替换后新身份候选错误", selected)
	}
	check(t, s.AddMember(ctx, g.ID, replacement.OriginalFileID))
	members, err = s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if len(members) != 2 {
		t.Fatal(members)
	}
	newMember := members[1].ID
	newTrack, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	newLink, err := s.ConfirmTrackAsset(ctx, newTrack.ID, ar, newMember, replacement.VersionID)
	check(t, err)
	baseline, err := s.VerifyFile(ctx, replacement.ID)
	check(t, err)
	if baseline.Outcome != "baseline" {
		t.Fatal(baseline)
	}
	info, err := os.Stat(path)
	check(t, err)
	changed := append(append([]byte(nil), original...), 2)
	check(t, os.WriteFile(path, changed, 0600))
	check(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	conflict, err := s.VerifyFile(ctx, replacement.ID)
	if !errors.Is(err, ErrContentConflict) || conflict.Outcome != "conflict" {
		t.Fatal(conflict, err)
	}
	newRows, err := s.TrackAssetLinks(ctx, newTrack.ID, 0, 100)
	check(t, err)
	if len(newRows) != 1 || newRows[0].ID != newLink || newRows[0].ObservationState != "content_conflict" || newRows[0].EndedAt != nil {
		t.Fatal("冲突未独立保留人工历史", newRows)
	}
	if _, err = s.ConfirmTrackAsset(ctx, newTrack.ID, ar, newMember, replacement.VersionID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受冲突版本", err)
	}
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	newRows, err = s.TrackAssetLinks(ctx, newTrack.ID, 0, 100)
	check(t, err)
	if len(newRows) != 1 || newRows[0].ObservationState != "content_conflict" {
		t.Fatal("重新扫描抹去旧版本冲突", newRows)
	}
	check(t, s.RemoveMember(ctx, g.ID, replacement.OriginalFileID))
	newRows, err = s.TrackAssetLinks(ctx, newTrack.ID, 0, 100)
	check(t, err)
	if len(newRows) != 1 || newRows[0].ObservationState != "member_ended" {
		t.Fatal("解除成员未使关系失效", newRows)
	}
	check(t, s.EndArchiveRelease(ctx, ar))
	assertState("archive_link_ended")
	check(t, s.EndTrackAsset(ctx, link))
	check(t, s.EndTrackAsset(ctx, link))
	assertState("ended")
	check(t, s.Close())
	s, err = Open(ctx, dir)
	check(t, err)
	defer s.Close()
	assertState("ended")
}
