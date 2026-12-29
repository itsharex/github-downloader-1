package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const (
	portableTestExecutable = "GitTrove 测试.exe"
	portableTestChild      = "GITTROVE_TEST_PORTABLE_EXE"
	portableTestRun        = "-test.run=^TestWindowsPortableData$"
	portableTestAppData    = "APPDATA"
	portableTestMarker     = "portable-test"
	portableTestOverride   = "override"
)

// Run a copy so the real executable path, working directory and APPDATA are
// independent. Never create a data folder alongside a developer's test binary.
func TestWindowsPortableData(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv(portableTestChild) != exe {
		image, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		child := filepath.Join(t.TempDir(), portableTestExecutable)
		if err = os.WriteFile(child, image, privateFileMode); err != nil {
			t.Fatal(err)
		}
		t.Setenv(portableTestAppData, t.TempDir())
		t.Setenv(portableTestChild, child)
		cmd := exec.CommandContext(t.Context(), child, portableTestRun)
		cmd.Dir = t.TempDir()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		return
	}

	ctx := t.Context()
	normal := filepath.Join(os.Getenv(portableTestAppData), applicationDirName)
	portable := filepath.Join(filepath.Dir(exe), portableDirName)
	override := filepath.Join(t.TempDir(), portableTestOverride)
	check := func(explicit, want string, reopen bool) {
		t.Helper()
		a, err := Open(ctx, explicit, false)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
		}()
		if a.dataDir != want || a.LogDirectory() != filepath.Join(want, logsDirectory) {
			t.Fatal(a.dataDir, a.LogDirectory(), want)
		}
		if (a.PortableDirectory() != emptyString) != (want == portable) {
			t.Fatal(a.PortableDirectory(), want)
		}
		var saved string
		if reopen {
			if err := a.Store.Get(ctx, portableTestMarker, &saved); err != nil || saved != want {
				t.Fatal(saved, err)
			}
		} else if err := a.Store.Put(ctx, portableTestMarker, want); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(portableDirName, privateDirMode); err != nil {
		t.Fatal(err)
	}
	check(emptyString, normal, false)
	if _, err := os.Stat(portable); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(portable, err)
	}
	if err := os.WriteFile(portable, nil, privateFileMode); err != nil {
		t.Fatal(err)
	}
	check(emptyString, normal, true)
	if err := os.Remove(portable); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(portable, privateDirMode); err != nil {
		t.Fatal(err)
	}
	check(emptyString, portable, false)
	check(override, override, false)
	check(emptyString, portable, true)
	if err := os.Rename(portable, filepath.Join(t.TempDir(), portableDirName)); err != nil {
		t.Fatal(err)
	}
	check(emptyString, normal, true)
	// An unusable portable database must not silently open the normal one.
	if err := os.MkdirAll(filepath.Join(portable, databaseFilename), privateDirMode); err != nil {
		t.Fatal(err)
	}
	if a, err := Open(ctx, emptyString, false); err == nil {
		t.Fatal(a.dataDir, a.Close())
	}
	check(override, override, true)
}
