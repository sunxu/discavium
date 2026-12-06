package flac

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"sort"
	"unsafe"

	"github.com/sunxu/discavium/internal/cue"
)

const (
	maxSampleViewRuns    = 4096
	maxSampleViewSpans   = 200
	maxSampleViewSources = 100
)

var ErrSampleViewBudget = errors.New("虚拟分轨布局超出资源预算")

// IndexedSource 由调用方绑定已授权固定版本。索引可共享，Reader 仍归调用方所有。
type IndexedSource struct {
	Index  *FrameIndex
	Reader io.ReaderAt
}

type sampleBoundaryRef struct {
	source, frame int
}

type sampleRun struct {
	at, length, sample int64
	source             int
	frames             compactFrames
	data               []byte
	refs               []sampleBoundaryRef
}

// SampleView 是冻结分轨布局。只保留连续复用 run、必要边界及元数据。
// 源观察保护、活跃引用、读取并发及关闭由调用方既有资源机制管理。
// 不启用跨请求 payload 热缓存；访问到的完整源帧均重新验证。
type SampleView struct {
	sources               []IndexedSource
	runs                  []sampleRun
	header                []byte
	cover                 *PreparedCover
	size, retained, total int64
	reused                int64
}

func (v *SampleView) Size() int64          { return v.size }
func (v *SampleView) TotalSamples() int64  { return v.total }
func (v *SampleView) ReusedSamples() int64 { return v.reused }

// RetainedBytes 不包含共享索引和共享图片；调用方对共享对象单独记账。
func (v *SampleView) RetainedBytes() int64 { return v.retained }

func (v *SampleView) HeaderSize() int64 {
	n := int64(len(v.header))
	if v.cover != nil {
		n += int64(len(v.cover.body))
	}
	return n
}

func (v *SampleView) addRun(r sampleRun, budget int64) error {
	if len(v.runs) >= maxSampleViewRuns {
		return ErrSampleViewBudget
	}
	unit := int64(unsafe.Sizeof(sampleRun{}))
	extra := int64(cap(r.data)) + int64(cap(r.refs))*int64(unsafe.Sizeof(sampleBoundaryRef{}))
	if extra > budget-v.retained {
		return ErrSampleViewBudget
	}
	if len(v.runs) == cap(v.runs) {
		available := (budget - v.retained - extra) / unit
		next := min(maxSampleViewRuns, max(4, cap(v.runs)*2), cap(v.runs)+int(available))
		if next <= len(v.runs) {
			return ErrSampleViewBudget
		}
		grown := make([]sampleRun, len(v.runs), next)
		copy(grown, v.runs)
		v.retained += int64(next-cap(v.runs)) * unit
		v.runs = grown
	}
	r.at = v.size
	v.runs = append(v.runs, r)
	v.retained += extra
	v.size += r.length
	return nil
}

type sampleSegment struct {
	source, frame int
	lo, hi        int64
}

// 游标只保存当前输入区间和帧编号，不构造逐帧中间数组。
type sampleCursor struct {
	sources []IndexedSource
	spans   []cue.Span
	i, k    int
	a       int64
	init    bool
}

func (c *sampleCursor) next() (sampleSegment, bool) {
	for c.i < len(c.spans) {
		sp := c.spans[c.i]
		if !c.init {
			c.a, c.init = sp.Start, true
			if sp.Source >= 0 {
				idx := c.sources[sp.Source].Index
				c.k = sort.Search(len(idx.frames), func(k int) bool { f := idx.frames[k]; return f.sample+int64(f.count) > sp.Start })
			}
		}
		if c.a >= sp.End {
			c.i++
			c.init = false
			continue
		}
		if sp.Source < 0 {
			b := min(sp.End, c.a+4096)
			s := sampleSegment{source: -1, lo: c.a, hi: b}
			c.a = b
			return s, true
		}
		idx := c.sources[sp.Source].Index
		f := idx.frames[c.k]
		b := min(sp.End, f.sample+int64(f.count))
		s := sampleSegment{source: sp.Source, frame: c.k, lo: c.a, hi: b}
		c.a = b
		c.k++
		return s, true
	}
	return sampleSegment{}, false
}

