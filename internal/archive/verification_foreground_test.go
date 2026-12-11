package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/cue"
)

// VerifyBatch 在取得独占校验锁后才首次调用 Err。仅测试同步起点；
// 不暂停实际 I/O，不修改生产 Store，不在校验抢锁前用 TryLock 竞争。
type verificationStartContext struct {
	context.Context
	once    sync.Once
	entered chan struct{}
	resume  chan struct{}
}

func (c *verificationStartContext) Err() error {
	c.once.Do(func() {
		close(c.entered)
		<-c.resume
	})
	return c.Context.Err()
}

// 用真实 Store、固定 CUE 虚拟句柄和校验批次观察并发正确性。
// 小型合成文件、缓存及 Runner 不代表独立物理介质或生产前台延迟 SLA。
func TestVerificationForegroundEvidence(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, audio, cueData := cueAuthorizedFixture(t, cue.EncodingUTF8)
	unit := []byte("Discavium S3a synthetic verification evidence\n")
	pressure := bytes.Repeat(unit, (32<<20)/len(unit))
	pressurePath := filepath.Join(root, "verification-pressure.log")
	check(t, os.WriteFile(pressurePath, pressure, 0600))
	_, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	targets := []VerificationTarget{{LocationID: req.Audio.LocationID, VersionID: req.Audio.VersionID}}
	for _, f := range files {
		if f.Path == "verification-pressure.log" {
			targets = append(targets, VerificationTarget{LocationID: f.ID, VersionID: f.VersionID})
		}
	}
	if len(targets) != 2 {
		t.Fatal("未登记合成校验文件", files)
	}
	r, err := s.CreateRelease(ctx, Release{Title: "Foreground verification"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	number, title := int64(1), "Foreground track"
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &number, Title: &title})
	check(t, err)
	req.TargetDiscID = d.ID
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	_, err = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "s3a-foreground-verify-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}})
	check(t, err)
	snapshot, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if len(snapshot.Files()) != 1 || snapshot.Files()[0].TrackID != tr.ID {
		t.Fatal("未得到固定发布候选", snapshot.Files())
	}
	v, err := snapshot.Open(ctx, snapshot.Files()[0].Path)
	check(t, err)
	defer v.Close()
	want, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	check(t, err)
	if len(want) == 0 || v.HeaderSize() >= v.Size() {
		t.Fatal("无真实虚拟帧输出")
	}
	// 同一实际句柄在空闲和批次期间分别执行有界的随机偏移读取。
	read := func(i int) time.Duration {
		t.Helper()
		offset := (i * 37) % len(want)
		if i%2 == 0 {
			header := int(v.HeaderSize())
			offset = header + (i*37)%(len(want)-header)
		}
		size := min(257, len(want)-offset)
		got := make([]byte, size)
		start := time.Now()
		n, err := v.ReadAt(got, int64(offset))
		elapsed := time.Since(start)
		if err != nil && err != io.EOF {
			check(t, err)
		}
		if n != size || !bytes.Equal(got, want[offset:offset+size]) {
			t.Fatal("前台虚拟字节变化", i, n)
		}
		return elapsed
	}
	var idleMax time.Duration
	for i := 0; i < 64; i++ {
		idleMax = max(idleMax, read(i))
	}
	type finished struct {
		batch VerificationBatch
		err   error
		at    time.Time
	}
	gate := &verificationStartContext{Context: ctx, entered: make(chan struct{}), resume: make(chan struct{})}
	done := make(chan finished, 1)
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		batch, err := s.VerifyBatch(gate, targets)
		done <- finished{batch, err, time.Now()}
	}()
	defer func() { <-joined }()
	select {
	case <-gate.entered:
	case early := <-done:
		t.Fatal("校验未进入有效批次", early.err)
	}
	start := time.Now()
	close(gate.resume)
	type observation struct {
		start, end time.Time
		elapsed    time.Duration
		busy       bool
	}
	var observed []observation
	// 不把仅进入 goroutine 或排队的时间冒充校验活跃时间。
	verificationBusy := func() bool {
		if s.verifyMu.TryLock() {
			s.verifyMu.Unlock()
			return false
		}
		return true
	}
	var result finished
	complete := false
	for i := 0; i < 512 && !complete; i++ {
		select {
		case result = <-done:
			complete = true
		default:
			busyBefore := verificationBusy()
			at := time.Now()
			elapsed := read(i)
			end := time.Now()
			busyAfter := verificationBusy()
			observed = append(observed, observation{at, end, elapsed, busyBefore && busyAfter})
			runtime.Gosched()
		}
	}
	if !complete {
		result = <-done
	}
	check(t, result.err)
	if len(result.batch.Items) != 2 || result.batch.Items[0].State != "baseline" || result.batch.Items[1].State != "baseline" ||
		result.batch.Items[0].Verification == nil || result.batch.Items[1].Verification == nil ||
		result.batch.ChargedBytes != int64(len(audio)+len(pressure)+2) {
		t.Fatal("实际校验证据或预算不符", result.batch)
	}
	for i, original := range [][]byte{audio, pressure} {
		digest := sha256.Sum256(original)
		if result.batch.Items[i].Verification.Digest != hex.EncodeToString(digest[:]) {
			t.Fatal("校验摘要不符", i)
		}
	}
	var overlap int
	var concurrentMax time.Duration
	for _, v := range observed {
		if v.busy && !v.start.Before(start) && !v.end.After(result.at) {
			overlap++
			concurrentMax = max(concurrentMax, v.elapsed)
		}
	}
	again, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	check(t, err)
	if !bytes.Equal(again, want) {
		t.Fatal("校验提交污染旧虚拟句柄")
	}
	nextSnapshot, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if len(nextSnapshot.Files()) != 1 || nextSnapshot.Files()[0].TrackID != tr.ID {
		t.Fatal("校验后冻结布局不完整", nextSnapshot.Files())
	}
	next, err := nextSnapshot.Open(ctx, nextSnapshot.Files()[0].Path)
	check(t, err)
	after, err := io.ReadAll(io.NewSectionReader(next, 0, next.Size()))
	check(t, err)
	check(t, next.Close())
	if !bytes.Equal(after, want) {
		t.Fatal("校验提交改变新虚拟输出")
	}
	for name, original := range map[string][]byte{"A.flac": audio, "A.cue": cueData, "verification-pressure.log": pressure} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, original) {
			t.Fatal("原件发生变化", name)
		}
	}
	if overlap == 0 {
		t.Log("V050_VERIFY_FOREGROUND_OVERLAP_NOT_OBSERVED")
	}
	t.Logf("V050_VERIFY_FOREGROUND_CORRECTNESS_PASS source_unchanged=true old_new_bytes_equal=true batch_bytes=%d observed_reads=%d verification_lock_overlap_reads=%d idle_max_us=%d concurrent_max_us=%d batch_ms=%d physical_io_sla=NOT_RUN", result.batch.ChargedBytes, len(observed), overlap, idleMax.Microseconds(), concurrentMax.Microseconds(), result.at.Sub(start).Milliseconds())
}
