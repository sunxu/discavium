package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"
)

// Chromium 允许预连接 TCP 而暂未发送完整 HTTP 头。退出不能因
// 服务自己的读头超时与平滑退出截止同时到期而误报失败。
func TestShutdownWithIncompleteBrowserHeader(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	data := t.TempDir()
	go func() { done <- run(ctx, []string{"-data-dir", data, "-port", strconv.Itoa(port)}) }()
	addr := "127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	deadline := time.Now().Add(10 * time.Second)
	for {
		res, err := client.Get("http://" + addr + "/api/health")
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if res.StatusCode == 200 {
				break
			}
		}
		select {
		case err := <-done:
			t.Fatalf("服务提前退出: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("服务启动超时")
		}
		time.Sleep(20 * time.Millisecond)
	}
	incomplete, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer incomplete.Close()
	if _, err = incomplete.Write([]byte("GET /api/health HTTP/1.1\r\n")); err != nil {
		t.Fatal(err)
	}
	// 给真实服务接受连接一个极短的机会，不关闭或伪造浏览器连接。
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("未完成读头的闲置连接阻止正常退出: %v", err)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("正常退出超过有界期限")
	}
	t.Log("V090_BROWSER_RESTART_SHUTDOWN_PASS incomplete_header=true graceful=true bounded=true")
}
