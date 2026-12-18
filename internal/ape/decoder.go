package ape

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const (
	opSourceRead byte = 1
	opFormat     byte = 2
	opFrame      byte = 3
	opFailure    byte = 4
)

// Decoder 不拥有 source；调用方必须在已授权的固定只读文件句柄有效期间使用。
// 单组件只读取一个源，串行处理采样帧，失败后不再复用其结果或进程。
type Decoder struct {
	mu         sync.Mutex
	source     *os.File
	observed   os.FileInfo
	command    *exec.Cmd
	input      io.WriteCloser
	output     io.ReadCloser
	format     Format
	closed     bool
	readBytes  uint64
	cache      []cachedPCM
	cacheBytes int64
}

// Open 启动指定的可信组件。组件位置必须由程序安装目录决定，不能由请求或音源指定。
// 当前参数供内部装配和实际组件测试，正式交付调用方还须校验组件身份。
func Open(ctx context.Context, helper string, source *os.File) (*Decoder, error) {
	if source == nil || !filepath.IsAbs(helper) {
		return nil, ErrInvalid
	}
	obs, err := source.Stat()
	if err != nil || !obs.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	format, err := Inspect(source, obs.Size())
	if err != nil {
		return nil, err
	}
	exe, err := os.Lstat(helper)
	if err != nil || !exe.Mode().IsRegular() {
		return nil, fmt.Errorf("%w：组件缺失或不是普通文件", ErrDecoder)
	}
	// 不继承可注入动态库的环境变量、用户 PATH 或凭据，也不向子进程传递音源路径。
	cmd := exec.Command(helper)
	cmd.Dir = filepath.Dir(helper)
	cmd.Env = []string{}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, fmt.Errorf("%w：%v", ErrDecoder, err)
	}
	d := &Decoder{source: source, observed: obs, command: cmd, input: in, output: out, format: format}
	if err := d.exchange(ctx, 10*time.Second, func() error {
		if err := d.send(uint64(obs.Size()), 8); err != nil {
			return err
		}
		if err := d.message(opFormat); err != nil {
			return err
		}
		var result [40]byte
		if _, err := io.ReadFull(d.output, result[:]); err != nil {
			return err
		}
		le := binary.LittleEndian
		fromSDK := Format{int64(le.Uint64(result[0:])), int64(le.Uint64(result[8:])), int64(le.Uint64(result[16:])), int64(le.Uint64(result[24:])), int64(le.Uint64(result[32:]))}
		if fromSDK != format {
			return ErrInvalid
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Decoder) Format() Format    { return d.format }
func (d *Decoder) ReadBytes() uint64 { d.mu.Lock(); defer d.mu.Unlock(); return d.readBytes }

// ReadFrame 返回完整且通过 SDK CRC 校验的单帧 PCM。任一失败不返回部分 PCM。
func (d *Decoder) ReadFrame(ctx context.Context, index int64) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.readFrameLocked(ctx, index)
}

func (d *Decoder) readFrameLocked(ctx context.Context, index int64) ([]byte, error) {
	f := d.format
	if index < 0 || index > (f.Samples-1)/f.FrameSamples {
		return nil, ErrInvalid
	}
	count := min(f.FrameSamples, f.Samples-index*f.FrameSamples) * f.align()
	var pcm []byte
	err := d.exchange(ctx, 10*time.Second, func() error {
		if err := d.send(uint64(index), 8); err != nil {
			return err
		}
		if err := d.message(opFrame); err != nil {
			return err
		}
		n, err := d.receive(4)
		if err != nil {
			return err
		}
		if n != uint64(count) {
			return ErrInvalid
		}
		pcm = make([]byte, count)
		_, err = io.ReadFull(d.output, pcm)
		return err
	})
	if err != nil {
		return nil, err
	}
	return pcm, nil
}

func (d *Decoder) exchange(parent context.Context, budget time.Duration, op func() error) error {
	if d.closed {
		return ErrDecoder
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	if err := ctx.Err(); err != nil {
		d.close()
		return err
	}
	// 取消及超时终止组件，避免迟到的响应被解释为下一条命令。
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = d.command.Process.Kill(); close(done) })
	err := d.checkSource()
	if err == nil {
		err = op()
	}
	if err == nil {
		err = d.checkSource()
	}
	if !stop() {
		<-done
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		d.close()
		return fmt.Errorf("%w：%w", ErrDecoder, err)
	}
	return nil
}
func (d *Decoder) checkSource() error {
	now, err := d.source.Stat()
	if err != nil || !os.SameFile(d.observed, now) || now.Size() != d.observed.Size() || !now.ModTime().Equal(d.observed.ModTime()) {
		return ErrInvalid
	}
	return nil
}
func (d *Decoder) send(v uint64, n int) error {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	_, err := d.input.Write(b[:n])
	return err
}
func (d *Decoder) receive(n int) (uint64, error) {
	var b [8]byte
	_, err := io.ReadFull(d.output, b[:n])
	return binary.LittleEndian.Uint64(b[:]), err
}
func (d *Decoder) message(expected byte) error {
	// 只有经过范围验证的物理读取请求才可访问已经打开的音源。
	// 总预算另由生命周期层限制；单个消息始终有固定上界。
	buf := make([]byte, maxSourceRead)
	for {
		op, err := d.receive(1)
		if err != nil {
			return err
		}
		switch byte(op) {
		case expected:
			return nil
		case opFailure:
			code, e := d.receive(4)
			if e != nil {
				return e
			}
			return fmt.Errorf("SDK 错误码 %d", code)
		case opSourceRead:
			offset, e := d.receive(8)
			if e != nil {
				return e
			}
			n, e := d.receive(4)
			if e != nil {
				return e
			}
			if n == 0 || n > maxSourceRead || offset > uint64(d.observed.Size()) || n > uint64(d.observed.Size())-offset {
				return ErrInvalid
			}
			actual, e := d.source.ReadAt(buf[:n], int64(offset))
			if e != nil || uint64(actual) != n {
				return ErrInvalid
			}
			d.readBytes += uint64(actual)
			if e = d.send(n, 4); e != nil {
				return e
			}
			if _, e = d.input.Write(buf[:n]); e != nil {
				return e
			}
		default:
			return ErrInvalid
		}
	}
}
func (d *Decoder) close() {
	if d.closed {
		return
	}
	d.closed = true
	d.cache = nil
	d.cacheBytes = 0
	_ = d.input.Close()
	_ = d.output.Close()
	_ = d.command.Process.Kill()
	_ = d.command.Wait()
}
func (d *Decoder) Close() error { d.mu.Lock(); defer d.mu.Unlock(); d.close(); return nil }

