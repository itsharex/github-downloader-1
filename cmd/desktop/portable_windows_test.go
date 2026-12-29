package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

const portableTestLogs = "logs"

func TestPortableDesktopPaths(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, portableTestLogs)
	desktop := new(mygo.Application)
	if err := setPortablePaths(desktop, dir, logs); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[mygo.PathName]string{
		mygo.PathUserData: dir,
		mygo.PathCache:    filepath.Join(dir, portableCacheDir),
		mygo.PathLogs:     logs,
	} {
		got, err := desktop.Path(name)
		if err != nil || got != want {
			t.Fatal(name, got, want, err)
		}
		if info, err := os.Stat(got); err != nil || !info.IsDir() {
			t.Fatal(got, err)
		}
	}
}
