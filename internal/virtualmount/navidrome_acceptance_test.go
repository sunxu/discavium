package virtualmount

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	env = append(env, "ND_MUSICFOLDER="+point, "ND_DATAFOLDER="+data, "ND_LOGLEVEL=info", "ND_SCANNER_ENABLED=false", "ND_SCANNER_SCANONSTARTUP=false", "ND_ENABLEINSIGHTSCOLLECTOR=false")
	if first {
		initializeNavidrome(t, ctx, executable, env)
	}
	cmd.Env = env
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

// Navidrome scan 不创建空库 Schema；使用其正式服务首次初始化及首次管理员 API。
// 仅绑定随机 loopback 端口、临时数据目录和本地合成音乐，随机测试密码不记录。
func initializeNavidrome(t *testing.T, ctx context.Context, executable string, env []string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	_, port, err := net.SplitHostPort(address)
	l.Close()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, executable, "--address", "127.0.0.1", "--port", port)
	cmd.Env = env
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stopped := false
	defer func() {
		if !stopped {
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				<-done
				t.Error("Navidrome 初始化进程未正常退出")
			}
		}
	}()
	client := &http.Client{Timeout: 2 * time.Second}
	base := "http://" + address
	deadline := time.Now().Add(20 * time.Second)
	for {
		select {
		case err := <-done:
			stopped = true
			t.Fatalf("Navidrome 初始化进程提前退出: %v %s", err, logs.String())
		default:
		}
		res, err := client.Get(base + "/ping")
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("Navidrome 初始化服务未就绪")
		}
		time.Sleep(100 * time.Millisecond)
	}
	var secret [24]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{"username": "isolated-test-admin", "password": hex.EncodeToString(secret[:])})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/auth/createAdmin", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatal("Navidrome 首次管理员设置失败", res.StatusCode)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		stopped = true
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal("Navidrome 正常关闭失败", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Navidrome 正常关闭超时")
	}
	t.Log("V080_NAVIDROME_INITIALIZED native_schema=true actual_admin_api=true loopback=true")
}
