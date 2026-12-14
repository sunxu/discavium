package archive

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

var frameChangeKernel = syscall.NewLazyDLL("kernel32.dll")
var frameChangeBasicInfo = frameChangeKernel.NewProc("GetFileInformationByHandleEx")
var frameChangeVolumeInfo = frameChangeKernel.NewProc("GetVolumeInformationByHandleW")

func frameChangeToken(f *os.File) string {
	// FILE_BASIC_INFO.ChangeTime is distinct from user-settable LastWriteTime.
	var fs [32]uint16
	r, _, _ := frameChangeVolumeInfo.Call(f.Fd(), 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&fs[0])), uintptr(len(fs)))
	runtime.KeepAlive(f)
	name := syscall.UTF16ToString(fs[:])
	if r == 0 || name != "NTFS" && name != "ReFS" {
		return ""
	}
	var basic struct {
		Creation, Access, Write, Change int64
		Attributes, Padding             uint32
	}
	r, _, _ = frameChangeBasicInfo.Call(f.Fd(), 0, uintptr(unsafe.Pointer(&basic)), unsafe.Sizeof(basic))
	runtime.KeepAlive(f)
	if r == 0 || basic.Change <= 0 || basic.Change%10000000 == 0 {
		return ""
	}
	return fmt.Sprintf("windows:%s:%d", name, basic.Change)
}
