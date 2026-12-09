package main

import (
	"net/http"
)

const recoveryScopeHeader = "X-Discavium-Recovery-Scope"

func registerRecoveryScope(mux *http.ServeMux, scope string) {
	mux.HandleFunc("GET /api/recovery-scope", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"scope": scope})
	})
}

// 浏览器请求携带启动时取得的恢复域；旧页面面对同端口新管理库时必须拒绝。
// 保留既有无恢复域的本机 CLI/HTTP 接口契约；外部输入不能选择其他数据库。
func recoveryScopeGuard(next http.Handler, scope string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if received := r.Header.Get(recoveryScopeHeader); received != "" && received != scope {
			http.Error(w, "管理库已切换；请重新打开页面核查原冻结请求", http.StatusPreconditionFailed)
			return
		}
		next.ServeHTTP(w, r)
	})
}
