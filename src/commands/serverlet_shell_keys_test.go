package commands

import (
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// What is typed while there is no connection is dropped, and typing works again after the reconnect.
func TestShellKeysReachTheNewConnectionAfterAReconnect(t *testing.T) {
	fastShellTimes(t)
	got := make(chan string, 1)
	s := newReconnectServer(t,
		func(conn *websocket.Conn) { time.Sleep(80 * time.Millisecond); dropped(conn) },
		func(conn *websocket.Conn) {
			_, data, err := conn.ReadMessage()
			if err == nil {
				got <- string(data)
			}
			finished(conn)
		},
	)
	stdin := withPipedStdin(t)
	go func() {
		for s.count.Load() < 2 {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		stdin.Write([]byte("x"))
	}()
	var err error
	captureStdout(t, func() { err = runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case data := <-got:
		if data != "x" {
			t.Fatalf("typed %q", data)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the key typed after the reconnect never arrived")
	}
}

// A shell that exits normally leaves the terminal as it found it: nothing is reset that was never set.
func TestShellExitLeavesAPlainTerminalAlone(t *testing.T) {
	fastShellTimes(t)
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte("bye\r\n"))
		finished(conn)
	})
	out, _ := runSession(t, s)
	if strings.Contains(out, "\x1b[?") || strings.Contains(out, "\x18") {
		t.Fatalf("a plain session changed terminal modes: %q", out)
	}
}

// Ctrl+C while the connection is down and the CLI is waiting to dial again gives up.
func TestShellCtrlCWhileReconnectingGivesUp(t *testing.T) {
	fastShellTimes(t)
	reconnectUnit = 5 * time.Second
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		dropped(conn)
	})
	stdin := withPipedStdin(t)
	go func() {
		time.Sleep(300 * time.Millisecond)
		stdin.Write([]byte{3})
	}()
	done := make(chan error, 1)
	go func() {
		captureStdout(t, func() { done <- runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) })
	}()
	select {
	case err := <-done:
		if err != nil || s.count.Load() != 1 {
			t.Fatalf("err = %v, connections = %d, want it to end after one", err, s.count.Load())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Ctrl+C did not end the wait for the reconnect")
	}
}

// a lost connection after something other than exit is still dialled again
func TestShellReconnectsWhenOtherInputPrecedesTheDrop(t *testing.T) {
	fastShellTimes(t)
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		conn.ReadMessage()
		dropped(conn)
	}, finished)
	stdin := withPipedStdin(t)
	done := make(chan error, 1)
	go func() { captureStdout(t, func() { done <- runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) }) }()
	time.Sleep(50 * time.Millisecond)
	stdin.Write([]byte("exits\rexit 1 \rls\r"))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the session did not end")
	}
	if s.count.Load() != 2 {
		t.Fatalf("connected %d times, want 2", s.count.Load())
	}
}

func TestShellExitIsForgottenAfterTheWindow(t *testing.T) {
	k := &shellKeys{}
	k.mu.Lock()
	k.track('x')
	for _, b := range []byte("\x7fexit\r") {
		k.track(b)
	}
	k.mu.Unlock()
	if !k.typedExit() {
		t.Fatal("exit was not noticed")
	}
	old := shellExitWindow
	shellExitWindow = time.Millisecond
	t.Cleanup(func() { shellExitWindow = old })
	time.Sleep(5 * time.Millisecond)
	if k.typedExit() {
		t.Fatal("an old exit must not end a later lost connection")
	}
}

func TestShellClosesOnTwoQuickCtrlCs(t *testing.T) {
	fastShellTimes(t)
	got := make(chan []byte, 1)
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		var typed []byte
		for {
			_, d, err := conn.ReadMessage()
			if err != nil {
				got <- typed
				return
			}
			typed = append(typed, d...)
		}
	}, finished)
	stdin := withPipedStdin(t)
	done := make(chan error, 1)
	go func() { captureStdout(t, func() { done <- runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) }) }()
	time.Sleep(50 * time.Millisecond)
	stdin.Write([]byte{3})
	select {
	case <-done:
		t.Fatal("one Ctrl+C must go to the remote shell, not close it")
	case <-time.After(150 * time.Millisecond):
	}
	stdin.Write([]byte{3})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("two quick Ctrl+C must close the session")
	}
	if s.count.Load() != 1 {
		t.Fatalf("connected %d times, want 1 (no reconnect after the user left)", s.count.Load())
	}
	if typed := <-got; string(typed) != "\x03" {
		t.Fatalf("the shell got %q, want only the first Ctrl+C", typed)
	}
}

