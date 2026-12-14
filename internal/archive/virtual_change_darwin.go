package archive

import (
	"fmt"
	"os"
	"syscall"
)

func frameChangeToken(f *os.File) string {
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Ctimespec.Sec <= 0 || st.Ctimespec.Nsec <= 0 || st.Ctimespec.Nsec >= 1e9 {
		return ""
	}
	var fs syscall.Statfs_t
	if syscall.Fstatfs(int(f.Fd()), &fs) != nil {
		return ""
	}
	var name []byte
	for _, c := range fs.Fstypename {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	if string(name) != "apfs" {
		return ""
	}
	return fmt.Sprintf("darwin:apfs:%d:%09d", st.Ctimespec.Sec, st.Ctimespec.Nsec)
}
