package archive

import (
	"fmt"
	"os"
	"syscall"
)

// 文件索引及卷序列号仅作变化筛选，不是跨设备身份的充分证明。
func observedKey(f *os.File, info os.FileInfo) (string, error) {
	var st syscall.ByHandleFileInformation
	if e := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &st); e != nil {
		return "", e
	}
	if st.FileIndexHigh == 0 && st.FileIndexLow == 0 {
		return "", fmt.Errorf("无法取得文件身份观察值")
	}
	return fmt.Sprintf("%d:%d:%d", st.VolumeSerialNumber, st.FileIndexHigh, st.FileIndexLow), nil
}

func singleLink(f *os.File, info os.FileInfo) bool {
	var st syscall.ByHandleFileInformation
	return syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &st) == nil && st.NumberOfLinks == 1
}