// SingleSpanViewBudgetHint 给现有单物理源调用方提供有限布局预留。
// 一个连续区间至多两端重编码（短首块可并入下一帧）；中间完整帧合并为 run。
// 预留包含 Go 切片/Buffer 扩容余量，不含共享索引、图片及独立构建槽控制的临时 PCM。
// 这不是 RSS 上限；NewSampleView 仍严格核查实际保留容量。
func SingleSpanViewBudgetHint(idx *FrameIndex, span cue.Span, comments []string, cover *PreparedCover) (int64, error) {
	if idx == nil || span.Source != 0 || span.Start < 0 || span.End <= span.Start || span.End > idx.total || !supportedFrameFormat(idx.format) || len(comments) > 65536 {
		return 0, ErrSampleViewBudget
	}
	var metadata int64 = 8 + int64(len("Discavium"))
	for _, tag := range comments {
		metadata += 4 + int64(len(tag))
		if metadata > 0xffffff {
			return 0, ErrSampleViewBudget
		}
	}
	total := span.End - span.Start
	boundary := min(total, 2*int64(maxFrameSamples+15))
	points := min(int64(4096), (total-1)/int64(idx.format.rate)+1)
	descriptor := int64(0)
	if cover != nil {
		descriptor = int64(len(cover.descriptor))
	}
	// 边界 VERBATIM 最多每采样6字节；四倍为保守扩容余量。
	// 固定余量覆盖帧头、run/引用切片、对象及小块对齐。
	return (64 << 10) + 4*(boundary*6+metadata+18*points+descriptor), nil
}

// SinglePhysicalSilenceSupported 以现有布局 run 上限限制声明静音，
// 不额外提高资源上限。保留物理边界及连续复用 run 的空间。
func SinglePhysicalSilenceSupported(spans []cue.Span) bool {
	if len(spans) == 0 || len(spans) > maxSampleViewSpans {
		return false
	}
	var physical int
	var runs int64
	for _, span := range spans {
		if span.Start < 0 || span.End <= span.Start || span.End >= 1<<36 {
			return false
		}
		if span.Source >= 0 {
			physical++
		} else if span.Source == -1 && span.Start == 0 {
			runs += (span.End + 4095) / 4096
		} else {
			return false
		}
	}
	return physical == 1 && runs <= maxSampleViewRuns-8
}

// SingleSourceViewBudgetHint 沿用原单物理上界；声明静音使用常量帧，
// 只增加每段的 run/帧及扩容和 seek 余量，不按静音 PCM 大小预留。
func SingleSourceViewBudgetHint(idx *FrameIndex, spans []cue.Span, comments []string, cover *PreparedCover) (int64, error) {
	if !SinglePhysicalSilenceSupported(spans) {
		return 0, ErrSampleViewBudget
	}
	var physical cue.Span
	var silenceRuns int64
	for _, span := range spans {
		if span.Source >= 0 {
			physical = span
		} else {
			silenceRuns += (span.End + 4095) / 4096
		}
	}
	base, err := SingleSpanViewBudgetHint(idx, physical, comments, cover)
	if err != nil || silenceRuns == 0 {
		return base, err
	}
	// 最多4096条 seek 记录；512字节/run覆盖常量帧及描述符扩容。
	return base + silenceRuns*512 + 4*18*4096, nil
}

// CompositeSpansSupported 在不打开来源时检查复合布局的有限结构上限。
func CompositeSpansSupported(spans []cue.Span, sourceCount int) bool {
	if sourceCount <= 0 || sourceCount > maxSampleViewSources || len(spans) == 0 || len(spans) > maxSampleViewSpans {
		return false
	}
	var total, physical, silenceRuns int64
	for _, sp := range spans {
		if sp.Start < 0 || sp.End <= sp.Start || sp.End-sp.Start >= 1<<36-total || sp.Source < -1 || sp.Source >= sourceCount {
			return false
		}
		n := sp.End - sp.Start
		total += n
		if sp.Source == -1 {
			if sp.Start != 0 {
				return false
			}
			silenceRuns += (n + 4095) / 4096
		} else {
			physical++
		}
	}
	return physical >= 2 && physical <= maxSampleViewSources && silenceRuns+8*physical <= maxSampleViewRuns
}

