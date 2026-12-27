//go:build !windows

package ui

import "github.com/egoist/mygo"

func openLocalPath(path string) error {
	return mygo.Shell.OpenPath(path)
}
