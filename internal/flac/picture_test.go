package flac

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestPictureDescriptor(t *testing.T) {
	var body bytes.Buffer
	put := func(v uint32) {
		if err := binary.Write(&body, binary.BigEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	put(3)
	put(9)
	body.WriteString("image/png")
	put(5)
	body.WriteString("cover")
	for _, v := range []uint32{300, 400, 24, 0, 3} {
		put(v)
	}
	body.Write([]byte{1, 2, 3})
	raw := append([]byte("fLaC"), body.Bytes()...)
	b := Block{Kind: 6, Offset: 4, Length: int64(body.Len())}
	p, err := ParsePicture(bytes.NewReader(raw), b, int64(len(raw)))
	if err != nil || p.Type != 3 || p.MIME != "image/png" || p.Description != "cover" || p.Width != 300 || p.Height != 400 || p.Depth != 24 || p.DataLength != 3 || p.DataOffset != int64(len(raw)-3) {
		t.Fatal(p, err)
	}
	b.Length--
	if _, err = ParsePicture(bytes.NewReader(raw), b, int64(len(raw))); err == nil {
		t.Fatal("接受截断图片")
	}
}
