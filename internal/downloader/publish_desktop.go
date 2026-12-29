//go:build !android

package downloader

import "os"

func publishExclusive(temp, final string) error {
	return os.Link(temp, final)
}
