package flac

import (
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf8"
)

type Picture struct {
	Type        uint32 `json:"type"`
	MIME        string `json:"mime"`
	Description string `json:"description"`
	Width       uint32 `json:"width"`
	Height      uint32 `json:"height"`
	Depth       uint32 `json:"depth"`
	Colors      uint32 `json:"colors"`
	DataOffset  int64  `json:"data_offset"`
	DataLength  int64  `json:"data_length"`
}

// ParsePicture 仅解析 FLAC PICTURE 描述和数据范围，不复制图片、不解码、不访问外部 URL。
func ParsePicture(src io.ReaderAt, block Block, length int64) (Picture, error) {
	var p Picture
	if block.Kind != 6 || block.Offset < 4 || block.Length < 32 || block.Offset > length || block.Length > length-block.Offset || block.Offset > MetadataLimit || block.Length > MetadataLimit-block.Offset {
		return p, errors.New("无效图片块范围")
	}
	r := io.NewSectionReader(src, block.Offset, block.Length)
	read := func() (uint32, error) {
		var v uint32
		err := binary.Read(r, binary.BigEndian, &v)
		return v, err
	}
	takeText := func() (string, error) {
		n, err := read()
		if err != nil {
			return "", err
		}
		pos, err := r.Seek(0, io.SeekCurrent)
		if err != nil || int64(n) > block.Length-pos {
			return "", errors.New("图片描述截断")
		}
		b := make([]byte, int(n))
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		if !utf8.Valid(b) {
			return "", errors.New("图片描述编码无效")
		}
		return string(b), nil
	}
	var err error
	if p.Type, err = read(); err != nil {
		return p, err
	}
	if p.MIME, err = takeText(); err != nil {
		return p, err
	}
	if p.Description, err = takeText(); err != nil {
		return p, err
	}
	for _, field := range []*uint32{&p.Width, &p.Height, &p.Depth, &p.Colors} {
		if *field, err = read(); err != nil {
			return p, err
		}
	}
	n, err := read()
	if err != nil {
		return p, err
	}
	pos, err := r.Seek(0, io.SeekCurrent)
	if err != nil || int64(n) != block.Length-pos {
		return p, errors.New("图片数据长度不一致")
	}
	p.DataOffset = block.Offset + pos
	p.DataLength = int64(n)
	return p, nil
}
