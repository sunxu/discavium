package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"

	"github.com/sunxu/discavium/internal/archive"
)

// 备份/验证/恢复是独立的一次性本机操作，不启动 HTTP 或挂载。
func runBackupAction(ctx context.Context, flags *flag.FlagSet, backup bool, data, verify, restore, parent string) error {
	allowed := map[string]bool{}
	switch {
	case backup && data != "" && verify == "" && restore == "" && parent == "":
		allowed["backup"], allowed["data-dir"] = true, true
	case !backup && data == "" && verify != "" && restore == "" && parent == "":
		allowed["verify-backup"] = true
	case !backup && data == "" && verify == "" && restore != "" && parent != "":
		allowed["restore-backup"], allowed["restore-parent"] = true, true
	default:
		return errors.New("备份、验证、恢复必须独立执行并明确指定对应目录")
	}
	valid := true
	flags.Visit(func(f *flag.Flag) {
		if !allowed[f.Name] {
			valid = false
		}
	})
	if !valid {
		return errors.New("备份操作不得混用其他管理参数")
	}
	out := json.NewEncoder(os.Stdout)
	switch {
	case backup:
		dir, manifest, err := archive.BackupDirectory(ctx, data)
		if err != nil {
			return err
		}
		return out.Encode(struct {
			Directory string                 `json:"directory"`
			Manifest  archive.BackupManifest `json:"manifest"`
		}{dir, manifest})
	case verify != "":
		manifest, err := archive.VerifyBackup(ctx, verify)
		if err != nil {
			return err
		}
		return out.Encode(manifest)
	default:
		dir, err := archive.RestoreBackup(ctx, restore, parent)
		if err != nil {
			return err
		}
		return out.Encode(map[string]string{"restored_data_dir": dir})
	}
}