func TestShellCtrlCsFarApartDoNotClose(t *testing.T) {
	fastShellTimes(t)
	old := shellCtrlCWindow
	shellCtrlCWindow = 30 * time.Millisecond
	t.Cleanup(func() { shellCtrlCWindow = old })
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})
	stdin := withPipedStdin(t)
	done := make(chan error, 1)
	go func() { captureStdout(t, func() { done <- runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) }) }()
	time.Sleep(50 * time.Millisecond)
	for i := 0; i < 3; i++ {
		stdin.Write([]byte{3})
		time.Sleep(120 * time.Millisecond)
	}
	select {
	case <-done:
		t.Fatal("slow Ctrl+C presses must not close the shell")
	default:
	}
	stdin.Write([]byte{3, 3})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("two quick presses must close it")
	}
}

// The reported bug: a connection lost while the user was typing took the line with it. It is typed into
// the new shell, with what was typed while there was no shell, and nothing is run by itself.
func TestShellKeepsTheTypedLineAcrossAReconnect(t *testing.T) {
	fastShellTimes(t)
	oldSettle, oldSilent := shellSettle, shellSilentReady
	shellSettle, shellSilentReady = 20*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { shellSettle, shellSilentReady = oldSettle, oldSilent })
	shellQuietReconnect = time.Minute // a quick reconnect
	got := make(chan string, 1)
	down := make(chan struct{})
	typedWhileDown := make(chan struct{})
	s := newReconnectServer(t,
		func(conn *websocket.Conn) {
			conn.WriteMessage(websocket.BinaryMessage, []byte("$ "))
			var typed []byte
			for string(typed) != "ls\recho hel" {
				_, d, err := conn.ReadMessage()
				if err != nil {
					return
				}
				typed = append(typed, d...)
			}
			dropped(conn)
			close(down)
		},
		func(conn *websocket.Conn) {
			<-typedWhileDown
			conn.WriteMessage(websocket.TextMessage, []byte("\x1b[33mConnecting to serverlet web...\x1b[0m\r\n"))
			conn.WriteMessage(websocket.TextMessage, []byte("\x1b[32m✓ Connected to serverlet shell\x1b[0m\r\n"))
			conn.WriteMessage(websocket.BinaryMessage, []byte("new$ "))
			_, d, err := conn.ReadMessage()
			if err == nil {
				got <- string(d)
			}
			finished(conn)
		},
	)
	stdin := withPipedStdin(t)
	go func() {
		time.Sleep(50 * time.Millisecond)
		stdin.Write([]byte("ls\recho hel"))
		<-down
		time.Sleep(50 * time.Millisecond)
		stdin.Write([]byte("lo\r"))
		time.Sleep(50 * time.Millisecond)
		close(typedWhileDown)
	}()
	var err error
	out := captureStdout(t, func() { err = runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-got:
		if line != "echo hello" {
			t.Fatalf("the new shell got %q, want the unsent line without Enter", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the kept line never reached the new shell")
	}
	if strings.Contains(out, "econnecting") || strings.Contains(out, "Connecting to") || strings.Contains(out, "✓") {
		t.Fatalf("a quick reconnect shows nothing, got %q", out)
	}
	if !strings.Contains(out, "\r\x1b[2Knew$ ") {
		t.Fatalf("the new prompt must be drawn over the old line, got %q", out)
	}
}

// A second Ctrl+C while the first is still closing the connection ends the process at once. It used to call
// term.Restore with no state, which panics, in raw mode: the terminal stayed raw and the stack trace was unreadable.
func TestSecondLeaveEndsThroughTheTerminalGuardWithoutPanicking(t *testing.T) {
	withPipedStdin(t)
	keys := newShellKeys(os.Stdin)
	exits := make(chan int, 2)
	keys.forceExit = func(code int) { exits <- code }
	keys.mu.Lock()
	keys.leave(os.Stdin)
	keys.leave(os.Stdin)
	keys.mu.Unlock()
	select {
	case code := <-exits:
		if code != 130 || len(exits) != 0 {
			t.Fatalf("exit code %d, want one exit with 130", code)
		}
	default:
		t.Fatal("the second leave must end the process")
	}
}

func TestSecondLeaveWithoutAGuardStillEnds(t *testing.T) {
	withPipedStdin(t)
	exited := recordExit(t)
	keys := newShellKeys(os.Stdin)
	keys.mu.Lock()
	keys.leave(os.Stdin)
	keys.leave(os.Stdin)
	keys.mu.Unlock()
	if got := atomic.LoadInt32(exited); got != 130 {
		t.Fatalf("exit code = %d, want 130", got)
	}
}
