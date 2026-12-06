package flac

import (
	"bytes"
	"errors"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCompositeViewBudgetHint(t *testing.T) {
	cases := [][]cue.Span{
		{{Source: 0, Start: 0, End: 64}, {Source: 1, Start: 0, End: 80}},
		{{Source: 0, Start: 7, End: 61}, {Source: 1, Start: 3, End: 75}},
		{{Source: 0, Start: 63, End: 64}, {Source: -1, Start: 0, End: 2}, {Source: 1, Start: 0, End: 2}, {Source: 0, Start: 0, End: 7}, {Source: 1, Start: 15, End: 49}},
		{{Source: 0, Start: 17, End: 64}, {Source: -1, Start: 0, End: 44100}, {Source: 1, Start: 0, End: 19}},
	}
	for _, spec := range []struct{ rate, bps int }{{44100, 16}, {96000, 24}} {
		sources, _ := sampleSources(t, spec.rate, spec.bps)
		img, err := PrepareCover(makeViewCover(t, "image/png"))
		if err != nil {
			t.Fatal(err)
		}
		for _, spans := range cases {
			comments := []string{"TITLE=复合预算", "ALBUM=独立验收"}
			hint, err := CompositeViewBudgetHint(sources, spans, comments, img)
			if err != nil || hint <= 0 || hint >= sampleTestBudget {
				t.Fatal("预留不符", hint, err)
			}
			v, err := NewSampleView(t.Context(), sources, spans, comments, img, hint)
			if err != nil {
				t.Fatal(err)
			}
			oracle, err := NewSampleView(t.Context(), sources, spans, comments, img, sampleTestBudget)
			if err != nil {
				t.Fatal(err)
			}
			if v.RetainedBytes() > hint || !bytes.Equal(readSampleView(t, v), readSampleView(t, oracle)) {
				t.Fatal("预留或输出不符")
			}
		}
		for _, spans := range [][]cue.Span{
			{{Source: 0, Start: 0, End: 64}, {Source: 2, Start: 0, End: 80}},
			{{Source: 0, Start: 0, End: 65}, {Source: 1, Start: 0, End: 80}},
			{{Source: 0, Start: 0, End: 64}, {Source: 1, Start: 0, End: 80}, {Source: -1, Start: 0, End: 4096 * maxSampleViewRuns}},
			{{Source: 0, Start: 0, End: 64}},
		} {
			if _, err := CompositeViewBudgetHint(sources, spans, nil, nil); !errors.Is(err, ErrSampleViewBudget) {
				t.Fatal("无效复合预算未拒绝", err)
			}
		}
	}
	t.Log("CUE_COMPOSITE_BUDGET_PASS cases=8 exact_output=true bounded=true invalid_rejected=true")
}
