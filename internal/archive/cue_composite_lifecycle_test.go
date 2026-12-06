package archive

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

// 仅验证实际多源读取及生命周期；不伪造业务确认或快照证据。
func TestCUECompositeSourceLifecycle(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, a, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	path := filepath.Join(root, "B.flac")
	check(t, os.WriteFile(path, b, 0600))
	_, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	var secondID int64
	for _, file := range files {
		if file.Path == "B.flac" {
			secondID = file.ID
		}
	}
	if secondID == 0 {
		t.Fatal("第二来源缺失")
	}
	first, err := s.openVerifiedObservation(ctx, req.Audio.LocationID)
	check(t, err)
	second, err := s.openVerifiedObservation(ctx, secondID)
	if err != nil {
		first.close()
		t.Fatal(err)
	}
	released := 0
	v := &VirtualTrack{observation: first, additionalObservations: []*verifiedObservation{second}, release: func() { released++ }}
	defer v.Close()
	var sources []flac.IndexedSource
	for _, obs := range []*verifiedObservation{first, second} {
		idx, err := flac.BuildFrameIndex(ctx, obs.file, obs.source.size, 1<<20)
		check(t, err)
		sources = append(sources, flac.IndexedSource{Index: idx, Reader: obs.file})
	}
	spans := []cue.Span{{Source: 0, Start: 0, End: 588}, {Source: 1, Start: 0, End: 588}}
	hint, err := flac.CompositeViewBudgetHint(sources, spans, nil, nil)
	check(t, err)
	view, err := flac.NewSampleView(ctx, sources, spans, nil, nil, hint)
	check(t, err)
	v.view, v.size, v.headerSize = view, view.Size(), view.HeaderSize()
	got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	check(t, err)
	m, err := flac.Parse(bytes.NewReader(got), int64(len(got)))
	check(t, err)
	if m.TotalSamples != 1176 || int64(len(got)) != v.Size() {
		t.Fatal("复合读取不符")
	}
	// 改变第二来源，即使请求头部或第一来源，也必须整次拒绝。
	st, err := os.Stat(path)
	check(t, err)
	check(t, os.Chtimes(path, st.ModTime().Add(1000000000), st.ModTime().Add(1000000000)))
	buf := bytes.Repeat([]byte{0xff}, 16)
	if n, err := v.ReadAt(buf, 0); n != 0 || !errors.Is(err, ErrReleaseConflict) || !bytes.Equal(buf, make([]byte, len(buf))) {
		t.Fatal("第二来源冲突未整次拒绝", n, err)
	}
	check(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
	if n, err := v.ReadAt(buf, 0); n != 0 || !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("冲突句柄被恢复", n, err)
	}
	check(t, v.Close())
	check(t, v.Close())
	if released != 1 {
		t.Fatal("租约重复释放", released)
	}
	for _, obs := range []*verifiedObservation{first, second} {
		// Windows Stat 可返回底层 ERROR_INVALID_HANDLE；用重复 Close 验证 Go 句柄状态。
		if err := obs.file.Close(); !errors.Is(err, os.ErrClosed) {
			t.Fatal("文件句柄未关闭", err)
		}
		if _, err := obs.root.Stat("."); err == nil {
			t.Fatal("根句柄未关闭", err)
		}
	}
	for name, want := range map[string][]byte{"A.flac": a, "B.flac": b} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(raw, want) {
			t.Fatal("原件被修改", name)
		}
	}
	t.Log("CUE_COMPOSITE_LIFECYCLE_PASS sources=2 samples=1176 second_conflict=true whole_read_rejected=true latched=true all_handles_closed=true release_once=true source_bytes_unchanged=true")
}
