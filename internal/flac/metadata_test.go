package flac

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func fixture() []byte {
	var s [34]byte
	binary.BigEndian.PutUint64(s[10:18], uint64(44100)<<44|1<<41|15<<36|44100)
	b := append([]byte("fLaC"), 0, 0, 0, 34)
	b = append(b, s[:]...)
	var c bytes.Buffer
	put := func(v uint32) { binary.Write(&c, binary.LittleEndian, v) }
	put(1)
	c.WriteString("v")
	put(2)
	for _, tag := range []string{"TITLE=测试", "UNKNOWN=preserved"} {
		put(uint32(len(tag)))
		c.WriteString(tag)
	}
	n := c.Len()
	b = append(b, 0x84, byte(n>>16), byte(n>>8), byte(n))
	b = append(b, c.Bytes()...)
	return append(b, 0xff, 0xf8, 0)
}
func TestMetadata(t *testing.T) {
	b := fixture()
	m, e := Parse(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	if m.SampleRate != 44100 || m.Channels != 2 || m.BitsPerSample != 16 || m.TotalSamples != 44100 || m.FrameBytes != 3 || len(m.Comments) != 2 || m.Comments[1] != "UNKNOWN=preserved" {
		t.Fatalf("属性不符: %+v", m)
	}
	for i := 0; i < len(b)-3; i++ {
		if _, e := Parse(bytes.NewReader(b[:i]), int64(i)); e == nil {
			t.Fatalf("接受截断头部 %d", i)
		}
	}
}
