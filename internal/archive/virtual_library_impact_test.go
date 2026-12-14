package archive

import "testing"

func TestLibraryImpactByStableIdentity(t *testing.T) {
	file := func(track, hidden int64, path, dependency string) VirtualFile {
		return VirtualFile{TrackID: track, HTOAConfirmationID: hidden, Path: path, Dependency: dependency, Size: 100}
	}
	before := []VirtualFile{
		file(1, 0, "A.flac", "one"), file(2, 0, "B.flac", "two"),
		file(3, 0, "C.flac", "three"), file(4, 0, "D.flac", "four"), file(1, 99, "00.flac", "hidden"),
	}
	after := []VirtualFile{
		file(1, 0, "Moved.flac", "one-new"), file(2, 0, "B.flac", "two-new"),
		file(3, 0, "C.flac", "three"), file(5, 0, "D.flac", "five"), file(1, 99, "00.flac", "hidden"),
	}
	out, err := CompareVirtualLibraryOutput(before, after)
	check(t, err)
	if out.Counts != (VirtualLibraryImpactCounts{Added: 1, Removed: 1, Renamed: 1, Updated: 1, Unchanged: 2}) || len(out.Changes) != 4 {
		t.Fatal("影响守恒失败", out)
	}
	if out.Changes[0].Type != "renamed" || !out.Changes[0].ContentChanged || out.Changes[1].Type != "updated" {
		t.Fatal("同大小内容变化被遗漏", out)
	}
	after = append(after, after[0])
	if _, err := CompareVirtualLibraryOutput(before, after); err == nil {
		t.Fatal("重复身份未拒绝")
	}
}
