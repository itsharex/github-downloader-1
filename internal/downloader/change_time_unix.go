//go:build darwin || linux

package downloader

import (
	"os"

	"golang.org/x/sys/unix"
)

func fileChangeTime(f *os.File) (int64, bool) {
	var st unix.Stat_t
	err := unix.Fstat(int(f.Fd()), &st)
	return st.Ctim.Nano(), err == nil
}
