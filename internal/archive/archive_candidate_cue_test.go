package archive

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestArchiveCandidateCUESummary(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	hashes := map[string][32]byte{}
	write := func(name string, data []byte) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(name))
		check(t, os.MkdirAll(filepath.Dir(full), 0700))
		check(t, os.WriteFile(full, data, 0600))
		hashes[full] = sha256.Sum256(data)
	}
	// 合成八轨 CUE 文本，只验证声明摘要；不代表原始专辑或实际音频采样。
	text := "TITLE \"梵高先生\"\nPERFORMER \"李志\"\nFILE \"A.flac\" WAVE\n"
	for n := 1; n <= 8; n++ {
		text += fmt.Sprintf("TRACK %02d AUDIO\nTITLE \"合成曲目 %02d\"\nINDEX 01 00:%02d:00\n", n, n, n-1)
	}
	gb, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text))
	check(t, err)
	for _, dir := range []string{"utf8", "gb"} {
		write(dir+"/A.flac", tagFixture(t, []string{"TITLE=whole"}))
		data := []byte(text)
		if dir == "gb" {
			data = gb
		}
		write(dir+"/A.cue", data)
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.ArchiveCandidates(ctx, scan.StorageID, ".")
	check(t, err)
	seen := map[string]bool{}
	for _, row := range rows {
		if row.CUE == nil {
			continue
		}
		seen[row.Directory] = true
		if row.Directory == "utf8" {
			if row.Name != "梵高先生" || row.CUE.Title != "梵高先生" || row.CUE.Artist != "李志" || row.CUE.DeclaredTracks == nil || *row.CUE.DeclaredTracks != 8 || row.CUE.State != "parsed" || len(row.CUE.References) != 1 || row.CUE.References[0] != "exact" {
				t.Fatal("UTF-8 CUE 摘要不符", row)
			}
		} else if row.Directory == "gb" {
			p, err := s.InspectUngroupedCUE(ctx, UngroupedCUERequest{CUE: row.CUE.Source, Encoding: cue.EncodingGB18030})
			check(t, err)
			title := uniqueCUEField(p.Document.Fields, "TITLE")
			if title == nil || *title != "梵高先生" || len(p.Document.Tracks) != 8 || p.DecodedEncoding != cue.EncodingGB18030 {
				t.Fatal("明确编码后的 CUE 资料不符", p)
			}
			if row.CUE.State == "parsed" && (row.CUE.Title != "梵高先生" || row.CUE.Artist != "李志" || row.CUE.DeclaredTracks == nil || *row.CUE.DeclaredTracks != 8) {
				t.Fatal("自动解码成功后的摘要不符", row)
			}
			if row.CUE.State != "parsed" && row.CUE.Title != "" {
				t.Fatal("未知编码不应猜测标题", row)
			}
		}
	}
	if !seen["utf8"] || !seen["gb"] {
		t.Fatal("缺少 CUE 候选摘要", rows)
	}
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("摘要不应建立档案", groups)
	}
	for name, want := range hashes {
		got, err := os.ReadFile(name)
		check(t, err)
		if sha256.Sum256(got) != want {
			t.Fatal("原件变化", name)
		}
	}
}
