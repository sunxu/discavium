package archive

import "testing"

func TestVirtualSnapshotPagesUseTrackIDCursor(t *testing.T) {
	v := &VirtualSnapshot{
		files:  []VirtualFile{{TrackID: 30}, {TrackID: 10}, {TrackID: 20}},
		issues: []VirtualIssue{{TrackID: 8}, {TrackID: 2}, {TrackID: 5}},
	}
	v.buildPageIndexes()
	files := v.FilesPage(0, 2)
	if len(files) != 2 || files[0].TrackID != 10 || files[1].TrackID != 20 {
		t.Fatal("文件页游标错误", files)
	}
	files[0].TrackID = 999
	if v.FilesPage(0, 1)[0].TrackID != 10 {
		t.Fatal("分页结果改变原快照")
	}
	files = v.FilesPage(20, 2)
	if len(files) != 1 || files[0].TrackID != 30 {
		t.Fatal("文件 after 错误", files)
	}
	issues := v.IssuesPage(2, 2)
	if len(issues) != 2 || issues[0].TrackID != 5 || issues[1].TrackID != 8 {
		t.Fatal("问题页游标错误", issues)
	}
	if len(v.FilesPage(30, 50)) != 0 || len(v.IssuesPage(0, 0)) != 0 {
		t.Fatal("尾页或空页错误")
	}
}

func TestVirtualSnapshotPagesAtCapacity(t *testing.T) {
	const count = 100000
	v := &VirtualSnapshot{}
	for i := count; i > 0; i-- {
		if i%5 == 0 {
			v.issues = append(v.issues, VirtualIssue{TrackID: int64(i)})
		} else {
			v.files = append(v.files, VirtualFile{TrackID: int64(i)})
		}
	}
	v.buildPageIndexes()
	seen := make(map[int64]bool, count)
	for after := int64(0); ; {
		page := v.FilesPage(after, 500)
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if row.TrackID <= after || seen[row.TrackID] || row.TrackID%5 == 0 {
				t.Fatal("文件页顺序或集合错误", row.TrackID)
			}
			seen[row.TrackID] = true
			after = row.TrackID
		}
	}
	for after := int64(0); ; {
		page := v.IssuesPage(after, 500)
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if row.TrackID <= after || seen[row.TrackID] || row.TrackID%5 != 0 {
				t.Fatal("问题页顺序或集合错误", row.TrackID)
			}
			seen[row.TrackID] = true
			after = row.TrackID
		}
	}
	if len(seen) != count {
		t.Fatal("分页遗漏", len(seen))
	}
}
