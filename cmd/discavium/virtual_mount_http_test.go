package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

func TestVirtualMountHTTP(t *testing.T) {
	ctx := context.Background()
	s, err := archive.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.CreateRelease(ctx, archive.Release{Title: "preview"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	manager := virtualmount.NewManager(s)
	registerVirtualMountRoutes(mux, s, manager)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(method, path, body, header string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("X-Discavium-Write", header)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
	}
	request("GET", mountAPI, "", "", 200)
	request("POST", mountAPI+"/preview", `{"release_ids":[1]}`, "", 403)
	request("POST", mountAPI+"/preview", "null", "1", 400)
	request("POST", mountAPI+"/preview", `{"release_ids":[1,1]}`, "1", 400)
	request("POST", mountAPI+"/preview", `{"release_ids":[1]}`, "1", 200)
	request("POST", mountAPI+"/mount", `{"release_ids":[1],"path":""}`, "1", 400)
	request("POST", mountAPI+"/mount", `{"release_ids":[1],"path":"relative"}`, "1", 409)
	request("POST", mountAPI+"/refresh", "null", "1", 400)
	request("POST", mountAPI+"/refresh", "{}", "1", 409)
	request("POST", mountAPI+"/unmount", "{}", "1", 200)
	if manager.Status().State != "idle" {
		t.Fatal(manager.Status())
	}
}
