package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionDetailAndPictureObservation(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	var stream [34]byte
	binary.BigEndian.PutUint64(stream[10:18], uint64(44100)<<44|1<<41|15<<36|44100)
	var picture bytes.Buffer
	put := func(v uint32) { check(t, binary.Write(&picture, binary.BigEndian, v)) }
	put(3)
	put(9)
	picture.WriteString("image/png")
	put(0)
	for _, v := range []uint32{1, 1, 24, 0, 3} {
		put(v)
	}
	picture.Write([]byte{1, 2, 3})
	b := append([]byte("fLaC"), 0, 0, 0, 34)
	b = append(b, stream[:]...)
	n := picture.Len()
	b = append(b, 0x86, byte(n>>16), byte(n>>8), byte(n))
	b = append(b, picture.Bytes()...)
	b = append(b, 0xff, 0xf8, 0)
	path := filepath.Join(root, "track.flac")
	check(t, os.WriteFile(path, b, 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 1 || scan.ParseErrors != 0 {
		t.Fatal(scan, files)
	}
	f := files[0]
	v, err := s.VersionDetail(ctx, f.VersionID)
	check(t, err)
	if v.Metadata == nil || v.Metadata.SampleRate != 44100 || v.Metadata.TotalSamples != 44100 {
		t.Fatal(v)
	}
	p, err := s.Pictures(ctx, f.ID)
	check(t, err)
	if p.VersionID != f.VersionID || len(p.Pictures) != 1 || p.Pictures[0].MIME != "image/png" || p.Pictures[0].DataLength != 3 {
		t.Fatal(p)
	}
	got, err := os.ReadFile(path)
	check(t, err)
	if !bytes.Equal(got, b) {
		t.Fatal("原件被修改")
	}
	check(t, os.Remove(path))
	if _, err = s.Pictures(ctx, f.ID); err == nil {
		t.Fatal("不可见文件仍返回现场图片观察")
	}
	v, err = s.VersionDetail(ctx, f.VersionID)
	check(t, err)
	if v.Metadata == nil || v.Metadata.TotalSamples != 44100 {
		t.Fatal("历史元数据丢失")
	}
}
