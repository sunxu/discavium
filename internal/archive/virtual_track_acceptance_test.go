package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/flac"
)

type sampleVirtualCheck struct {
	tracks            int
	sourceBytes       int64
	virtualBytes      int64
	independentDecode bool
	cold, warm        time.Duration
	originalRead      time.Duration
	virtualRead       time.Duration
}

// 复用已登记、已审核及已恢复的真实目录；在隔离库明确建立新的测试关系。
// 不落盘合成音频；独立工具可用时以管道解码并比较 PCM 摘要，不输出私人内容。
func acceptSampleVirtual(t *testing.T, ctx context.Context, s *Store, root string, receipt TagImportReceipt, meta *sampleMetadataCheck, files []Entry) *sampleVirtualCheck {
	t.Helper()
	decoder, err := exec.LookPath("flac")
	if err != nil {
		if runtime.GOOS == "linux" && os.Getenv("CI") != "" {
			t.Fatal("Linux CI 缺少独立 FLAC 验证工具")
		}
		t.Log("独立解码工具未安装，仅验证原压缩帧及实际输出")
	}
	out := &sampleVirtualCheck{independentDecode: decoder != ""}
	byVersion := make(map[int64]Entry)
	for _, f := range files {
		byVersion[f.VersionID] = f
	}
	ar, err := s.ConfirmArchiveRelease(ctx, receipt.ArchiveID, receipt.ReleaseID, "partial")
	check(t, err)
	links := make(map[int64]int64)
	for _, source := range receipt.Sources {
		link, err := s.ConfirmTrackAsset(ctx, source.TrackID, ar, source.MemberID, source.VersionID)
		check(t, err)
		links[source.TrackID] = link
	}
	start := time.Now()
	cold, err := s.PrepareVirtualSnapshot(ctx, []int64{receipt.ReleaseID})
	check(t, err)
	out.cold = time.Since(start)
	start = time.Now()
	warm, err := s.PrepareVirtualSnapshot(ctx, []int64{receipt.ReleaseID})
	check(t, err)
	out.warm = time.Since(start)
	count := len(receipt.Sources)
	if cold.Stats().Ready != count || cold.Stats().Recomputed != count || warm.Stats().Reused != count || cold.ID() != warm.ID() || len(warm.Issues()) != 0 {
		t.Fatal("真实样本快照索引或属性复用不一致")
	}
	indexed := make(map[int64]VirtualFile)
	for _, file := range warm.Files() {
		indexed[file.TrackID] = file
	}
	original, err := os.OpenRoot(root)
	check(t, err)
	defer original.Close()
	digest := func(r io.Reader, want int64) []byte {
		t.Helper()
		h := sha256.New()
		n, err := io.Copy(h, r)
		check(t, err)
		if n != want {
			t.Fatal("实际读取长度不一致")
		}
		return h.Sum(nil)
	}
	comparePCM := func(src io.Reader, view io.Reader) {
		t.Helper()
		decode := func(r io.Reader) []byte {
			t.Helper()
			h := sha256.New()
			cmd := exec.CommandContext(ctx, decoder, "--silent", "--decode", "--stdout", "--force-raw-format", "--endian=little", "--sign=signed", "-")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = r, h, io.Discard
			check(t, cmd.Run())
			return h.Sum(nil)
		}
		if !bytes.Equal(decode(src), decode(view)) {
			t.Fatal("真实样本独立解码 PCM 不一致")
		}
	}
	for _, source := range receipt.Sources {
		func() {
			f, ok := byVersion[source.VersionID]
			if !ok {
				t.Fatal("真实样本固定源缺失")
			}
			link := links[source.TrackID]
			src, err := original.Open(f.Path)
			check(t, err)
			defer src.Close()
			file := indexed[source.TrackID]
			v, err := warm.Open(ctx, file.Path)
			check(t, err)
			defer v.Close()
			if v.Source().LinkID != link || v.Source().VersionID != f.VersionID || v.Source().LocationID != f.ID {
				t.Fatal("真实样本虚拟音轨未绑定固定来源")
			}
			a, err := flac.Parse(src, f.Size)
			check(t, err)
			b, err := flac.Parse(v, v.Size())
			check(t, err)
			if a.FrameBytes != b.FrameBytes || v.Size() != file.Size || v.HeaderSize() != file.HeaderSize || v.Size() != v.HeaderSize()+a.FrameBytes || b.FrameOffset != v.HeaderSize() {
				t.Fatal("真实样本虚拟大小或帧范围不符")
			}
			start := time.Now()
			originalDigest := digest(io.NewSectionReader(src, a.FrameOffset, a.FrameBytes), a.FrameBytes)
			out.originalRead += time.Since(start)
			start = time.Now()
			virtualDigest := digest(io.NewSectionReader(v, b.FrameOffset, b.FrameBytes), b.FrameBytes)
			out.virtualRead += time.Since(start)
			if !bytes.Equal(originalDigest, virtualDigest) {
				t.Fatal("真实样本压缩帧不一致")
			}
			var originalStream, outputStream [34]byte
			_, err = src.ReadAt(originalStream[:], 8)
			check(t, err)
			_, err = v.ReadAt(outputStream[:], 8)
			check(t, err)
			if originalStream != outputStream {
				t.Fatal("真实样本 STREAMINFO 改变")
			}
			effective, err := s.EffectiveMetadata(ctx, "track", source.TrackID)
			check(t, err)
			tags, err := virtualComments(effective)
			check(t, err)
			if !equalStringList(b.Comments, tags) {
				t.Fatal("真实样本生效标签不一致")
			}
			pictureCount := 0
			for _, block := range b.Blocks {
				if block.Kind != 6 {
					continue
				}
				pictureCount++
				p, err := flac.ParsePicture(v, block, v.Size())
				check(t, err)
				if p.Type != 3 || p.MIME != meta.cover.Current.Image.MIME || p.DataLength != int64(len(meta.coverBody)) {
					t.Fatal("真实样本输出封面描述错误")
				}
				body := make([]byte, int(p.DataLength))
				_, err = v.ReadAt(body, p.DataOffset)
				check(t, err)
				if !bytes.Equal(body, meta.coverBody) {
					t.Fatal("真实样本输出封面字节错误")
				}
			}
			if pictureCount != 1 {
				t.Fatal("真实样本输出正面封面数量错误")
			}
			if out.independentDecode {
				comparePCM(io.NewSectionReader(src, 0, f.Size), io.NewSectionReader(v, 0, v.Size()))
			}
			out.tracks++
			out.sourceBytes += f.Size
			out.virtualBytes += v.Size()
		}()
	}
	if out.tracks != len(receipt.Sources) || out.tracks == 0 {
		t.Fatal("真实样本虚拟曲目数量错误")
	}
	if stats := warm.ResourceStats(); stats.ActiveHandles != 0 || stats.HeaderBytes != 0 || stats.ImageCount != 1 {
		t.Fatalf("真实样本资源释放或共享封面不一致: %+v", stats)
	}
	return out
}

func equalStringList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
