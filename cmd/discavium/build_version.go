package main

import (
	"io/fs"
	"runtime"
	"runtime/debug"

	"github.com/sunxu/discavium/internal/ape"
)

type buildVersion struct {
	Revision        string `json:"revision"`
	Modified        *bool  `json:"modified"`
	GoVersion       string `json:"go_version"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	CGO             string `json:"cgo_enabled"`
	Web             bool   `json:"embedded_web"`
	APEHelperSHA256 string `json:"ape_helper_sha256,omitempty"`
}

// 使用 Go 原生构建证据；无 VCS 信息时明确 unknown，不伪造版本号。
func currentBuildVersion() buildVersion {
	v := buildVersion{Revision: "unknown", GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, CGO: "unknown", APEHelperSHA256: ape.InstalledHelperDigest()}
	_, err := fs.Stat(webAssets, "web/dist/index.html")
	v.Web = err == nil
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if setting.Value != "" {
					v.Revision = setting.Value
				}
			case "vcs.modified":
				if setting.Value == "true" || setting.Value == "false" {
					modified := setting.Value == "true"
					v.Modified = &modified
				}
			case "CGO_ENABLED":
				v.CGO = setting.Value
			}
		}
	}
	return v
}