// checkUsable 让缓存命中同样遵守源观察、取消与组件失败保护。
func (d *Decoder) checkUsable(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrDecoder
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.checkSource(); err != nil {
		d.close()
		return err
	}
	return nil
}

// cachedFrame 只在内部使用，返回只读切片；所有 Wave 共享一个源的预算。
func (d *Decoder) cachedFrame(ctx context.Context, index int64) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrDecoder
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := d.checkSource(); err != nil {
		d.close()
		return nil, err
	}
	for i, c := range d.cache {
		if c.index == index {
			copy(d.cache[i:], d.cache[i+1:])
			d.cache[len(d.cache)-1] = c
			return c.data, nil
		}
	}
	data, err := d.readFrameLocked(ctx, index)
	if err != nil {
		return nil, err
	}
	// 仅有限完整帧进入缓存。逐出最久未使用项，不引用任何失败帧。
	const budget = 16 << 20
	if len(data) <= budget {
		for d.cacheBytes+int64(len(data)) > budget || len(d.cache) >= 64 {
			d.cacheBytes -= int64(len(d.cache[0].data))
			d.cache[0] = cachedPCM{}
			d.cache = d.cache[1:]
		}
		d.cache = append(d.cache, cachedPCM{index, data})
		d.cacheBytes += int64(len(data))
	}
	return data, nil
}

type cachedPCM struct {
	index int64
	data  []byte
}