// CompositeViewBudgetHint 为多物理区间提供有限逻辑布局预留。
// 共享索引及封面正文由调用方单独记账；不包含临时解码 PCM 或 RSS。
// 保留原单源预算路径，复合区间按各边界、静音 run 和一次元数据/seek 计算。
func CompositeViewBudgetHint(sources []IndexedSource, spans []cue.Span, comments []string, cover *PreparedCover) (int64, error) {
	if !CompositeSpansSupported(spans, len(sources)) || sources[0].Index == nil || len(comments) > 65536 {
		return 0, ErrSampleViewBudget
	}
	format := sources[0].Index.format
	if !supportedFrameFormat(format) {
		return 0, ErrSampleViewBudget
	}
	for _, src := range sources {
		if src.Index == nil || src.Reader == nil || src.Index.format != format || src.Index.total <= 0 || len(src.Index.frames) == 0 || len(src.Index.prefix) != len(src.Index.frames)+1 {
			return 0, ErrSampleViewBudget
		}
	}
	var total, boundary, silenceRuns, physical int64
	for _, sp := range spans {
		if sp.Start < 0 || sp.End <= sp.Start || sp.End-sp.Start >= 1<<36-total || sp.Source < -1 || sp.Source >= len(sources) {
			return 0, ErrSampleViewBudget
		}
		n := sp.End - sp.Start
		total += n
		if sp.Source == -1 {
			if sp.Start != 0 {
				return 0, ErrSampleViewBudget
			}
			silenceRuns += (n + 4095) / 4096
		} else {
			if sp.End > sources[sp.Source].Index.total {
				return 0, ErrSampleViewBudget
			}
			physical++
			boundary += min(n, 2*int64(maxFrameSamples+15))
		}
	}
	// 预留物理边界、复用 run、短块合并和静音常量帧的空间。
	// 保守拒绝明显超出既有 run 上限的复合输入，不提高上限。
	if physical < 2 || silenceRuns+8*physical > maxSampleViewRuns {
		return 0, ErrSampleViewBudget
	}
	metadata := int64(8 + len("Discavium"))
	for _, tag := range comments {
		metadata += 4 + int64(len(tag))
		if metadata > 0xffffff {
			return 0, ErrSampleViewBudget
		}
	}
	descriptor := int64(0)
	if cover != nil {
		descriptor = int64(len(cover.descriptor))
	}
	points := min(int64(4096), (total-1)/int64(format.rate)+1)
	return (64 << 10) + 4*(boundary*6+metadata+18*points+descriptor) + 512*(silenceRuns+8*physical), nil
}

