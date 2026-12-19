package archive

import (
	"context"
	"os"
	"sync"

	"github.com/sunxu/discavium/internal/ape"
)

// 两个工作器是进程级物理源预算，而不是逻辑文件句柄预算。
// Linux FUSE 的 RELEASE 可迟于 close(2)，同一固定源的同时/过渡句柄共享已验证解码器。
// 每个虚拟句柄仍独立验证自己的观察、冻结依赖及全部实际源，不能共享授权。
type pcmDecoderKey struct {
	source verifySource
	change string
}
type pcmSharedDecoder struct {
	decoder *ape.Decoder
	file    *os.File
	refs    int
}

var pcmSharedDecoders = struct {
	sync.Mutex
	values map[pcmDecoderKey]*pcmSharedDecoder
}{values: map[pcmDecoderKey]*pcmSharedDecoder{}}

func acquirePrivatePCMDecoder(ctx context.Context, f *os.File, open pcmCueOpener) (*ape.Decoder, func(), error) {
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case pcmAPEWorkers <- struct{}{}:
	default:
		return nil, nil, ErrVirtualResourceLimit
	}
	d, err := open(ctx, f)
	if err != nil {
		<-pcmAPEWorkers
		return nil, nil, err
	}
	return d, func() { d.Close(); <-pcmAPEWorkers }, nil
}
func acquireSharedPCMDecoder(ctx context.Context, obs *verifiedObservation) (*ape.Decoder, func(), error) {
	// 仅可靠变化观察与原始容器证据一致时复用同一解码工作器。
	if obs.contentChange == "" {
		return acquirePrivatePCMDecoder(ctx, obs.file, ape.OpenInstalled)
	}
	if !virtualObservationStable(obs) {
		return nil, nil, pcmOpenStage("decoder_source_stability", ErrReleaseConflict)
	}
	key := pcmDecoderKey{obs.source, obs.contentChange}
	pcmSharedDecoders.Lock()
	defer pcmSharedDecoders.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	drop := func() {
		pcmSharedDecoders.Lock()
		defer pcmSharedDecoders.Unlock()
		entry := pcmSharedDecoders.values[key]
		entry.refs--
		if entry.refs == 0 {
			delete(pcmSharedDecoders.values, key)
			entry.decoder.Close()
			entry.file.Close()
			<-pcmAPEWorkers
		}
	}
	if entry := pcmSharedDecoders.values[key]; entry != nil {
		if !virtualObservationStable(obs) || frameChangeToken(entry.file) != key.change {
			return nil, nil, pcmOpenStage("decoder_shared_identity", ErrReleaseConflict)
		}
		entry.refs++
		return entry.decoder, drop, nil
	}
	// 共享工作器持有独立只读文件句柄；第一位读取者关闭不影响其他正在播放的视图。
	// 在原授权根内重新打开，并要求与被验证的原只读句柄相同物理身份及变化值。
	f, err := obs.root.Open(obs.source.path)
	if err != nil {
		return nil, nil, pcmOpenStage("decoder_source_reopen", ErrReleaseConflict)
	}
	keep := false
	defer func() {
		if !keep {
			f.Close()
		}
	}()
	current, err := f.Stat()
	if err != nil {
		return nil, nil, ErrReleaseConflict
	}
	verified, err := obs.file.Stat()
	if err != nil || !os.SameFile(current, verified) || frameChangeToken(f) != key.change || !virtualObservationStable(obs) {
		return nil, nil, pcmOpenStage("decoder_reopen_identity", ErrReleaseConflict)
	}
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case pcmAPEWorkers <- struct{}{}:
	default:
		return nil, nil, ErrVirtualResourceLimit
	}
	d, err := ape.OpenInstalled(ctx, f)
	if err != nil {
		<-pcmAPEWorkers
		return nil, nil, pcmOpenStage("decoder_start", err)
	}
	if !virtualObservationStable(obs) || frameChangeToken(f) != key.change {
		d.Close()
		<-pcmAPEWorkers
		return nil, nil, pcmOpenStage("decoder_final_identity", ErrReleaseConflict)
	}
	pcmSharedDecoders.values[key] = &pcmSharedDecoder{d, f, 1}
	keep = true
	return d, drop, nil
}
