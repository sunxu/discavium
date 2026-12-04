package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("discavium", flag.ContinueOnError)
	data := flags.String("data-dir", "", "已存在的独立管理目录")
	root := flags.String("scan", "", "明确授权扫描的目录；指定后仅执行一次扫描")
	storageID := flags.Int64("storage-id", 0, "扫描已登记存储 ID，记录不可访问状态")
	full := flags.Bool("full", false, "重新读取所有支持格式的元数据（不是完整内容校验）")
	port := flags.Int("port", 18590, "本机 HTTP 端口")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return errors.New("未知参数")
	}
	if *storageID < 0 || (*storageID != 0 && *root != "") {
		return errors.New("scan 与 storage-id 互斥，ID 必须为正")
	}
	dir, e := archive.CanonicalDir(*data)
	if e != nil {
		return e
	}
	// 在打开或创建管理数据库之前核查原件边界。
	if *root != "" {
		p, e := archive.CanonicalDir(*root)
		if e != nil {
			return e
		}
		if archive.Overlap(dir, p) {
			return errors.New("管理目录与扫描根重叠")
		}
	}
	s, e := archive.Open(ctx, dir)
	if e != nil {
		return e
	}
	defer s.Close()
	if *root != "" || *storageID != 0 {
		var result archive.ScanResult
		if *storageID != 0 {
			result, e = s.ScanRegistered(ctx, *storageID, *full)
		} else {
			result, e = s.Scan(ctx, *root, *full)
		}
		if je := json.NewEncoder(os.Stdout).Encode(result); je != nil {
			return errors.Join(e, je)
		}
		return e
	}
	if *port < 1 || *port > 65535 {
		return errors.New("端口无效")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /api/storages", func(w http.ResponseWriter, r *http.Request) {
		items, e := s.Storages(r.Context())
		if e != nil {
			slog.Error("存储查询失败", "error", e)
			http.Error(w, "查询失败", 500)
			return
		}
		writeJSON(w, items)
	})
	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, r *http.Request) {
		after, limit := int64(0), 100
		var e error
		if v := r.URL.Query().Get("after"); v != "" {
			after, e = strconv.ParseInt(v, 10, 64)
			if e != nil || after < 0 {
				http.Error(w, "after 无效", 400)
				return
			}
		}
		if v := r.URL.Query().Get("limit"); v != "" {
			limit, e = strconv.Atoi(v)
			if e != nil || limit < 1 || limit > 500 {
				http.Error(w, "limit 无效", 400)
				return
			}
		}
		files, e := s.List(r.Context(), after, limit)
		if e != nil {
			slog.Error("查询失败", "error", e)
			http.Error(w, "查询失败", 500)
			return
		}
		writeJSON(w, files)
	})
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
	server := &http.Server{Addr: addr, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 本切片无 HTTP 写操作；拒绝非本机 Host，防止 DNS rebinding 访问本地资料。
		if r.Host != addr && r.Host != net.JoinHostPort("localhost", strconv.Itoa(*port)) {
			http.Error(w, "Host 无效", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})}
	l, e := net.Listen("tcp", addr)
	if e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(l) }()
	slog.Info("本机只读 API 已启动", "address", addr)
	select {
	case e = <-done:
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(stop)
	}
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if e := json.NewEncoder(w).Encode(v); e != nil {
		slog.Error("响应失败", "error", e)
	}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if e := run(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
