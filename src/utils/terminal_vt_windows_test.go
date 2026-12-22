//go:build windows

package utils

import (
	"os"
	"testing"
)

// A pipe or a file is no console: no escape sequence may be written to it, and nothing is changed.
func TestEnableVirtualTerminalSaysNoForSomethingThatIsNoConsole(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ok, restore := EnableVirtualTerminal(w)
	if ok {
		t.Fatal("a pipe is no console")
	}
	restore()
}