// NewSampleView 直接接收已确认的采样区间，不解析文件路径。
// budget 是该布局的保留逻辑字节上限；临时工作区由调用方另行预留。
func NewSampleView(ctx context.Context, sources []IndexedSource, spans []cue.Span, comments []string, cover *PreparedCover, budget int64) (*SampleView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(sources) == 0 || len(sources) > maxSampleViewSources || len(spans) == 0 || len(spans) > maxSampleViewSpans || sources[0].Index == nil {
		return nil, errors.New("无效分轨源或区间")
	}
	format := sources[0].Index.format
	for _, src := range sources {
		if src.Index == nil || src.Reader == nil || src.Index.format != format || src.Index.total <= 0 || len(src.Index.frames) == 0 || len(src.Index.prefix) != len(src.Index.frames)+1 {
			return nil, errors.New("无效共享索引或源规格不一致")
		}
	}
	if !supportedFrameFormat(format) {
		return nil, errors.New("不支持的音频规格")
	}
	var total int64
	for _, sp := range spans {
		if sp.Start < 0 || sp.End <= sp.Start || sp.End-sp.Start >= 1<<36-total || sp.Source < -1 || sp.Source >= len(sources) {
			return nil, errors.New("采样区间越界")
		}
		if sp.Source == -1 && sp.Start != 0 || sp.Source >= 0 && sp.End > sources[sp.Source].Index.total {
			return nil, errors.New("采样区间与绑定源不符")
		}
		total += sp.End - sp.Start
	}
	if cover != nil && (!validOutputCover(cover.mime, int64(len(cover.body))) || len(cover.body) == 0 || len(cover.descriptor) == 0) {
		return nil, errors.New("无效共享封面")
	}
	v := &SampleView{total: total, cover: cover}
	v.retained = int64(unsafe.Sizeof(*v)) + int64(len(sources))*int64(unsafe.Sizeof(IndexedSource{}))
	if v.retained > budget {
		return nil, ErrSampleViewBudget
	}
	v.sources = make([]IndexedSource, len(sources))
	copy(v.sources, sources)
	cursor := sampleCursor{sources: v.sources, spans: spans}
	minB, maxB, minF, maxF := maxFrameSamples, 0, maxFrameBytes, 0
	var at, nextSeek int64
	var seek []byte
	frames := 0
	interval := max(int64(format.rate), (total+4095)/4096)
	track := func(n, l int) error {
		frames++
		if frames > maxIndexFrames {
			return ErrSampleViewBudget
		}
		if at >= nextSeek {
			if int64(len(seek)+18) > budget-v.retained {
				return ErrSampleViewBudget
			}
			seek = binary.BigEndian.AppendUint64(seek, uint64(at))
			seek = binary.BigEndian.AppendUint64(seek, uint64(v.size-int64(l)))
			seek = binary.BigEndian.AppendUint16(seek, uint16(n))
			nextSeek = at + interval
		}
		if at+int64(n) < total {
			minB = min(minB, n)
		}
		maxB = max(maxB, n)
		minF = min(minF, l)
		maxF = max(maxF, l)
		at += int64(n)
		return nil
	}
	for s, ok := cursor.next(); ok; s, ok = cursor.next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := int(s.hi - s.lo)
		last := at+int64(n) == total
		if s.source >= 0 {
			idx := sources[s.source].Index
			f := idx.frames[s.frame]
			if s.lo == f.sample && n == f.count && (n >= 16 || last) {
				l := 9 + sampleNumberLength(at) + f.length - f.header - 2
				if len(v.runs) > 0 && v.runs[len(v.runs)-1].data == nil && v.runs[len(v.runs)-1].source == s.source && v.runs[len(v.runs)-1].frames.end == s.frame {
					r := &v.runs[len(v.runs)-1]
					r.frames.end++
					r.length += int64(l)
					v.size += int64(l)
				} else if err := v.addRun(sampleRun{source: s.source, sample: at, length: int64(l), frames: compactFrames{first: s.frame, end: s.frame + 1}}, budget); err != nil {
					return nil, err
				}
				v.reused += int64(n)
				if err := track(n, l); err != nil {
					return nil, err
				}
				continue
			}
		}
		if s.source < 0 && (n >= 16 || last) {
			b := encodeSilence(at, n, format)
			if err := v.addRun(sampleRun{source: -1, data: b, length: int64(len(b))}, budget); err != nil {
				return nil, err
			}
			if err := track(n, len(b)); err != nil {
				return nil, err
			}
			continue
		}
		// 只解码边界；合并不足16的非末块，最多一个正常块加15个采样。
		var pcm [2][]int64
		var refs []sampleBoundaryRef
		count := 0
		for {
			nn := int(s.hi - s.lo)
			if s.source < 0 {
				for j := range pcm {
					pcm[j] = append(pcm[j], make([]int64, nn)...)
				}
			} else {
				src := sources[s.source]
				f := src.Index.frames[s.frame]
				p, err := src.Index.decodeFrame(src.Reader, s.frame)
				if err != nil {
					return nil, err
				}
				refs = append(refs, sampleBoundaryRef{s.source, s.frame})
				for j := range pcm {
					pcm[j] = append(pcm[j], p[j][s.lo-f.sample:s.hi-f.sample]...)
				}
			}
			count += nn
			if count >= 16 || at+int64(count) == total {
				break
			}
			var more bool
			s, more = cursor.next()
			if !more {
				return nil, errors.New("区间游标提前结束")
			}
		}
		for len(pcm[0]) > 0 {
			count = len(pcm[0])
			if count > maxFrameSamples {
				count = 16
			}
			b := encodeBoundary(at, [2][]int64{pcm[0][:count], pcm[1][:count]}, format)
			r := sampleRun{source: -1, data: b, length: int64(len(b)), refs: append([]sampleBoundaryRef(nil), refs...)}
			if err := v.addRun(r, budget); err != nil {
				return nil, err
			}
			if err := track(count, len(b)); err != nil {
				return nil, err
			}
			pcm[0], pcm[1] = pcm[0][count:], pcm[1][count:]
		}
	}
	if at != total {
		return nil, errors.New("输出采样数不一致")
	}
	for j := range v.runs {
		r := &v.runs[j]
		if r.data == nil {
			idx := sources[r.source].Index
			c := r.frames
			r.frames = compactFrameRange(idx.frames, c.first, c.end, idx.frames[c.first].sample-r.sample)
			if r.frames.bytesBefore(idx.prefix, c.end) != r.length {
				return nil, errors.New("共享布局长度不一致")
			}
		}
	}
	if minB == maxFrameSamples && maxB < maxFrameSamples {
		minB = maxB
	}
	minB = max(16, minB)
	maxB = max(minB, maxB)
	var stream [34]byte
	binary.BigEndian.PutUint16(stream[:], uint16(minB))
	binary.BigEndian.PutUint16(stream[2:], uint16(maxB))
	for i, x := range []int{minF, maxF} {
		stream[4+i*3], stream[5+i*3], stream[6+i*3] = byte(x>>16), byte(x>>8), byte(x)
	}
	binary.BigEndian.PutUint64(stream[10:], uint64(format.rate)<<44|1<<41|uint64(format.bps-1)<<36|uint64(total))
	// MD5 未知时保持全零，不沿用整轨摘要。标签、封面使用既有 helper。
	commentSize := int64(8 + len("Discavium"))
	if len(comments) > 65536 {
		return nil, ErrSampleViewBudget
	}
	for _, tag := range comments {
		commentSize += 4 + int64(len(tag))
		if commentSize > budget-v.retained {
			return nil, ErrSampleViewBudget
		}
	}
	if commentSize+int64(len(seek))+50 > budget-v.retained {
		return nil, ErrSampleViewBudget
	}
	commentBody, err := outputComments(comments)
	if err != nil {
		return nil, err
	}
	var header bytes.Buffer
	header.WriteString("fLaC")
	for _, block := range []outputBlock{{0, stream[:]}, {4, commentBody}, {3, seek}} {
		if err := appendOutputBlock(&header, block, block.kind == 3 && cover == nil); err != nil {
			return nil, err
		}
	}
	if cover != nil {
		if err := appendBlockHeader(&header, 6, int64(len(cover.descriptor)+len(cover.body)), true); err != nil {
			return nil, err
		}
		header.Write(cover.descriptor)
	}
	if int64(header.Cap()) > budget-v.retained {
		return nil, ErrSampleViewBudget
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	v.header = header.Bytes()
	v.retained += int64(cap(v.header))
	v.size += v.HeaderSize()
	return v, nil
}

