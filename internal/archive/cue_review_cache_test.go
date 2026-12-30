package archive

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEReviewCacheBoundsAndIsolation(t *testing.T) {
	var c cueReviewCache
	at := time.Now()
	request := cueReviewRequestHash(UngroupedCUEPlanRequest{Mode: cue.AppendGap})
	frame := cueReviewFrame{change: "test-witness"}
	entry := cueReviewWitness{at: at, request: request, frames: []cueReviewFrame{frame}}
	c.put("expired", entry)
	if _, reason := c.take("expired", request, at.Add(cueReviewCacheTTL+time.Second)); reason != "expired" {
		t.Fatal(reason)
	}
	c.put("changed", entry)
	if _, reason := c.take("changed", [32]byte{1}, at); reason != "request_changed" {
		t.Fatal(reason)
	}
	if _, reason := c.take("changed", request, at); reason != "missing_or_consumed" {
		t.Fatal(reason)
	}
	c.put("not_trusted", cueReviewWitness{at: at, request: request, frames: []cueReviewFrame{{}}})
	if _, reason := c.take("not_trusted", request, at); reason != "missing_or_consumed" {
		t.Fatal(reason)
	}
	for i := 0; i < cueReviewCacheLimit+1; i++ {
		e := entry
		e.at = at.Add(time.Duration(i) * time.Millisecond)
		c.put(fmt.Sprint(i), e)
	}
	if len(c.entries) != cueReviewCacheLimit {
		t.Fatal(len(c.entries))
	}
	if _, reason := c.take("0", request, at); reason != "missing_or_consumed" {
		t.Fatal("未清理最旧结果", reason)
	}
	var hits atomic.Int64
	var wg sync.WaitGroup
	for i := 1; i <= cueReviewCacheLimit; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if e, reason := c.take(fmt.Sprint(i), request, at.Add(time.Second)); reason == "candidate" && e.frames[0].change == "test-witness" {
				hits.Add(1)
			}
			if _, reason := c.take(fmt.Sprint(i), request, at); reason != "missing_or_consumed" {
				t.Error(reason)
			}
		}(i)
	}
	wg.Wait()
	if hits.Load() != cueReviewCacheLimit {
		t.Fatal(hits.Load())
	}
}

func TestCUEReviewMultipleSourcesAndConfirmation(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	a, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	raw := []byte("TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\nFILE \"B.flac\" WAVE\nTRACK 03 AUDIO\nTITLE \"Third\"\nINDEX 01 00:00:00\n")
	for path, data := range map[string][]byte{"A.flac": a, "B.flac": b, "Album.cue": raw} {
		check(t, os.WriteFile(filepath.Join(root, path), data, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	by := map[string]UngroupedSource{}
	for _, f := range files {
		by[f.Path] = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	}
	req := UngroupedCUEPlanRequest{CUE: by["Album.cue"], Audio: by["A.flac"], AdditionalAudio: []UngroupedSource{by["B.flac"]}, Mode: cue.AppendGap}
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	p, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	if len(p.Tracks) != 3 || len(p.AudioEvidence) != 2 || !strings.Contains(logs.String(), " builds=2 reused=0 ") {
		t.Fatal(p, logs.String())
	}
	reliable := !strings.Contains(logs.String(), "built_untrusted_change_observation")
	// 不同间隙选项的请求具有不同计划证据，不能覆盖前一个请求。
	second := req
	second.Mode = cue.OmitGap
	q, err := s.PreviewUngroupedCUEPlan(ctx, second)
	check(t, err)
	if p.Token == q.Token {
		t.Fatal("不同计划得到相同令牌")
	}
	for _, w := range []UngroupedCUEPlan{p, q} {
		logs.Reset()
		got, err := s.PreviewUngroupedCUEForExternal(ctx, w.Request, w.Token)
		check(t, err)
		if !reflect.DeepEqual(w, got) {
			t.Fatal("两次采样计划不一致")
		}
		if reliable {
			if !strings.Contains(logs.String(), " builds=0 reused=2 scan_bytes=0 ") {
				t.Fatal(logs.String())
			}
		} else if !strings.Contains(logs.String(), " builds=2 reused=0 ") {
			t.Fatal("不可信文件系统未重验", logs.String())
		}
	}
	// 留一个尚未消费的计划证据，正式确认必须不碰缓存。
	p, err = s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	draft := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc}
	for _, tr := range p.Tracks {
		if tr.Draft == nil {
			t.Fatal(tr)
		}
		draft.Additions = append(draft.Additions, *tr.Draft)
	}
	input := ReviewedArchive{RequestKey: "cue-review-confirm-cache-boundary-001", Name: "CUE", Holding: "held", Sources: []UngroupedSource{req.CUE, req.Audio, req.AdditionalAudio[0]}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: p.Token, Coverage: "whole", Registration: &draft}}
	logs.Reset()
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.CUE == nil || receipt.Archive.CollectionState != "held" || len(receipt.CUE.Mappings) != 3 {
		t.Fatal(receipt)
	}
	if !strings.Contains(logs.String(), "stage=confirm") || !strings.Contains(logs.String(), " builds=2 reused=0 ") {
		t.Fatal("确认跳过独立重验", logs.String())
	}
	for path, expected := range map[string][]byte{"A.flac": a, "B.flac": b, "Album.cue": raw} {
		got, err := os.ReadFile(filepath.Join(root, path))
		check(t, err)
		if !bytes.Equal(got, expected) {
			t.Fatal("原件变化")
		}
	}
	t.Logf("FIX01_MULTI_SOURCE_CONFIRM_PASS reliable_change=%t first_source_tracks=2 physical_sources=2 confirm_full=true held=true unchanged=true", reliable)
}
