package ape

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// 由同一原生构建绑定组件实际 SHA-256；无固定身份的普通开发构建不擅自采用外部工具。
var installedHelperSHA256 string

// InstalledHelperDigest 是与主程序同次构建固定的组件身份；不声明实际组件存在或可用。
func InstalledHelperDigest() string { return installedHelperSHA256 }

// OpenInstalled 只接受主程序安装目录中的固定组件，不搜索 PATH，不接收用户提供的程序路径。
func OpenInstalled(ctx context.Context, source *os.File) (*Decoder, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, ErrDecoder
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return nil, ErrDecoder
	}
	name := "discavium-ape"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(filepath.Dir(executable), name)
	want, err := hex.DecodeString(installedHelperSHA256)
	if err != nil || len(want) != 32 {
		return nil, fmt.Errorf("%w：未绑定发行组件身份", ErrDecoder)
	}
	stat, err := os.Lstat(path)
	if err != nil || !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("%w：安装目录缺少有效组件", ErrDecoder)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrDecoder
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(stat, opened) {
		return nil, ErrDecoder
	}
	sum := sha256.New()
	if _, err = io.Copy(sum, f); err != nil || hex.EncodeToString(sum.Sum(nil)) != installedHelperSHA256 {
		return nil, fmt.Errorf("%w：组件摘要不匹配", ErrDecoder)
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(current, opened) || current.Size() != opened.Size() || !current.ModTime().Equal(opened.ModTime()) {
		return nil, ErrDecoder
	}
	// 安装目录须由用户保护，摘要验证并非对可任意改写本机程序目录的攻击者的沙箱。
	return Open(ctx, path, source)
}
