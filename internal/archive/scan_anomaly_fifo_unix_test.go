//go:build unix

package archive

import "golang.org/x/sys/unix"

// 创建命名管道夹具供 irregular_file 异常观察；不需要特权。
func mkfifoFixture(path string) error {
	return unix.Mkfifo(path, 0600)
}
