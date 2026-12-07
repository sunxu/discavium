package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// S03/S04/S06/S07 的有限合成子集；真值在候选计算前固定，
// 同录音不合并发行身份，部分结构不证明整版持有。
func TestLocalCandidateFiniteAcceptance(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	original := map[string][]byte{}
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("%02d.flac", i)
		original[name] = tagFixture(t, []string{"ALBUM=同名 Album", "CATALOGNUMBER=CN-10", "DISCNUMBER=01/1", fmt.Sprintf("TRACKNUMBER=%02d/10", i), fmt.Sprintf("TITLE=曲目 %02d", i)})
		check(t, os.WriteFile(filepath.Join(root, name), original[name], 0600))
	}
	original["unknown.flac"] = tagFixture(t, []string{"ALBUM=同名 Album", "DISCNUMBER=1", "TRACKNUMBER=A1", "TITLE=未知"})
	original["duplicate.flac"] = tagFixture(t, []string{"ALBUM=同名 Album", "DISCNUMBER=1", "TRACKNUMBER=1", "TITLE=重复"})
	for _, name := range []string{"unknown.flac", "duplicate.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), original[name], 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 50)
	check(t, err)
	g, err := s.CreateGroup(ctx, "fixture")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 50)
	check(t, err)
	byName := map[string]TagSource{}
	for _, f := range files {
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				byName[f.Path] = TagSource{MemberID: m.ID, VersionID: f.VersionID}
			}
		}
	}
	sources := []TagSource{}
	for i := 1; i <= 10; i++ {
		sources = append(sources, byName[fmt.Sprintf("%02d.flac", i)])
	}
	one := int64(1)
	recording, err := s.CreateRecording(ctx, Recording{Title: "曲目 01"})
	check(t, err)
	create := func(count int, catalog string) Release {
		t.Helper()
		r, err := s.CreateRelease(ctx, Release{Title: "同名 Album", CatalogNumber: &catalog})
		check(t, err)
		d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
		check(t, err)
		for i := 1; i <= count; i++ {
			n, title := int64(i), fmt.Sprintf("曲目 %02d", i)
			track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
			check(t, err)
			if i == 1 {
				_, err = s.ConfirmTrackRecording(ctx, track.ID, recording.ID, 1)
				check(t, err)
			}
		}
		return r
	}
	other := create(11, "CN-11")
	want := create(10, "CN-10")
	preview, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名 Album")
	check(t, err)
	if len(preview.Candidates) != 2 || preview.Candidates[0].Release.ID != want.ID || preview.Candidates[1].Release.ID != other.ID {
		t.Fatal("独立真值发行未召回或目录号冲突排序错误", preview)
	}
	if preview.Candidates[0].StructureState != "positions_equal" || preview.Candidates[1].StructureState != "partial_or_unknown" || preview.Candidates[1].KnownTracks != 11 || preview.Candidates[1].MatchedTracks != 10 {
		t.Fatal("结构差异未保留", preview)
	}
	partial, err := s.LocalReleaseCandidates(ctx, g.ID, sources[:9], "同名 Album")
	check(t, err)
	if len(partial.Candidates) != 2 || partial.Candidates[0].StructureState != "partial_or_unknown" {
		t.Fatal("部分来源被误当全结构", partial)
	}
	ambiguousSources := []TagSource{sources[0], byName["duplicate.flac"], byName["unknown.flac"]}
	ambiguous, err := s.LocalReleaseCandidates(ctx, g.ID, ambiguousSources, "同名 Album")
	check(t, err)
	for _, c := range ambiguous.Candidates {
		if len(c.Tracks) != 3 || c.Tracks[0].State != "ambiguous" || c.Tracks[1].State != "ambiguous" || c.Tracks[2].State != "unknown" || c.MatchedTracks != 0 {
			t.Fatal("重复或未知轨号被猜测关联", c)
		}
	}
	// 候选超过上限必须整项拒绝，而非截断制造假召回率。
	// 49 个仅用于超限反例的干扰项不测试逐条提交；一次事务真实登记。
	start := time.Now()
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	for i := 0; i < 49; i++ {
		_, err := createRelease(ctx, tx, Release{Title: "同名 Album"})
		check(t, err)
	}
	check(t, tx.Commit())
	t.Logf("CI_TEST_COST test=TestLocalCandidateFiniteAcceptance phase=overflow_seed fixture_rows=49 fixture_commit_count=1 elapsed_ms=%d", time.Since(start).Milliseconds())
	if _, err := s.LocalReleaseCandidates(ctx, g.ID, sources, "同名 Album"); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("候选超限未拒绝", err)
	}
	artist, err := s.CreateArtist(ctx, Artist{Name: "Édith"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, want.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "Édith"}}))
	epoch := readProjectionTestEpoch(t, s.db, want.ID)
	conditions := ReleaseQuery{Title: "同名 Ａｌｂｕｍ", Artist: "e\u0301dith", ArtistID: artist.ID, CatalogNumber: "CN-10"}
	narrow, err := s.LocalReleaseCandidatesQuery(ctx, g.ID, sources, conditions)
	check(t, err)
	if len(narrow.Candidates) != 1 || narrow.Candidates[0].Release.ID != want.ID || narrow.Conditions == nil || *narrow.Conditions != conditions {
		t.Fatal("51同名候选未正确收窄", narrow)
	}
	byID, err := s.LocalReleaseCandidatesQuery(ctx, g.ID, sources, ReleaseQuery{ID: want.ID})
	check(t, err)
	if len(byID.Candidates) != 1 || byID.Candidates[0].EvidenceKey != narrow.Candidates[0].EvidenceKey {
		t.Fatal("筛选条件改变同一业务证据", byID)
	}
	for _, q := range []ReleaseQuery{{}, {Text: " "}, {GroupID: 1, Ungrouped: true}, {Title: "同名 Album"}} {
		if _, err := s.LocalReleaseCandidatesQuery(ctx, g.ID, sources, q); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("无条件、矛盾或过宽查询未拒绝", q, err)
		}
	}
	empty, err := s.LocalReleaseCandidatesQuery(ctx, g.ID, sources, ReleaseQuery{ID: want.ID, Artist: "不存在"})
	check(t, err)
	if len(empty.Candidates) != 0 || epoch != readProjectionTestEpoch(t, s.db, want.ID) {
		t.Fatal("组合查询不满足 AND 或改变代际", empty)
	}
	t.Log("V040_LOCAL_CANDIDATE_QUERY_PASS overflow_rejected=true narrow=true unicode=true evidence_same=true empty=true query_neutral=true")
	for _, table := range []string{"archive_release_link", "track_asset_link", "audio_asset"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("比较产生未授权关系", table, count)
		}
	}
	for name, raw := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(raw, got) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("N02_FINITE_ACCEPTANCE_PASS same_title_10_11=true known_truth_top5=1/1 partial=true unknown=true duplicate=true shared_recording=true overflow_rejected=true unauthorized_links=0 source_unchanged=true")
}

