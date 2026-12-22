//go:build !windows

package utils

import "os"

// EnableVirtualTerminal makes the terminal f understand escape sequences (colors, the alternate screen, ...). Unix
// terminals always do; ok is true for them, and restore does nothing. See terminal_vt_windows.go.
func EnableVirtualTerminal(f *os.File) (ok bool, restore func()) {
	return true, func() {}
}
