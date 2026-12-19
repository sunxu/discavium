package archive

import (
	"io"
	"sort"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/flac"
	"github.com/sunxu/discavium/internal/wave"
)

// AudioMetadata 仅用于新增 WAV/APE 的格式事实；既有 FLAC 原始块元数据合同不变。
// 标签状态与容器结构可读性、原件可用性分别记录。
type AudioMetadata struct {
	Encoding      string      `json:"encoding"`
	SampleRate    uint32      `json:"sample_rate"`
	Channels      uint8       `json:"channels"`
	BitsPerSample uint8       `json:"bits_per_sample"`
	TotalSamples  uint64      `json:"total_samples"`
	Comments      []string    `json:"comments"`
	TagState      string      `json:"tag_state"`
	WAV           *wave.Info  `json:"wav,omitempty"`
	APE           *ape.Format `json:"ape,omitempty"`
}

func supportedAudioFormat(format string) bool {
	return format == "flac" || format == "wav" || format == "ape"
}

// identifyAudioFormat 只按实际容器标识选择解析器。未识别内容仍保留原扩展名线索，
// 音频扩展名候选由对应解析器明确失败，绝不静默伪造成已解析音频。
func identifyAudioFormat(r io.ReaderAt, size int64, hint string) string {
	if size >= 4 {
		var b [12]byte
		n, _ := r.ReadAt(b[:], 0)
		if n >= 4 {
			switch string(b[:4]) {
			case "fLaC":
				return "flac"
			case "MAC ":
				return "ape"
			case "RIFF", "RF64", "RIFX":
				if n >= 12 && string(b[8:]) == "WAVE" {
					return "wav"
				}
			}
		}
	}
	return hint
}

func inspectAudio(r io.ReaderAt, size int64, format string) (any, error) {
	switch format {
	case "flac":
		return flac.Parse(r, size)
	case "wav":
		w, err := wave.Inspect(r, size)
		if err != nil {
			return nil, err
		}
		f := w.Format
		out := AudioMetadata{Encoding: "pcm_integer", SampleRate: uint32(f.Rate), Channels: uint8(f.Channels), BitsPerSample: uint8(f.Bits), TotalSamples: uint64(w.Samples), Comments: []string{}, TagState: "none", WAV: &w}
		// INFO 原始键在 WAV 结构中保留；仅已知文本字段转换为现有审核键。
		keys := map[string]string{"INAM": "TITLE", "IART": "ARTIST", "IPRD": "ALBUM", "ICRD": "DATE", "ITRK": "TRACKNUMBER", "IGNR": "GENRE", "ICMT": "COMMENT"}
		ordered := make([]string, 0, len(w.Tags))
		for k := range w.Tags {
			ordered = append(ordered, k)
		}
		sort.Strings(ordered)
		for _, k := range ordered {
			name := keys[k]
			if name == "" {
				name = k
			}
			for _, v := range w.Tags[k] {
				out.Comments = append(out.Comments, name+"="+v)
			}
		}
		if w.TagsIncomplete {
			out.TagState = "partial"
		} else if len(out.Comments) > 0 {
			out.TagState = "parsed"
		}
		return out, nil
	case "ape":
		f, err := ape.Inspect(r, size)
		if err != nil {
			return nil, err
		}
		tags := ape.InspectTags(r, size)
		out := AudioMetadata{Encoding: "ape_integer", SampleRate: uint32(f.Rate), Channels: uint8(f.Channels), BitsPerSample: uint8(f.Bits), TotalSamples: uint64(f.Samples), Comments: tags.Comments, TagState: "none", APE: &f}
		if tags.Incomplete {
			out.TagState = "partial"
		} else if len(tags.Comments) > 0 {
			out.TagState = "parsed"
		}
		return out, nil
	default:
		return nil, ErrInvalidReleaseData
	}
}

func (v VersionDetail) audioFacts() (rate uint32, channels, bits uint8, samples uint64, comments []string, ok bool) {
	if v.ParseState != "metadata_parsed" {
		return
	}
	if v.Format == "flac" && v.Metadata != nil {
		m := v.Metadata
		return m.SampleRate, m.Channels, m.BitsPerSample, m.TotalSamples, m.Comments, true
	}
	if (v.Format == "wav" || v.Format == "ape") && v.Audio != nil {
		m := v.Audio
		return m.SampleRate, m.Channels, m.BitsPerSample, m.TotalSamples, m.Comments, true
	}
	return
}