// ReadAt 在冲突时整次失败；正常 EOF 保持 ReaderAt 的短读约定。
func (v *SampleView) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("负读取偏移")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= v.size {
		return 0, io.EOF
	}
	want := int(min(int64(len(p)), v.size-off))
	done := 0
	fail := func(err error) (int, error) { clear(p[:done]); return 0, err }
	prefix := int64(len(v.header))
	if off < prefix {
		n := copy(p[:want], v.header[off:])
		done += n
		off += int64(n)
	}
	if done < want && off < v.HeaderSize() {
		n := copy(p[done:want], v.cover.body[off-prefix:])
		done += n
		off += int64(n)
	}
	off -= v.HeaderSize()
	for done < want {
		j := sort.Search(len(v.runs), func(j int) bool { return v.runs[j].at+v.runs[j].length > off })
		if j >= len(v.runs) {
			return fail(errors.New("布局偏移无效"))
		}
		r := v.runs[j]
		rel := off - r.at
		var n int
		if r.data != nil {
			for _, ref := range r.refs {
				src := v.sources[ref.source]
				if _, err := src.Index.verifiedFrame(src.Reader, ref.frame); err != nil {
					return fail(err)
				}
			}
			n = copy(p[done:want], r.data[rel:])
		} else {
			src := v.sources[r.source]
			c := r.frames
			k := c.first + sort.Search(c.end-c.first, func(i int) bool { return c.bytesBefore(src.Index.prefix, c.first+i+1) > rel })
			f := src.Index.frames[k]
			raw, err := src.Index.verifiedFrame(src.Reader, k)
			if err != nil {
				return fail(err)
			}
			h := sampleHeader(r.sample+f.sample-src.Index.frames[c.first].sample, f.count, f.channels, src.Index.format)
			payload := raw[f.header : len(raw)-2]
			footer := binary.BigEndian.AppendUint16(nil, combineFrameCRC(frameCRC16(0, h), f.payloadCRC, len(payload)))
			pos := rel - c.bytesBefore(src.Index.prefix, k)
			for _, part := range [][]byte{h, payload, footer} {
				if pos >= int64(len(part)) {
					pos -= int64(len(part))
					continue
				}
				n += copy(p[done+n:want], part[pos:])
				pos = 0
				if done+n == want {
					break
				}
			}
		}
		if n <= 0 {
			return fail(errors.New("布局读取未前进"))
		}
		done += n
		off += int64(n)
	}
	if done < len(p) {
		return done, io.EOF
	}
	return done, nil
}
