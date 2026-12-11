package archive

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// 合成反例：同一目录、相同核心标签、唯一曲位，仅可选标签缺失。
// 此用例不代表 Owner 真实十轨样本的标签分布或根因。
func TestArchiveCandidatesCompatibleIncompleteTags(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	hashes := make(map[string][32]byte)
	write := func(dir, name, catalog string, number int, optional []string) {
		t.Helper()
		full := filepath.Join(root, dir, name)
		check(t, os.MkdirAll(filepath.Dir(full), 0700))
		tags := []string{"ALBUM=Same album", "ALBUMARTIST=Artist", "TITLE=" + name, "DISCNUMBER=1", fmt.Sprintf("TRACKNUMBER=%d", number)}
		if catalog != "" {
			tags = append(tags, "CATALOGNUMBER="+catalog)
		}
		tags = append(tags, optional...)
		data := tagFixture(t, tags)
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}
	for n := 1; n <= 10; n++ {
		catalog := "CAT-A"
		optional := []string{"DATE=2021", "LABEL=Label"}
		switch n {
		case 6:
			optional = []string{"LABEL=Label"}
		case 7:
			optional = []string{"DATE=2021"}
		case 8:
			catalog = ""
		case 9:
			optional = nil
		case 10:
			catalog = ""
			optional = []string{"LABEL=Label"}
		}
		write("compatible", fmt.Sprintf("%02d.flac", n), catalog, n, optional)
	}

	full := filepath.Join(root, "title-only", "01.flac")
	check(t, os.MkdirAll(filepath.Dir(full), 0700))
	data := tagFixture(t, []string{"ALBUM=Known album title", "DISCNUMBER=1", "TRACKNUMBER=1"})
	check(t, os.WriteFile(full, data, 0600))
	hashes[full] = sha256.Sum256(data)

	// 核心标签局部缺失、Unicode 等价及缺碟号仅提出候选；不生成正式事实。
	for n := 1; n <= 10; n++ {
		album := "Café"
		if n%2 == 0 {
			album = "Cafe\u0301"
		}
		tags := []string{fmt.Sprintf("TITLE=Track %d", n), fmt.Sprintf("TRACKNUMBER=%d", n), "CATALOGNUMBER=CORE-A"}
		if n != 9 {
			tags = append(tags, "ALBUM="+album)
		}
		if n != 6 {
			tags = append(tags, "ALBUMARTIST=Artist")
		}
		if n != 7 {
			tags = append(tags, "DISCNUMBER=1")
		}
		if n != 8 {
			tags = append(tags, "DATE=2021")
		}
		full := filepath.Join(root, "core-compatible", fmt.Sprintf("%02d.flac", n))
		check(t, os.MkdirAll(filepath.Dir(full), 0700))
		data := tagFixture(t, tags)
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}
	// 同名不同署名的两个完整锚点不能由缺失署名的曲目连接。
	for n, artist := range []string{"Artist", "Other", ""} {
		tags := []string{"ALBUM=Same album", fmt.Sprintf("TRACKNUMBER=%d", n+1), "DISCNUMBER=1", fmt.Sprintf("TITLE=Ambiguous %d", n)}
		if artist != "" {
			tags = append(tags, "ALBUMARTIST="+artist)
		}
		full := filepath.Join(root, "core-conflict", fmt.Sprintf("%02d.flac", n))
		check(t, os.MkdirAll(filepath.Dir(full), 0700))
		data := tagFixture(t, tags)
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}

	// 十轨物理收藏，明确日期、厂牌、目录号和署名差异均不构成独立收藏证据。
	for n := 1; n <= 10; n++ {
		artist := "Artist"
		if n == 6 {
			artist = "Different credit"
		}
		album := "Original album"
		if n == 7 {
			album = "Typo in title"
		}
		full := filepath.Join(root, "physical-ten", fmt.Sprintf("%02d.flac", n))
		check(t, os.MkdirAll(filepath.Dir(full), 0700))
		tags := []string{"ALBUM=" + album, "ALBUMARTIST=" + artist, "TITLE=" + fmt.Sprint(n), "DISCNUMBER=1", fmt.Sprintf("TRACKNUMBER=%d", n), fmt.Sprintf("DATE=2021-%02d", n), fmt.Sprintf("CATALOGNUMBER=CAT-%d", n), fmt.Sprintf("LABEL=Label %d", n)}
		data := tagFixture(t, tags)
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}
	for n := 1; n <= 7; n++ {
		full := filepath.Join(root, "physical-ten", fmt.Sprintf("cover-%d.jpg", n))
		data := []byte(fmt.Sprint(n))
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}

	// 保留已授权诊断中的异常形态，不提交真实名称、路径、原始标签值或音乐文件。
	// 五首相同日期、三首另一日期、一首更早日期、一首无效日期；其余核心资料相同。
	dates := []string{"2001", "0", "1999", "2001", "2001", "2004", "2004", "2004", "2001", "2001"}
	for n, date := range dates {
		full := filepath.Join(root, "date-pattern", fmt.Sprintf("%02d.flac", n+1))
		check(t, os.MkdirAll(filepath.Dir(full), 0700))
		tags := []string{"ALBUM=Date pattern album", "ALBUMARTIST=Artist", "ARTIST=Artist", fmt.Sprintf("TITLE=Track %d", n+1), "DISCNUMBER=1", fmt.Sprintf("TRACKNUMBER=%02d", n+1), "TOTALDISCS=1", "TOTALTRACKS=10", "DATE=" + date}
		data := tagFixture(t, tags)
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}
	for _, name := range []string{"cover.jpg", "rip.log", "offset.log", "track.lrc", "playlist.m3u", "album.cue"} {
		full := filepath.Join(root, "date-pattern", name)
		data := []byte(name)
		if name == "album.cue" {
			data = []byte("TITLE \"Date pattern album\"\nPERFORMER \"Artist\"\n")
			for n := 1; n <= 10; n++ {
				data = append(data, []byte(fmt.Sprintf("FILE \"%02d.flac\" WAVE\nTRACK %02d AUDIO\nINDEX 01 00:00:00\n", n, n))...)
			}
		}
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}
	// 无重叠曲位的不同目录号不能证明两个独立收藏；保留一个待核查候选。
	write("nonoverlap", "01.flac", "CAT-A", 1, nil)
	write("nonoverlap", "02.flac", "CAT-B", 2, nil)
	// 相同身份及重复曲位同样不能自行决定版本归属。
	write("duplicate", "01.flac", "CAT-A", 1, nil)
	write("duplicate", "02.flac", "CAT-A", 1, nil)

	// 不完整标签不能成为连接两个明确冲突版本的桥梁。
	write("conflict", "a.flac", "CAT-A", 1, nil)
	write("conflict", "b.flac", "CAT-B", 1, nil)
	write("conflict", "unknown.flac", "", 2, nil)
	// 同名及相容标签也不能跨目录自动归组。
	write("independent", "01.flac", "CAT-A", 1, nil)
	// 同一日期的不同精度可以相容，但粗粒度年份不能连接不同月份。
	write("date-compatible", "01.flac", "CAT-A", 1, []string{"DATE=2021"})
	write("date-compatible", "02.flac", "CAT-A", 2, []string{"DATE=2021-05"})
	write("date-compatible", "03.flac", "CAT-A", 3, []string{"DATE=2021-05-01"})
	write("date-conflict", "01.flac", "CAT-A", 1, []string{"DATE=2021-05"})
	write("date-conflict", "02.flac", "CAT-A", 2, []string{"DATE=2021"})
	write("date-conflict", "03.flac", "CAT-A", 3, []string{"DATE=2021-06"})
	write("date-invalid", "01.flac", "CAT-A", 1, []string{"DATE=2021"})
	write("date-invalid", "02.flac", "CAT-A", 2, []string{"DATE=2021-02-30"})

	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.ArchiveCandidates(ctx, scan.StorageID, ".")
	check(t, err)
	counts := map[string]int{}
	members := map[string]int{}
	seen := map[int64]bool{}
	for _, row := range rows {
		counts[row.Directory]++
		if row.Directory == "title-only" && (row.Name != "Known album title" || row.Artist != "") {
			t.Fatal("已知标题不能依赖署名", row)
		}
		if row.Directory == "date-pattern" || row.Directory == "nonoverlap" || row.Directory == "duplicate" {
			want := "optional_tags_require_review"
			if row.Directory == "duplicate" {
				want = "duplicate_position"
			}
			found := false
			for _, reason := range row.Reasons {
				found = found || reason == want
			}
			if !found {
				t.Errorf("缺少实际审核提示 %s：%+v", want, row)
			}
		}
		if row.Directory != "core-conflict" && row.Directory != "physical-ten" && row.Directory != "title-only" && row.Artist != "Artist" {
			t.Errorf("明确专辑署名应在候选阶段显示：%+v", row)
		}
		hasA, hasB := false, false
		for _, member := range row.Members {
			members[row.Directory]++
			if member.ID <= 0 || member.VersionID <= 0 || seen[member.ID] {
				t.Errorf("成员重复或缺少固定版本：%+v", member)
			}
			seen[member.ID] = true
			if member.Path == "conflict/a.flac" {
				hasA = true
			}
			if member.Path == "conflict/b.flac" {
				hasB = true
			}
		}
		if hasA && hasB {
			t.Error("缺失目录号的成员不能导致两个明确冲突版本合并")
		}
	}
	t.Logf("合成反例：相容目录候选=%d 成员=%d；冲突目录候选=%d 成员=%d", counts["compatible"], members["compatible"], counts["conflict"], members["conflict"])
	if counts["compatible"] != 1 || members["compatible"] != 10 {
		t.Errorf("相容十轨应建议一份档案，实际候选=%d 成员=%d", counts["compatible"], members["compatible"])
	}
	if counts["conflict"] < 2 || members["conflict"] != 3 || counts["independent"] != 1 || members["independent"] != 1 || len(seen) != len(hashes) {
		t.Errorf("冲突、独立目录或成员覆盖不符：候选=%v 成员=%v", counts, members)
	}
	if counts["date-compatible"] != 1 || members["date-compatible"] != 3 || counts["date-conflict"] != 1 || members["date-conflict"] != 3 || counts["date-invalid"] != 1 || members["date-invalid"] != 2 {
		t.Errorf("日期资料差异不应拆散物理档案：候选=%v 成员=%v", counts, members)
	}
	if counts["core-compatible"] != 1 || members["core-compatible"] != 10 || counts["core-conflict"] != 1 || members["core-conflict"] != 3 {
		t.Errorf("核心标签差异不应独立决定档案身份：候选=%v 成员=%v", counts, members)
	}
	if counts["date-pattern"] != 1 || members["date-pattern"] != 16 || counts["nonoverlap"] != 1 || members["nonoverlap"] != 2 || counts["duplicate"] != 1 || members["duplicate"] != 2 {
		t.Fatal("物理收藏保留或歧义处理不符", counts, members)
	}
	t.Log("V070_PHYSICAL_DATE_PATTERN_PASS tracks=10 attachments=6 date_conflict=true one_candidate=true nonoverlap_preserved=true duplicate_review=true")
	if counts["physical-ten"] != 1 || members["physical-ten"] != 17 {
		t.Fatal("十轨及七张图片必须保留为一份物理收藏建议", counts, members)
	}
	t.Log("V070_PHYSICAL_COLLECTION_PASS tracks=10 attachments=7 conflicting_edition_tags=true one_candidate=true")
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Error("候选分析不应建立正式档案")
	}
	for path, want := range hashes {
		data, err := os.ReadFile(path)
		check(t, err)
		if sha256.Sum256(data) != want {
			t.Errorf("候选分析修改原件：%s", path)
		}
	}
}
