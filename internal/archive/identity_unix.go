//go:build linux || darwin

package archive

import (
	"fmt"
	"os"
	"syscall"
)

// 设备号与 inode 仅作变化筛选，不能证明内容或卷的全局身份。
func observedKey(f *os.File, info os.FileInfo) (string, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Ino == 0 {
		return "", fmt.Errorf("无法取得文件身份观察值")
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), nil
}

func singleLink(f *os.File, info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1
}
