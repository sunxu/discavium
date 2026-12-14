package archive

import (
	"fmt"
	"os"
	"syscall"
)

// 只信任支持本机 inode 变化时间的文件系统。网络/虚拟/未知文件系统走完整帧核验。
func frameChangeToken(f *os.File) string {
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Ctim.Sec <= 0 || st.Ctim.Nsec <= 0 || st.Ctim.Nsec >= 1e9 {
		return ""
	}
	var fs syscall.Statfs_t
	if syscall.Fstatfs(int(f.Fd()), &fs) != nil {
		return ""
	}
	switch uint64(fs.Type) {
	case 0xef53, 0x58465342, 0x9123683e, 0x01021994, 0x794c7630: // ext, XFS, Btrfs, tmpfs, overlay
		return fmt.Sprintf("linux:%x:%d:%09d", uint64(fs.Type), st.Ctim.Sec, st.Ctim.Nsec)
	default:
		return ""
	}
}
