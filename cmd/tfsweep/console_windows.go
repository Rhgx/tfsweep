package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The release build is a GUI program (-ldflags=-H=windowsgui), so a double click opens no console; run
// from a terminal, it borrows the terminal's console. A plain go build's console is hidden on a double click.

var (
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	getConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	getConsoleWindow      = kernel32.NewProc("GetConsoleWindow")
	attachConsole         = kernel32.NewProc("AttachConsole")
	freeConsole           = kernel32.NewProc("FreeConsole")
	showWindowProc        = windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow")
)

const (
	swHide              = 0
	attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS, (DWORD)-1
)

// setUpConsole finds where output goes and reports whether there is no console to print errors to.
// Without a command, a console program's own console is hidden, since the app window replaces it.
func setUpConsole(withCommand bool) (gui bool) {
	if hwnd, _, _ := getConsoleWindow.Call(); hwnd != 0 {
		// A console program. Its console was made for it alone when no other process shares it.
		var pids [2]uint32
		n, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
		if n != 1 || withCommand {
			return false
		}
		showWindowProc.Call(hwnd, swHide)
		freeConsole.Call()
		return true
	}
	// A GUI program: started from a terminal, it prints there.
	if ok, _, _ := attachConsole.Call(attachParentProcess); ok == 0 {
		return true
	}
	con, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return true
	}
	if !usable(os.Stdout) {
		os.Stdout = con
	}
	if !usable(os.Stderr) {
		os.Stderr = con
	}
	return false
}

// usable reports whether f is an open file, pipe or console, as a GUI program's standard handles are
// only when they were redirected.
func usable(f *os.File) bool {
	if f == nil {
		return false
	}
	t, err := windows.GetFileType(windows.Handle(f.Fd()))
	return err == nil && t != windows.FILE_TYPE_UNKNOWN
}

// showError shows a message box, for errors when there is no console to print them to.
func showError(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	caption, _ := windows.UTF16PtrFromString("TF Sweep")
	windows.MessageBox(0, t, caption, windows.MB_OK|windows.MB_ICONERROR)
}
