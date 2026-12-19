package archive

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/wave"
)

// 初始全进程解码并发边界：S0 的两个实际工作器证据支持 2 个工作器。
// 每工作器内有限 LRU，单帧另有 SDK 接入边界；此处不是 RSS 保证。
// 旧挂载、刷新及新快照也必须共用同一资源入口，不能按快照重复放大。
const pcmAPEWorkerLimit = 2

var pcmAPEWorkers = make(chan struct{}, pcmAPEWorkerLimit)

type pcmCueSource struct {
	observation *verifiedObservation
	detail      VersionDetail
}

type pcmCueOpener func(context.Context, *os.File) (*ape.Decoder, error)

type pcmCueLease struct {
	*wave.View
	decoders    map[int]*ape.Decoder
	drops       []func()
	releaseOnce sync.Once
}

// 调用方持有已授权的只读观察直至关闭租约，不能传入用户提供的解码器路径。
func buildPCMCUEView(ctx context.Context, sources []pcmCueSource, spans []cue.Span) (*pcmCueLease, error) {
	return buildPCMCUEViewWithAcquirer(ctx, sources, spans, acquireSharedPCMDecoder)
}
func (v *pcmCueLease) Close() {
	v.releaseOnce.Do(func() {
		for i := len(v.drops) - 1; i >= 0; i-- {
			v.drops[i]()
		}
	})
}

func pcmCueFormat(v VersionDetail) (wave.Format, int64, error) {
	_, _, _, samples, _, ok := v.audioFacts()
	if !ok || samples == 0 || samples > uint64(1<<63-1) || v.Audio == nil {
		return wave.Format{}, 0, ErrReleaseConflict
	}
	switch v.Format {
	case "wav":
		if v.Audio.WAV == nil {
			return wave.Format{}, 0, ErrReleaseConflict
		}
		return v.Audio.WAV.Format, int64(samples), nil
	case "ape":
		if v.Audio.APE == nil {
			return wave.Format{}, 0, ErrReleaseConflict
		}
		f := v.Audio.APE
		return wave.Format{Rate: f.Rate, Channels: f.Channels, Bits: f.Bits, ValidBits: f.Bits}, int64(samples), nil
	default:
		return wave.Format{}, 0, ErrVirtualLayout
	}
}

// 依据实际物理区间；声明 PREGAP/POSTGAP 没有原件采样，保留在审核证据，
// 不凭声明合成一段不存在的 PCM。跨 FILE 不进行重采样/自动声道扩展。
func buildPCMCUEViewWithOpener(ctx context.Context, sources []pcmCueSource, spans []cue.Span, open pcmCueOpener) (*pcmCueLease, error) {
	return buildPCMCUEViewWithAcquirer(ctx, sources, spans, func(ctx context.Context, obs *verifiedObservation) (*ape.Decoder, func(), error) {
		return acquirePrivatePCMDecoder(ctx, obs.file, open)
	})
}

type pcmCueAcquirer func(context.Context, *verifiedObservation) (*ape.Decoder, func(), error)

func buildPCMCUEViewWithAcquirer(ctx context.Context, sources []pcmCueSource, spans []cue.Span, acquire pcmCueAcquirer) (result *pcmCueLease, err error) {
	if len(sources) == 0 || len(spans) == 0 || len(spans) > 200 {
		return nil, ErrVirtualLayout
	}
	lease := &pcmCueLease{decoders: map[int]*ape.Decoder{}}
	defer func() {
		if result == nil {
			lease.Close()
		}
	}()
	var format wave.Format
	var segments []wave.Segment
	for _, span := range spans {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if span.Start < 0 || span.End <= span.Start {
			return nil, ErrVirtualLayout
		}
		if span.Source == -1 {
			if span.Start != 0 {
				return nil, ErrVirtualLayout
			}
			continue
		}
		if span.Source < 0 || span.Source >= len(sources) {
			return nil, ErrVirtualLayout
		}
		src := sources[span.Source]
		obs := src.observation
		if obs == nil || src.detail.Size != obs.source.size || !virtualObservationStable(obs) {
			return nil, ErrReleaseConflict
		}
		f, samples, e := pcmCueFormat(src.detail)
		if e != nil || span.End > samples {
			return nil, ErrVirtualLayout
		}
		if len(segments) == 0 {
			format = f
		} else if format != f {
			return nil, fmt.Errorf("%w：复合 PCM 的有效位深或声道布局不一致", ErrVirtualLayout)
		}
		var segment wave.Segment
		switch src.detail.Format {
		case "wav":
			segment, e = wave.Slice(obs.file, *src.detail.Audio.WAV, span.Start, span.End)
		case "ape":
			d := lease.decoders[span.Source]
			if d == nil {
				var drop func()
				d, drop, e = acquire(ctx, obs)
				if e != nil {
					return nil, e
				}
				lease.drops = append(lease.drops, drop)
				lease.decoders[span.Source] = d
				if d.Format() != *src.detail.Audio.APE {
					return nil, ErrReleaseConflict
				}
			}
			// 复用已验证的按需解码和跨帧读取；最终只映射真实 PCM 数据，不包含中间 WAV 头。
			var slice *ape.Wave
			slice, e = ape.NewWave(d, span.Start, span.End)
			if e == nil {
				segment = wave.Segment{Reader: slice, Offset: 44, Samples: span.End - span.Start}
			}
		}
		if e != nil {
			return nil, e
		}
		segments = append(segments, segment)
	}
	if len(segments) == 0 {
		return nil, ErrVirtualLayout
	}
	lease.View, err = wave.NewView(format, segments)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", ErrVirtualLayout, err)
	}
	for _, src := range sources {
		if src.observation != nil && !virtualObservationStable(src.observation) {
			return nil, ErrReleaseConflict
		}
	}
	return lease, nil
}

// 确认过程使用不依赖缓存的完整物理容器证据；格式识别、源观察及收据摘要
// 各有独立意义。后续正式播放仍由 SDK 校验实际读取的帧。
func pcmCUEContainerDigest(ctx context.Context, obs *verifiedObservation) ([32]byte, error) {
	var result [32]byte
	if obs == nil || !virtualObservationStable(obs) {
		return result, ErrReleaseConflict
	}
	change := frameChangeToken(obs.file)
	h := sha256.New()
	n, err := io.CopyBuffer(h, cancellableReader{ctx, io.NewSectionReader(obs.file, 0, obs.source.size)}, make([]byte, 128<<10))
	if err != nil {
		return result, err
	}
	if n != obs.source.size || !virtualObservationStable(obs) || (change != "" && frameChangeToken(obs.file) != change) {
		return result, ErrReleaseConflict
	}
	obs.contentChange = change
	copy(result[:], h.Sum(nil))
	return result, nil
}
