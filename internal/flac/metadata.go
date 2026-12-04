// Package flac 读取原生 FLAC 元数据，不解码或修改音频。
package flac

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// 沿用冻结实验的 16 MiB 头部边界和 ReaderAt 块读取规则。
// 超预算不代表文件损坏；登记仍可成功。
const MetadataLimit int64 = 16 << 20

type Block struct {
	Kind   byte  `json:"kind"`
	Offset int64 `json:"offset"`
	Length int64 `json:"length"`
}

type Metadata struct {
	SampleRate    uint32   `json:"sample_rate"`
	Channels      uint8    `json:"channels"`
	BitsPerSample uint8    `json:"bits_per_sample"`
	TotalSamples  uint64   `json:"total_samples"`
	FrameOffset   int64    `json:"frame_offset"`
	FrameBytes    int64    `json:"frame_bytes"`
	Vendor        string   `json:"vendor"`
	Comments      []string `json:"comments"`
	Blocks        []Block  `json:"blocks"` // 包含未知块及原图引用，不复制图片字节。
}

func Parse(src io.ReaderAt, length int64) (Metadata, error) {
	var m Metadata
	var magic [4]byte
	if length < 42 {
		return m, errors.New("FLAC 头部过短")
	}
	if _, err := src.ReadAt(magic[:], 0); err != nil {
		return m, err
	}
	if string(magic[:]) != "fLaC" {
		return m, errors.New("不是原生 FLAC")
	}
	offset := int64(4)
	streamSeen, commentSeen := false, false
	for {
		var h [4]byte
		if offset+4 > length || offset+4 > MetadataLimit {
			return m, errors.New("元数据头截断或超出读取预算")
		}
		if _, err := src.ReadAt(h[:], offset); err != nil {
			return m, err
		}
		kind := h[0] & 0x7f
		size := int64(h[1])<<16 | int64(h[2])<<8 | int64(h[3])
		offset += 4
		if size > length-offset || offset+size > MetadataLimit {
			return m, errors.New("元数据块截断或超出读取预算")
		}
		if !streamSeen && kind != 0 {
			return m, errors.New("首块不是 STREAMINFO")
		}
		if kind == 127 {
			return m, errors.New("无效元数据块类型")
		}
		if len(m.Blocks) >= 65536 {
			return m, errors.New("元数据块数量超出预算")
		}
		m.Blocks = append(m.Blocks, Block{kind, offset, size})
		switch kind {
		case 0:
			if streamSeen || size != 34 {
				return m, errors.New("无效 STREAMINFO")
			}
			var b [34]byte
			if _, err := src.ReadAt(b[:], offset); err != nil {
				return m, err
			}
			v := binary.BigEndian.Uint64(b[10:18])
			m.SampleRate = uint32(v >> 44)
			m.Channels = uint8((v>>41)&7) + 1
			m.BitsPerSample = uint8((v>>36)&31) + 1
			m.TotalSamples = v & 0xfffffffff
			if m.SampleRate == 0 || m.SampleRate > 655350 || m.BitsPerSample < 4 {
				return m, errors.New("无效音频规格")
			}
			streamSeen = true
		case 4:
			if commentSeen {
				return m, errors.New("重复 VORBIS_COMMENT")
			}
			body := make([]byte, int(size))
			if _, err := src.ReadAt(body, offset); err != nil {
				return m, err
			}
			var err error
			m.Vendor, m.Comments, err = parseComments(body)
			if err != nil {
				return m, err
			}
			commentSeen = true
		}
		offset += size
		if h[0]&0x80 != 0 {
			break
		}
	}
	if offset >= length {
		return m, errors.New("缺少音频帧")
	}
	m.FrameOffset, m.FrameBytes = offset, length-offset
	return m, nil
}

func parseComments(b []byte) (string, []string, error) {
	take := func() (string, error) {
		if len(b) < 4 {
			return "", io.ErrUnexpectedEOF
		}
		n := binary.LittleEndian.Uint32(b)
		b = b[4:]
		if uint64(n) > uint64(len(b)) {
			return "", io.ErrUnexpectedEOF
		}
		s := string(b[:int(n)])
		b = b[int(n):]
		if !utf8.ValidString(s) {
			return "", errors.New("标签不是有效 UTF-8")
		}
		return s, nil
	}
	vendor, err := take()
	if err != nil {
		return "", nil, err
	}
	if len(b) < 4 {
		return "", nil, io.ErrUnexpectedEOF
	}
	count := binary.LittleEndian.Uint32(b)
	b = b[4:]
	if count > 65536 || uint64(count)*4 > uint64(len(b)) {
		return "", nil, errors.New("标签数量超出预算或截断")
	}
	out := make([]string, 0, int(count))
	for i := uint32(0); i < count; i++ {
		s, err := take()
		if err != nil {
			return "", nil, fmt.Errorf("标签 %d: %w", i, err)
		}
		out = append(out, s)
	}
	if len(b) != 0 {
		return "", nil, errors.New("标签块尾部存在未解释字节")
	}
	return vendor, out, nil
}
