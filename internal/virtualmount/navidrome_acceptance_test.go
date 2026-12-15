package virtualmount

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 仅在明确提供第三方实际程序的隔离运行环境执行，不以模拟扫描替代。
func checkNavidromeScan(t *testing.T, ctx context.Context, temp, point, relative, comment string, first bool) {
	t.Helper()
	executable := os.Getenv("DISCAVIUM_TEST_NAVIDROME")
	if executable == "" {
		return
	}
	data := filepath.Join(temp, "navidrome")
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"scan"}
	if first {
		args = append(args, "--full")
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	env := []string{}
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "ND_") {
			env = append(env, value)
		}
	}
	cmd.Env = append(env, "ND_MUSICFOLDER="+point, "ND_DATAFOLDER="+data, "ND_LOGLEVEL=info")
	raw, err := cmd.CombinedOutput()
	t.Logf("Navidrome actual scan: %s", raw)
	if err != nil {
		t.Fatal("实际 Navidrome 扫描失败", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(data, "navidrome.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	var gotPath, gotComment string
	var gotSize int64
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM media_file WHERE missing=0").Scan(&count); err != nil || count != 1 {
		t.Fatal("实际媒体库活跃记录数量不符", count, err)
	}
	err = db.QueryRowContext(ctx, "SELECT path,comment,size FROM media_file WHERE missing=0").Scan(&gotPath, &gotComment, &gotSize)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(point, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	if (filepath.ToSlash(gotPath) != relative && filepath.ToSlash(gotPath) != filepath.ToSlash(filepath.Join(point, filepath.FromSlash(relative)))) || gotComment != comment || gotSize != info.Size() {
		t.Fatal("真实 Navidrome 初扫/增量重扫内容不符", gotPath, gotComment, gotSize, relative, comment, info.Size())
	}
	t.Logf("V080_NAVIDROME_SCAN_PASS full=%t active=1 path=%s comment=%q exact_size=true", first, relative, comment)
}
