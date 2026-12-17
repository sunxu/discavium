package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
	"github.com/sunxu/discavium/internal/virtualmount"
)

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("discavium", flag.ContinueOnError)
	version := flags.Bool("version", false, "输出实际构建信息；不打开数据库")
	data := flags.String("data-dir", "", "已存在的独立管理目录")
	root := flags.String("scan", "", "明确授权扫描的目录；指定后仅执行一次扫描")
	storageID := flags.Int64("storage-id", 0, "扫描已登记存储 ID，记录不可访问状态")
	rebindID := flags.Int64("rebind-storage", 0, "明确确认换路径的存储 ID")
	rebindPath := flags.String("rebind-path", "", "同一目录身份的新根路径")
	full := flags.Bool("full", false, "重新读取所有支持格式的元数据（不是完整内容校验）")
	verify := flags.Int64("verify-file", 0, "按需 SHA-256 校验登记位置 ID")
	moveFrom := flags.Int64("move-from", 0, "明确确认移动的旧位置 ID")
	moveTo := flags.Int64("move-to", 0, "明确确认移动的新位置 ID")
	abandon := flags.Int64("abandon-scan", 0, "显式终止指定未完成扫描 ID")
	create := flags.String("create-archive", "", "人工创建逻辑档案")
	group := flags.Int64("archive-id", 0, "待编辑的逻辑档案 ID")
	add := flags.Int64("add-file", 0, "明确确认的原始文件 ID")
	addFiles := flags.String("add-files", "", "批量确认的原始文件 ID，逗号分隔，最多 500 个")
	remove := flags.Int64("remove-file", 0, "解除成员的原始文件 ID")
	port := flags.Int("port", 18590, "本机 HTTP 端口")
	config := archive.DefaultVirtualConfig()
	flags.IntVar(&config.MaxHandles, "virtual-handles", config.MaxHandles, "虚拟文件活跃句柄预算（1–128）")
	flags.IntVar(&config.ImageMiB, "virtual-image-mib", config.ImageMiB, "共享图片逻辑缓存 MiB（1–64）")
	flags.IntVar(&config.HeaderMiB, "virtual-header-mib", config.HeaderMiB, "活跃非共享头部逻辑预算 MiB（1–64）")
	flags.IntVar(&config.Builders, "virtual-builders", config.Builders, "并发打开构建槽（1–2）")
	flags.StringVar(&config.Naming, "virtual-naming", config.Naming, "number-title 或 title-only（始终保留稳定 ID 后缀）")
	mountPath := flags.String("mount-path", "", "启动服务时明确挂载到指定绝对路径")
	mountIDs := flags.String("mount-release-ids", "", "挂载发行版 ID 清单，逗号分隔（最多500项）")
	mountIDsFile := flags.String("mount-release-ids-file", "", "从 JSON 数组文件读取挂载发行版 ID")
	backup := flags.Bool("backup", false, "为已存在的管理库生成一致性备份")
	verifyBackup := flags.String("verify-backup", "", "只读验证已完成的备份目录")
	restoreBackup := flags.String("restore-backup", "", "恢复可信备份至独立新管理目录")
	restoreParent := flags.String("restore-parent", "", "显式授权的独立恢复父目录")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return errors.New("未知参数")
	}
	if *version {
		valid := true
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "version" {
				valid = false
			}
		})
		if !valid {
			return errors.New("version 必须独立执行")
		}
		return json.NewEncoder(os.Stdout).Encode(currentBuildVersion())
	}
	if *backup || *verifyBackup != "" || *restoreBackup != "" || *restoreParent != "" {
		return runBackupAction(ctx, flags, *backup, *data, *verifyBackup, *restoreBackup, *restoreParent)
	}
	if *storageID < 0 || (*storageID != 0 && *root != "") {
		return errors.New("scan 与 storage-id 互斥，ID 必须为正")
	}
	actions := 0
	for _, enabled := range []bool{*root != "", *storageID != 0, *abandon != 0, *create != "", *add != 0, *addFiles != "", *remove != 0, *verify != 0, *moveFrom != 0 || *moveTo != 0, *rebindID != 0 || *rebindPath != ""} {
		if enabled {
			actions++
		}
	}
	if *rebindID < 0 || (*rebindID != 0) != (*rebindPath != "") {
		return errors.New("重绑必须同时指定存储 ID 及新路径")
	}
	if *moveFrom < 0 || *moveTo < 0 || (*moveFrom != 0) != (*moveTo != 0) {
		return errors.New("移动确认必须同时指定两个正整数位置 ID")
	}
	if actions > 1 || *verify < 0 || *abandon < 0 || *group < 0 || *add < 0 || *remove < 0 || ((*add != 0 || *addFiles != "" || *remove != 0) != (*group != 0)) {
		return errors.New("管理操作互斥，成员操作必须指定正整数 archive-id")
	}
	if err := config.Validate(); err != nil {
		return err
	}
	if actions == 0 && (*port < 1 || *port > 65535) {
		return errors.New("端口无效")
	}
	var mountReleases []int64
	mountSelection := *mountIDs != "" || *mountIDsFile != ""
	if (*mountPath != "") != mountSelection || (*mountIDs != "" && *mountIDsFile != "") || (*mountPath != "" && actions != 0) {
		return errors.New("启动挂载必须同时提供路径与一种发行版 ID 来源，不得与一次性操作混用")
	}
	if mountSelection {
		var err error
		mountReleases, err = parseMountReleaseIDs(*mountIDs, *mountIDsFile, archive.MaxVirtualSnapshotReleases)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(*mountPath) || filepath.Clean(*mountPath) != *mountPath {
			return archive.ErrVirtualMountPath
		}
	}
	dir, e := archive.CanonicalDir(*data)
	if e != nil {
		return e
	}
	// 在打开或创建管理数据库之前核查原件边界。
	checkPath := *root
	if *rebindPath != "" {
		checkPath = *rebindPath
	}
	if checkPath != "" {
		p, e := archive.CanonicalDir(checkPath)
		if e != nil {
			return e
		}
		if archive.Overlap(dir, p) {
			return errors.New("管理目录与扫描根重叠")
		}
	}
	if *mountPath != "" && archive.Overlap(dir, *mountPath) {
		return archive.ErrVirtualMountPath
	}
	s, e := archive.OpenConfigured(ctx, dir, config)
	if e != nil {
		return e
	}
	defer s.Close()
	switch {
	case *rebindID != 0:
		r, err := s.RebindStorage(ctx, *rebindID, *rebindPath)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(r)
	case *moveFrom != 0:
		m, err := s.ConfirmMove(ctx, *moveFrom, *moveTo)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	case *verify != 0:
		v, err := s.VerifyFile(ctx, *verify)
		if v.ID != 0 {
			err = errors.Join(err, json.NewEncoder(os.Stdout).Encode(v))
		}
		return err
	case *abandon != 0:
		return s.AbandonScan(ctx, *abandon)
	case *create != "":
		g, err := s.CreateGroup(ctx, *create)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(g)
	case *add != 0:
		return s.AddMember(ctx, *group, *add)
	case *addFiles != "":
		ids, err := parseFileIDs(*addFiles)
		if err != nil {
			return err
		}
		return s.AddMembers(ctx, *group, ids)
	case *remove != 0:
		return s.RemoveMember(ctx, *group, *remove)
	}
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
	scope, e := s.RecoveryScope()
	if e != nil {
		return e
	}
	mux := http.NewServeMux()
	registerRecoveryScope(mux, scope)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /api/storages", func(w http.ResponseWriter, r *http.Request) {
		items, e := s.Storages(r.Context())
		if e != nil {
			slog.Error("存储查询失败", "error_type", logErrorType(e))
			http.Error(w, "查询失败", 500)
			return
		}
		writeJSON(w, items)
	})
	mux.HandleFunc("GET /api/storage-rebinds", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, s.Rebinds)
	})
	mux.HandleFunc("GET /api/scans", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, s.Tasks)
	})
	mux.HandleFunc("GET /api/archives", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, s.Groups)
	})
	mux.HandleFunc("GET /api/archives/{id}/members", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "档案 ID 无效", 400)
			return
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Member, error) {
			return s.Members(ctx, id, after, limit)
		})
	})
	mux.HandleFunc("GET /api/moves", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, s.Moves)
	})
	mux.HandleFunc("GET /api/versions/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "版本 ID 无效", 400)
			return
		}
		v, err := s.VersionDetail(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "版本不存在", 404)
			return
		}
		if err != nil {
			slog.Error("版本查询失败", "error_type", logErrorType(err))
			http.Error(w, "版本查询失败", 500)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /api/files/{id}/availability", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "位置 ID 无效", 400)
			return
		}
		a, err := s.CheckAvailability(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "当前登记位置不存在", 404)
			return
		}
		if err != nil {
			slog.Error("现场可用性检查失败", "error_type", logErrorType(err))
			http.Error(w, "现场可用性检查失败", 409)
			return
		}
		writeJSON(w, a)
	})
	mux.HandleFunc("GET /api/files/{id}/pictures", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "位置 ID 无效", 400)
			return
		}
		p, err := s.Pictures(r.Context(), id)
		if err != nil {
			slog.Error("图片观察失败", "error_type", logErrorType(err))
			http.Error(w, "当前图片观察不可用", 409)
			return
		}
		writeJSON(w, p)
	})
	mux.HandleFunc("GET /api/files/{id}/verifications", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "位置 ID 无效", 400)
			return
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Verification, error) {
			return s.Verifications(ctx, id, after, limit)
		})
	})
	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("original_file_id") {
			id, err := strconv.ParseInt(q.Get("original_file_id"), 10, 64)
			if err != nil || id <= 0 || q.Has("storage_id") || q.Has("dir") {
				http.Error(w, "original_file_id 无效或混用筛选条件", 400)
				return
			}
			servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Entry, error) {
				return s.ListOriginalFile(ctx, id, after, limit)
			})
			return
		}
		if q.Has("storage_id") || q.Has("dir") {
			id, err := strconv.ParseInt(q.Get("storage_id"), 10, 64)
			if err != nil || id <= 0 || !fs.ValidPath(q.Get("dir")) {
				http.Error(w, "storage_id 或 dir 无效", 400)
				return
			}
			servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Entry, error) {
				return s.ListDirectory(ctx, id, q.Get("dir"), after, limit)
			})
			return
		}
		servePage(w, r, s.List)
	})
	registerArchiveRoutes(mux, s)
	registerReleaseRoutes(mux, s)
	externalSource, err := musicbrainz.NewDefaultService(currentBuildVersion().Revision)
	if err != nil {
		return err
	}
	defer externalSource.Disable()
	registerMusicBrainzRoutes(mux, externalSource)
	registerCatalogVersionRoutes(mux, externalSource, s)
	registerArtistCatalogRoutes(mux, externalSource, s)
	registerArtistDirectoryRoutes(mux, externalSource, s)
	registerMusicBrainzImportRoutes(mux, externalSource, s)
	mount := virtualmount.NewManager(s)
	previews := new(virtualPreviewCache)
	defer previews.clear()
	registerVirtualMountRoutes(mux, s, mount, previews)
	registerSystemRoutes(mux, s, mount, *port)
	registerBackupRoutes(mux, s, ctx)
	registerScanRoutes(mux, s, ctx)
	registerVerificationRoutes(mux, s, ctx)
	registerWebRoutes(mux)
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
	server := &http.Server{Addr: addr, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, Handler: localAPIHandler(recoveryScopeGuard(markMountChanges(mux, mount, previews), scope), addr, net.JoinHostPort("localhost", strconv.Itoa(*port)))}
	l, e := net.Listen("tcp", addr)
	if e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(l) }()
	slog.Info("本机管理 API 已启动", "address", addr)
	if *mountPath != "" {
		if err := mount.Mount(ctx, *mountPath, mountReleases); err != nil {
			slog.Error("启动挂载失败；管理服务仍可用于查看状态和重试", "error_type", logErrorType(err))
		}
	}
	defer shutdownMount(mount)
	select {
	case e = <-done:
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	case <-ctx.Done():
		shutdownMount(mount)
		// 浏览器预连接可能尚未发送完整请求头。退出限时必须覆盖读头
		// 的服务端超时及关闭连接的轮询余量，不提前关闭正在完成的请求。
		stop, cancel := context.WithTimeout(context.Background(), server.ReadHeaderTimeout+5*time.Second)
		defer cancel()
		return server.Shutdown(stop)
	}
}
func servePage[T any](w http.ResponseWriter, r *http.Request, load func(context.Context, int64, int) ([]T, error)) {
	servePageWithError(w, r, load, func(err error) {
		slog.Error("查询失败", "error_type", logErrorType(err))
		http.Error(w, "查询失败", 500)
	})
}

func servePageWithError[T any](w http.ResponseWriter, r *http.Request, load func(context.Context, int64, int) ([]T, error), onError func(error)) {
	after, limit := int64(0), 100
	var err error
	if v := r.URL.Query().Get("after"); v != "" {
		after, err = strconv.ParseInt(v, 10, 64)
		if err != nil || after < 0 {
			http.Error(w, "after 无效", 400)
			return
		}
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil || limit < 1 || limit > 500 {
			http.Error(w, "limit 无效", 400)
			return
		}
	}
	items, err := load(r.Context(), after, limit)
	if err != nil {
		onError(err)
		return
	}
	writeJSON(w, items)
}

func parseFileIDs(raw string) ([]int64, error) {
	parts := strings.Split(raw, ",")
	if len(parts) > 500 {
		return nil, errors.New("最多确认 500 个文件")
	}
	ids := make([]int64, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("文件 ID 无效")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if e := json.NewEncoder(w).Encode(v); e != nil {
		slog.Error("响应失败", "error_type", logErrorType(e))
	}
}
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if e := run(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
