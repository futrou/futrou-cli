package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// A deploy of Cloud closes open shells with 1012: the CLI holds a moment and dials again without an error
// message, and does not count it against the failed attempts.
func TestShellRedialsQuietlyWhenCloudIsRestarting(t *testing.T) {
	fastShellTimes(t)
	old := shellRestartPause
	shellRestartPause = time.Millisecond
	shellQuietReconnect = time.Minute
	t.Cleanup(func() { shellRestartPause = old })
	restart := func(conn *websocket.Conn) {
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseServiceRestart, "service restart"), time.Now().Add(time.Second))
	}
	// more quick restarts in a row than failed attempts are allowed: they are not failed attempts
	handlers := []func(*websocket.Conn){}
	for i := 0; i < shellMaxReconnects+2; i++ {
		handlers = append(handlers, restart)
	}
	handlers = append(handlers, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte("back\r\n"))
		finished(conn)
	})
	s := newReconnectServer(t, handlers...)
	out, err := runSession(t, s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "back") || strings.Contains(out, "Reconnecting") || strings.Contains(out, "\x1b[31m") || strings.Contains(out, "updated") {
		t.Fatalf("output = %q", out)
	}
	if int(s.count.Load()) != len(handlers) {
		t.Fatalf("connected %d times, want %d", s.count.Load(), len(handlers))
	}
}

// A shell that worked is not given up on after a few quick failures: the node may be away for a while.
func TestShellKeepsTryingOnceItHadAShell(t *testing.T) {
	fastShellTimes(t)
	unavailable := func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("✗ Cannot reach the server (tunnel closed during TLS handshake)\r\n"))
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4000, "remote unavailable"), time.Now().Add(time.Second))
	}
	handlers := []func(*websocket.Conn){func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("✓ Connected to serverlet shell\r\n"))
		dropped(conn)
	}}
	for i := 0; i < shellMaxReconnects+3; i++ {
		handlers = append(handlers, unavailable)
	}
	handlers = append(handlers, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte("back$ "))
		finished(conn)
	})
	s := newReconnectServer(t, handlers...)
	out, err := runSession(t, s)
	if err != nil || !strings.Contains(out, "back$") {
		t.Fatalf("err = %v, out = %q", err, out)
	}
	if strings.Count(out, "Reconnecting") != 1 || strings.Contains(out, "Cannot reach") {
		t.Fatalf("one quiet Reconnecting... for the whole outage, got %q", out)
	}
}

// A reconnect that takes longer than the quiet time says so, once.
func TestShellSaysReconnectingOnlyWhenItTakesLong(t *testing.T) {
	fastShellTimes(t)
	shellQuietReconnect = 60 * time.Millisecond
	oldSettle, oldSilent := shellSettle, shellSilentReady
	shellSettle, shellSilentReady = 10*time.Millisecond, 400*time.Millisecond
	t.Cleanup(func() { shellSettle, shellSilentReady = oldSettle, oldSilent })
	s := newReconnectServer(t,
		func(conn *websocket.Conn) {
			conn.WriteMessage(websocket.BinaryMessage, []byte("✓ Connected to serverlet shell\r\n"))
			dropped(conn)
		},
		func(conn *websocket.Conn) {
			time.Sleep(250 * time.Millisecond)
			conn.WriteMessage(websocket.BinaryMessage, []byte("back$ "))
			finished(conn)
		},
	)
	out, err := runSession(t, s)
	if err != nil || strings.Count(out, "Reconnecting") != 1 || strings.Contains(out, "\x1b[2K") {
		t.Fatalf("err = %v, out = %q", err, out)
	}
}
