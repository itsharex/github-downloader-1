package downloader

import "golang.org/x/sys/unix"

// Android's untrusted_app policy forbids hard links, even inside noBackupFilesDir.
// Both names are in the same private directory. Never replace a competing file.
func publishExclusive(temp, final string) error {
	return unix.Renameat2(unix.AT_FDCWD, temp, unix.AT_FDCWD, final, unix.RENAME_NOREPLACE)
}
