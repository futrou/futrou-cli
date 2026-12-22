//go:build !windows

package commands

import (
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Ctrl+C or a kill ends exec at once; the terminal comes back first.
func TestExecUndoesTheTerminalModesWhenItIsStopped(t *testing.T) {
	terminal := execToTerminal(t)
	exited := recordExit(t)
	release, ready := make(chan struct{}), make(chan struct{})
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.ReadMessage() // the command arrives after the signal handler is in place
		conn.WriteMessage(websocket.TextMessage, []byte(htopScreen))
		close(ready)
		<-release
	})
	go func() {
		<-ready
		syscall.Kill(syscall.Getpid(), syscall.SIGINT)
		deadline := time.Now().Add(3 * time.Second)
		for atomic.LoadInt32(exited) != 130 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		close(release) // the connection ends, and with it the command
	}()
	captureStdout(t, func() { runExecTimeout(server.wsURL(), "tok", "htop", 0) })
	if got := atomic.LoadInt32(exited); got != 130 {
		t.Fatalf("exit code = %d, want 130", got)
	}
	if !strings.Contains(terminal.String(), "\x1b[?1049l") {
		t.Fatalf("the terminal was not given back: %q", terminal.String())
	}
}
