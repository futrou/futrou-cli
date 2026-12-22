//go:build !windows

package utils

import (
	"os"
	"testing"
)

func TestEnableVirtualTerminalIsAlwaysOnForUnixTerminals(t *testing.T) {
	ok, restore := EnableVirtualTerminal(os.Stdout)
	if !ok {
		t.Fatal("a unix terminal understands escape sequences")
	}
	restore() // does nothing, and may be called any number of times
	restore()
}
