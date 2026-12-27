package ui

import (
	"runtime"

	"golang.org/x/sys/windows"
)

const (
	shellOpenVerb                = "open"
	shellNoOwner  windows.Handle = 0
	comReserved   uintptr        = 0
	shellCOMFlags                = windows.COINIT_APARTMENTTHREADED | windows.COINIT_DISABLE_OLE1DDE
)

// Called by v.work. MyGo's OpenPath routes ShellExecuteW back to the UI
// thread, where a slow handler would block input and repainting.
func openLocalPath(path string) error {
	target, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	verb, err := windows.UTF16PtrFromString(shellOpenVerb)
	if err != nil {
		return err
	}
	return inShellApartment(func() error {
		return windows.ShellExecute(shellNoOwner, verb, target, nil, nil, windows.SW_SHOWNORMAL)
	})
}

func inShellApartment(run func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// x/sys reports S_FALSE as an error. The thread already has an STA in
	// that case, and this successful initialization still needs balancing.
	if err := windows.CoInitializeEx(comReserved, shellCOMFlags); err != nil && err != windows.Errno(windows.S_FALSE) {
		return err
	}
	defer windows.CoUninitialize()
	return run()
}
