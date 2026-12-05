package archive

import "testing"

func TestVirtualSnapshotPagesUseTrackIDCursor(t *testing.T) {
	v := &VirtualSnapshot{files: []VirtualFile{{TrackID: 30}, {TrackID: 10}, {TrackID: 20}}, issues: []VirtualIssue{{TrackID: 8}, {TrackID: 2}, {TrackID: 5}}}
	v.buildPageIndexes()
	files := v.FilesPage(0, 2)
	if len(files) != 2 || files[0].TrackID != 10 || files[1].TrackID != 20 { t.Fatal("文件页游标错误", files) }
	files = v.FilesPage(20, 2)
	if len(files) != 1 || files[0].TrackID != 30 { t.Fatal("文件 after 错误", files) }
	issues := v.IssuesPage(2, 2)
	if len(issues) != 2 || issues[0].TrackID != 5 || issues[1].TrackID != 8 { t.Fatal("问题页游标错误", issues) }
}
