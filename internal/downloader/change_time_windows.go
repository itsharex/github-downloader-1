package downloader

import (
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FILE_BASIC_INFO.ChangeTime also changes when a copy restores LastWriteTime.
func fileChangeTime(f *os.File) (int64, bool) {
	// A second in-place write can share this clock tick with the first.
	// Only cache timestamps that predate the start of this observation.
	var now windows.Filetime
	windows.GetSystemTimeAsFileTime(&now)
	var basic struct {
		CreationTime, LastAccessTime, LastWriteTime, ChangeTime windows.Filetime
		FileAttributes                                          uint32
		_                                                       uint32
	}
	err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic)))
	runtime.KeepAlive(f)
	changed := basic.ChangeTime.Nanoseconds()
	return changed, err == nil && basic.ChangeTime != (windows.Filetime{}) && changed < now.Nanoseconds()
}
