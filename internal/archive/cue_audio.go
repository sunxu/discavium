package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"reflect"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
	"github.com/sunxu/discavium/internal/wave"
)

func validCUEAudio(v VersionDetail) bool {
	r, c, b, n, _, ok := v.audioFacts()
	return ok && r > 0 && c > 0 && b > 0 && n > 0 && n <= uint64(1<<63-1)
}
func cueSourceSpec(f cueAudioSource) cue.Source {
	r, c, b, n, _, _ := f.detail.audioFacts()
	return cue.Source{Name: path.Base(f.observed.path), Samples: int64(n), Rate: int(r), Bits: int(b), Channels: int(c)}
}
func cueAudioMetadataStable(a *verifiedObservation, v VersionDetail) bool {
	if a == nil || !validCUEAudio(v) || a.source.size != v.Size {
		return false
	}
	actual, err := inspectAudio(a.file, v.Size, v.Format)
	if err != nil {
		return false
	}
	if v.Format == "flac" {
		return reflect.DeepEqual(actual, *v.Metadata)
	}
	return reflect.DeepEqual(actual, *v.Audio)
}
func cueSourceFormats(sources []cueAudioSource) []string {
	var formats []string
	raw := false
	for _, s := range sources {
		formats = append(formats, s.detail.Format)
		raw = raw || s.detail.Format != "flac"
	}
	if !raw {
		return nil
	}
	return formats
}
func cueReceiptSourceMatches(p CUEPreview, index int, v VersionDetail, end int64) bool {
	r, _, b, n, _, ok := v.audioFacts()
	if !ok || end <= 0 || uint64(end) > n || int(r) != p.Rate || int(b) != p.Bits {
		return false
	}
	if len(p.SourceFormats) == 0 {
		return v.Format == "flac"
	}
	return len(p.SourceFormats) == len(p.Request.audioBindings()) && index >= 0 && index < len(p.SourceFormats) && p.SourceFormats[index] == v.Format
}

// 历史 FLAC 收据及其令牌字节完全沿用；新增格式固定实际容器元数据及证据类型。
func sealCUEPreviewSources(p CUEPreview, c any, observations []any, sources []cueAudioSource) (string, error) {
	if len(p.SourceFormats) == 0 {
		var metadata []flac.Metadata
		for _, s := range sources {
			metadata = append(metadata, *s.detail.Metadata)
		}
		return sealCUEPreview(p, c, observations, metadata)
	}
	p.Token = ""
	type detail struct {
		Format string
		FLAC   *flac.Metadata
		Audio  *AudioMetadata
	}
	var metadata []detail
	for _, s := range sources {
		metadata = append(metadata, detail{s.detail.Format, s.detail.Metadata, s.detail.Audio})
	}
	raw, err := json.Marshal(struct {
		Rule         int
		Preview      CUEPreview
		CUE          any
		Observations []any
		Metadata     []detail
	}{6, p, c, observations, metadata})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// 不把跨不同编码路径组合误报为可确认。WAV/APE 复合必须具有相同 PCM 规格。
func cueTrackFormatsSupported(t CUETrackPreview, sources []cueAudioSource) bool {
	flacSource, pcmSource := false, false
	var format wave.Format
	for _, sp := range t.Spans {
		if sp.Source < 0 {
			continue
		}
		if sp.Source >= len(sources) {
			return false
		}
		v := sources[sp.Source].detail
		if v.Format == "flac" {
			flacSource = true
			continue
		}
		f, _, err := pcmCueFormat(v)
		if err != nil || (pcmSource && f != format) {
			return false
		}
		pcmSource = true
		format = f
	}
	return !(flacSource && pcmSource)
}
