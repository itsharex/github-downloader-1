package ui

import (
	"os"
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestShellApartmentStaysOnWorker(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	worker := windows.GetCurrentThreadId()
	var shellThread uint32
	// A nested call exercises S_FALSE and both cleanup paths on failure.
	err := inShellApartment(func() error {
		return inShellApartment(func() error {
			shellThread = windows.GetCurrentThreadId()
			return os.ErrPermission
		})
	})
	if err != os.ErrPermission || worker != shellThread {
		t.Fatal(worker, shellThread, err)
	}
	// A leaked STA reference would prevent switching apartment models.
	if err := windows.CoInitializeEx(comReserved, windows.COINIT_MULTITHREADED); err != nil {
		t.Fatal(err)
	}
	windows.CoUninitialize()
}