// 真实检验前五排序：每例先冻结来源及目标结构，六个干扰发行先登记，
// 目标发行最后登记。仅合成已知真值，不将同标签、同结构视为身份确认。
func TestLocalCandidateBoundedTop5(t *testing.T) {
	type track struct {
		disc, number int64
		title        string
	}
	single := make([]track, 10)
	for i := range single {
		single[i] = track{1, int64(i + 1), fmt.Sprintf("曲目 %02d", i+1)}
	}
	cases := []struct {
		name, album, catalog string
		tracks               []track
	}{
		{"single_disc", "Known Truth Album", "CD-001", single},
		{"double_disc", "双碟 Édition", "CD-002", []track{{1, 1, "第一楽章"}, {2, 1, "Deuxième"}}},
		{"digital_without_catalog", "Digital Fixture", "", []track{{1, 1, "Opening"}, {1, 2, "Closing"}, {1, 3, "Encore"}}},
	}
	hits := 0
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			setupStart := time.Now()
			root := t.TempDir()
			original := map[string][]byte{}
			for i, row := range tc.tracks {
				name := fmt.Sprintf("%02d.flac", i+1)
				tags := []string{"ALBUM=" + tc.album, "TITLE=" + row.title,
					fmt.Sprintf("DISCNUMBER=%02d", row.disc), fmt.Sprintf("TRACKNUMBER=%02d", row.number)}
				if tc.catalog != "" {
					tags = append(tags, "CATALOGNUMBER="+tc.catalog)
				}
				original[name] = tagFixture(t, tags)
				check(t, os.WriteFile(filepath.Join(root, name), original[name], 0600))
			}
			fileMS := time.Since(setupStart).Milliseconds()
			start := time.Now()
			s, err := Open(ctx, t.TempDir())
			check(t, err)
			defer s.Close()
			openMS := time.Since(start).Milliseconds()
			start = time.Now()
			_, err = s.Scan(ctx, root, false)
			check(t, err)
			files, err := s.List(ctx, 0, 50)
			check(t, err)
			if len(files) != len(tc.tracks) {
				t.Fatal("来源文件数不符", len(files))
			}
			g, err := s.CreateGroup(ctx, "known truth fixture")
			check(t, err)
			for _, f := range files {
				check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
			}
			members, err := s.Members(ctx, g.ID, 0, 50)
			check(t, err)
			sources := make([]TagSource, 0, len(files))
			for _, f := range files {
				for _, m := range members {
					if m.OriginalFileID == f.OriginalFileID {
						sources = append(sources, TagSource{MemberID: m.ID, VersionID: f.VersionID})
					}
				}
			}
			if len(sources) != len(files) {
				t.Fatal("来源成员数不符")
			}
			scanMemberMS := time.Since(start).Milliseconds()
			start = time.Now()
			// 候选排序不测试逐条提交语义；真实写入函数和约束不变，
			// 仅将本例的七个发行夹具合并为一个独立事务。
			tx, err := s.db.BeginTx(ctx, nil)
			check(t, err)
			defer tx.Rollback()
			fixtureRows := 0
			create := func(catalog string, rows []track) Release {
				t.Helper()
				r := Release{Title: tc.album}
				if catalog != "" {
					r.CatalogNumber = &catalog
				}
				r, err := createRelease(ctx, tx, r)
				check(t, err)
				fixtureRows++
				discs := map[int64]int64{}
				for _, row := range rows {
					d, exists := discs[row.disc]
					if !exists {
						disc, err := createDisc(ctx, tx, Disc{ReleaseID: r.ID, Number: &row.disc})
						check(t, err)
						fixtureRows++
						d = disc.ID
						discs[row.disc] = d
					}
					_, err = createReleaseTrack(ctx, tx, ReleaseTrack{DiscID: d, Number: &row.number, Title: &row.title})
					check(t, err)
					fixtureRows++
				}
				return r
			}
			changed := append([]track(nil), tc.tracks...)
			changed[len(changed)-1].title += " (alternate)"
			extra := append(append([]track(nil), tc.tracks...), track{99, 1, "Bonus"})
			shifted := append([]track(nil), tc.tracks...)
			for i := range shifted {
				shifted[i].disc += 10
			}
			// 同名、同目录号、缺轨、额外曲目及不同碟位均为实际候选。
			// 第一干扰项可与目标拥有完全相同的可观察证据，保留歧义。
			distractors := []Release{
				create(tc.catalog, tc.tracks),
				create(tc.catalog, changed),
				create("OTHER", tc.tracks[:len(tc.tracks)-1]),
				create(tc.catalog, extra),
				create("OTHER", shifted),
				create("", changed),
			}
			want := create(tc.catalog, tc.tracks)
			check(t, tx.Commit())
			seedMS := time.Since(start).Milliseconds()
			start = time.Now()
			p, err := s.LocalReleaseCandidates(ctx, g.ID, sources, tc.album)
			check(t, err)
			compareMS := time.Since(start).Milliseconds()
			start = time.Now()
			if len(p.Candidates) != 7 {
				t.Fatal("候选分母错误", len(p.Candidates))
			}
			rank := 0
			seen := map[int64]bool{}
			for i, candidate := range p.Candidates {
				if seen[candidate.Release.ID] || len(candidate.EvidenceKey) != 64 {
					t.Fatal("候选重复或缺失证据", candidate.Release.ID)
				}
				seen[candidate.Release.ID] = true
				if candidate.Release.ID == want.ID {
					rank = i + 1
					if candidate.StructureState != "positions_equal" || candidate.MatchedTracks != len(tc.tracks) {
						t.Fatal("真值结构不符", candidate)
					}
					if tc.catalog == "" && candidate.Fields[4].State != "unknown" {
						t.Fatal("未知目录号被推定", candidate.Fields[4])
					}
				}
			}
			for _, d := range distractors {
				if !seen[d.ID] || d.ID >= want.ID {
					t.Fatal("干扰项未实际参与或真值登记顺序错误", d.ID)
				}
			}
			if rank == 0 || rank > 5 {
				t.Fatal("已知真值未进入前五", rank)
			}
			for _, table := range []string{"archive_release_link", "track_asset_link", "audio_asset"} {
				var count int
				check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
				if count != 0 {
					t.Fatal("只读比较产生未授权关系", table, count)
				}
			}
			entries, err := os.ReadDir(root)
			check(t, err)
			if len(entries) != len(original) {
				t.Fatal("原始目录内容数量变化")
			}
			for name, raw := range original {
				got, err := os.ReadFile(filepath.Join(root, name))
				check(t, err)
				if !bytes.Equal(raw, got) {
					t.Fatal("原件变化", name)
				}
			}
			hits++
			t.Logf("CI_TEST_COST test=TestLocalCandidateBoundedTop5 case=%s fixture_files_ms=%d sqlite_open_ms=%d scan_members_ms=%d candidate_seed_ms=%d compare_ms=%d assertions_ms=%d fixture_rows=%d fixture_commit_count=1", tc.name, fileMS, openMS, scanMemberMS, seedMS, compareMS, time.Since(start).Milliseconds(), fixtureRows)
			t.Logf("N02_TOP5_CASE name=%s candidates=7 distractors=6 truth_last=true rank=%d ambiguous_identity_retained=true unauthorized_links=0 source_unchanged=true", tc.name, rank)
		})
	}
	if hits != len(cases) {
		t.Fatal("有限真值分母不完整", hits)
	}
	t.Logf("N02_BOUNDED_TOP5_PASS known_truth_top5=%d/%d candidates_per_case=7 unauthorized_links=0 source_unchanged=true", hits, len(cases))
}
