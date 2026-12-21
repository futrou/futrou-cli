package commands

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestParseSentinelLine(t *testing.T) {
	for name, tc := range map[string]struct {
		line string
		code int
		ok   bool
	}{
		"exit zero":          {"__S__:0", 0, true},
		"non-zero":           {"__S__:127", 127, true},
		"after a prompt":     {"user@host:~$ __S__:2", 2, true},
		"padded":             {"__S__: 5 ", 5, true},
		"not a number":       {"__S__:abc", 0, false},
		"other line":         {"hello", 0, false},
		"the echoed command": {"echo __S__:$?", 0, false},
		"empty":              {"", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			code, ok := parseSentinelLine(tc.line, "__S__")
			if code != tc.code || ok != tc.ok {
				t.Fatalf("got %d, %v; want %d, %v", code, ok, tc.code, tc.ok)
			}
		})
	}
}

func TestRunExecReturnsTheExitCodeAndStreamsOutput(t *testing.T) {
	for name, tc := range map[string]struct {
		output   func(sentinel string) []string // websocket messages the server sends back
		wantCode int
		wantOut  string
	}{
		"success": {func(s string) []string { return []string{"hello\r\n", s + ":0\r\n"} }, 0, "hello\n"},
		"failure": {func(s string) []string { return []string{"boom\r\n", s + ":3\r\n"} }, 3, "boom\n"},
		"split across messages": {func(s string) []string {
			return []string{"par", "tial\r\nnext\r\n" + s[:8], s[8:] + ":9\r\n"}
		}, 9, "partial\nnext\n"},
		"echoed command is shown but not the sentinel result": {func(s string) []string {
			return []string{"$ ls; echo " + s + ":$?\r\n", "file\r\n", s + ":0\r\n"}
		}, 0, "$ ls; echo"},
		"trailing text after the sentinel": {func(s string) []string { return []string{s + ":1\r\nprompt$ "} }, 1, "prompt$ "},
	} {
		t.Run(name, func(t *testing.T) {
			server := newShellServer(t, func(conn *websocket.Conn) {
				_, payload, err := conn.ReadMessage()
				if err != nil {
					return
				}
				sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
				sentinel = sentinel[:strings.Index(sentinel, ":")]
				for _, message := range tc.output(sentinel) {
					conn.WriteMessage(websocket.TextMessage, []byte(message))
				}
			})
			var code int
			var err error
			out := captureStdout(t, func() { code, err = runExec(server.wsURL(), "tok", "ls -la") })
			if err != nil || code != tc.wantCode {
				t.Fatalf("code = %d, err = %v; want %d", code, err, tc.wantCode)
			}
			if !strings.Contains(out, tc.wantOut) {
				t.Fatalf("output = %q, want it to contain %q", out, tc.wantOut)
			}
			if strings.Contains(out, "__FUTROU_EXIT_") && name != "echoed command is shown but not the sentinel result" {
				t.Fatalf("the sentinel must never be shown: %q", out)
			}
		})
	}
}

func TestRunExecSendsTheCommandWithASentinel(t *testing.T) {
	got := make(chan string, 1)
	server := newShellServer(t, func(conn *websocket.Conn) {
		_, payload, _ := conn.ReadMessage()
		got <- string(payload)
	})
	captureStdout(t, func() { runExec(server.wsURL(), "tok", "echo hi") })
	payload := <-got
	if !strings.HasPrefix(payload, "echo hi; echo __FUTROU_EXIT_") || !strings.HasSuffix(payload, ":$?\n") {
		t.Fatalf("payload = %q", payload)
	}
}

func TestRunExecFailsWhenTheConnectionDropsBeforeTheExitCode(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.ReadMessage()
		conn.WriteMessage(websocket.TextMessage, []byte("partial output"))
	})
	var err error
	captureStdout(t, func() { _, err = runExec(server.wsURL(), "tok", "sleep 100") })
	if err == nil || !strings.Contains(err.Error(), "command did not complete") {
		t.Fatalf("error = %v", err)
	}
}

func TestRunExecIgnoresNonDataFrames(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		_, payload, _ := conn.ReadMessage()
		s := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
		conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second))
		conn.WriteMessage(websocket.TextMessage, []byte(s[:strings.Index(s, ":")]+":0\n"))
	})
	var code int
	var err error
	captureStdout(t, func() { code, err = runExec(server.wsURL(), "tok", "true") })
	if err != nil || code != 0 {
		t.Fatalf("code = %d, err = %v", code, err)
	}
}

func TestRunExecFailsWhenItCannotConnect(t *testing.T) {
	reconnectUnit = time.Millisecond
	t.Cleanup(func() { reconnectUnit = time.Second })
	dead := httptest.NewServer(http.NotFoundHandler())
	url := "ws" + strings.TrimPrefix(dead.URL, "http")
	dead.Close()
	if _, err := runExec(url, "tok", "ls"); err == nil || !strings.Contains(err.Error(), "could not connect") {
		t.Fatalf("error = %v", err)
	}
}

func TestExecCommandLineKeepsTheWordsTheLocalShellMade(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"ls | head"}, "ls | head"},                 // one word: a script, as written
		{[]string{"ls", "-la", "/tmp"}, "ls -la /tmp"},       // plain words stay plain
		{[]string{"bash", "-c", "a | b"}, "bash -c 'a | b'"}, // the script stays one argument
		{[]string{"echo", "it's"}, `echo 'it'\''s'`},         // a quote inside
		{[]string{"echo", "$HOME", ""}, "echo '$HOME' ''"},   // nothing is expanded remotely, empty stays
		{[]string{"journalctl", "--since", "2026-12-18 16:21"}, "journalctl --since '2026-12-18 16:21'"},
	} {
		if got := execCommandLine(tc.args); got != tc.want {
			t.Errorf("execCommandLine(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestRunExecDoesNotPrintTheShellServicesGreeting(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		_, payload, _ := conn.ReadMessage()
		sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
		sentinel = sentinel[:strings.Index(sentinel, ":")]
		for _, m := range []string{"\x1b[33mConnecting to remote shell...\x1b[0m\r\n", "\x1b[32m✓ Connected to server shell\x1b[0m\r\n", "real output\r\n", sentinel + ":0\r\n"} {
			conn.WriteMessage(websocket.TextMessage, []byte(m))
		}
	})
	out := captureStdout(t, func() { runExec(server.wsURL(), "tok", "true") })
	if out != "real output\n" {
		t.Fatalf("output = %q", out)
	}
}
