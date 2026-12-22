//go:build windows

package utils

import (
	"os"

	"golang.org/x/sys/windows"
)

// EnableVirtualTerminal makes the console f understand escape sequences (colors, the alternate screen, ...), which
// cmd.exe and PowerShell in the classic console only do once a program asks for it. ok is false when f is no console
// or the Windows version cannot (before Windows 10): nothing but plain text may be written to it then. restore puts
// the console mode back as it was.
func EnableVirtualTerminal(f *os.File) (ok bool, restore func()) {
	handle := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return false, func() {}
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true, func() {} // Windows Terminal, or a program that already did
	}
	if err := windows.SetConsoleMode(handle, mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return false, func() {}
	}
	return true, func() { _ = windows.SetConsoleMode(handle, mode) }
}
