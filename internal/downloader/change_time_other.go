//go:build !windows && !darwin && !linux

package downloader

import "os"

// Without a change token, never infer identical content from modification time.
func fileChangeTime(*os.File) (int64, bool) { return emptyCount, false }
