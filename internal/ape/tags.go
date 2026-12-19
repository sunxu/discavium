package ape

import (
	"encoding/binary"
	"io"
	"strings"
	"unicode/utf8"
)

// Tags 仅提取有明确文本编码的 APEv2 标签；不读取封面二进制，不猜测旧编码。
type Tags struct {
	Comments   []string `json:"comments"`
	Incomplete bool     `json:"incomplete"`
}

// InspectTags 在已通过 Inspect 的现代 APE 上读取有界尾部标签，音频结构可用性
// 与标签可用性分开。损坏/超限/未知标签不伪装为已确认的空标签。
func InspectTags(r io.ReaderAt, size int64) Tags {
	result := Tags{Comments: []string{}}
	if size < 76 {
		return Tags{Comments: []string{}, Incomplete: true}
	}
	le := binary.LittleEndian
	var desc [52]byte
	if _, e := r.ReadAt(desc[:], 0); e != nil {
		return Tags{Comments: []string{}, Incomplete: true}
	}
	// 音频区域在 descriptor + header + seek table + optional WAVE header 之后。
	start := uint64(le.Uint32(desc[8:])) + uint64(le.Uint32(desc[12:])) + uint64(le.Uint32(desc[16:])) + uint64(le.Uint32(desc[20:]))
	compressed := le.Uint64(desc[24:])
	tail := uint64(le.Uint32(desc[32:]))
	if start > uint64(size) || compressed > uint64(size)-start || tail > uint64(size)-start-compressed {
		result.Incomplete = true
		return result
	}
	audioEnd := start + compressed + tail
	if audioEnd > uint64(size) {
		result.Incomplete = true
		return result
	}
	end := size
	if end-int64(audioEnd) >= 128 {
		var id3 [3]byte
		if _, e := r.ReadAt(id3[:], end-128); e == nil && string(id3[:]) == "TAG" {
			end -= 128
			result.Incomplete = true
		}
	}
	if end-int64(audioEnd) < 32 {
		return result
	}
	var footer [32]byte
	if _, e := r.ReadAt(footer[:], end-32); e != nil {
		result.Incomplete = true
		return result
	}
	if string(footer[:8]) != "APETAGEX" {
		return result
	}
	version, n, count, flags := le.Uint32(footer[8:]), int64(le.Uint32(footer[12:])), int64(le.Uint32(footer[16:])), le.Uint32(footer[20:])
	if version != 2000 || n < 32 || n > 2<<20 || n > end-int64(audioEnd) || count < 0 || count > 65536 || flags&(1<<29) != 0 {
		result.Incomplete = true
		return result
	}
	if flags&(1<<31) != 0 {
		if n+32 > end-int64(audioEnd) {
			result.Incomplete = true
			return result
		}
		var header [32]byte
		if _, e := r.ReadAt(header[:], end-n-32); e != nil || string(header[:8]) != "APETAGEX" || le.Uint32(header[20:])&(1<<29) == 0 || le.Uint32(header[8:]) != version || int64(le.Uint32(header[12:])) != n || int64(le.Uint32(header[16:])) != count {
			result.Incomplete = true
			return result
		}
	}
	body := make([]byte, n-32)
	if _, e := r.ReadAt(body, end-n); e != nil {
		result.Incomplete = true
		return result
	}
	for i := int64(0); i < count; i++ {
		if len(body) < 9 {
			result.Incomplete = true
			return result
		}
		length, fieldFlags := int64(le.Uint32(body)), le.Uint32(body[4:])
		body = body[8:]
		keyEnd := -1
		for j := 0; j < min(len(body), 256); j++ {
			if body[j] == 0 {
				keyEnd = j
				break
			}
		}
		if keyEnd < 2 || length > int64(len(body)-keyEnd-1) {
			result.Incomplete = true
			return result
		}
		key := string(body[:keyEnd])
		value := body[keyEnd+1 : int64(keyEnd+1)+length]
		body = body[int64(keyEnd+1)+length:]
		keyValid := true
		for _, c := range key {
			if c < 0x20 || c > 0x7e || c == '=' {
				keyValid = false
			}
		}
		if !keyValid {
			result.Incomplete = true
			continue
		}
		if fieldFlags&6 != 0 {
			continue
		} // binary/external/reserved；不伪造文本。
		if !utf8.Valid(value) {
			result.Incomplete = true
			continue
		}
		for _, v := range strings.Split(string(value), "\x00") {
			if v != "" {
				result.Comments = append(result.Comments, key+"="+v)
			}
		}
	}
	if len(body) != 0 {
		result.Incomplete = true
	}
	return result
}
