package commands

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// readExec plays the shell's part up to the command: it answers the CLI's "are you there", reads the command line
// and reports its start. The result is the exit marker the command line asks for, followed by ":$?"; the command
// line itself is kept in lastExecLine.
func readExec(conn *websocket.Conn) ([]byte, error) {
	_, probe, err := conn.ReadMessage()
	if err != nil {
		return nil, err
	}
	conn.WriteMessage(websocket.TextMessage, []byte(marker(string(probe), "READY_")+"\r\n"))
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		line := string(payload)
		if !strings.Contains(line, "EXIT_") {
			continue // the "are you there" again
		}
		lastExecLine.Store(line)
		conn.WriteMessage(websocket.TextMessage, []byte("/ # "+line+marker(line, "BEGIN_")+"\r\n"))
		return []byte(marker(line, "EXIT_") + ":$?"), nil
	}
}

var lastExecLine atomic.Value

// marker is the marker of a kind that a line typed into the shell asks it to print.
func marker(line, kind string) string {
	rest := line[strings.Index(line, "__FUTROU_ "+kind)+len("__FUTROU_ "):]
	return "__FUTROU_" + rest[:strings.Index(rest[len(kind):], "__")+len(kind)+2]
}

// Input sent before the shell reads is lost, so the CLI asks again until it answers, sends the command once, and
// prints only what the command wrote.
func TestExecWaitsForTheShellAndPrintsOnlyTheCommandsOutput(t *testing.T) {
	var commands atomic.Int32
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("/ # \x1b[6n"))
		conn.ReadMessage() // lost
		payload, err := readExec(conn)
		if err != nil {
			return
		}
		commands.Add(1)
		exit := strings.TrimSuffix(string(payload), ":$?")
		conn.WriteMessage(websocket.TextMessage, []byte("hi\r\n"+exit+":0\r\n/ # "))
	})
	var code int
	var err error
	out := captureStdout(t, func() { code, err = runExec(server.wsURL(), "tok", "echo hi # it's") })
	if err != nil || code != 0 || out != "hi\n/ # " && out != "hi\n" || commands.Load() != 1 {
		t.Fatalf("out = %q, code = %d, err = %v, commands = %d", out, code, err, commands.Load())
	}
	line := lastExecLine.Load().(string)
	if !strings.Contains(line, `( command eval 'echo hi # it'\''s' )`) || strings.Count(line, "\n") != 1 {
		t.Errorf("command line = %q", line)
	}
}

// What the shell said before it refused is not lost.
func TestExecShowsWhatTheShellSaidWhenItNeverStarted(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("serverlet is not running\r\n"))
		conn.ReadMessage()
	})
	_, err := runExec(server.wsURL(), "tok", "true")
	if err == nil || !strings.Contains(err.Error(), "serverlet is not running") {
		t.Fatalf("err = %v", err)
	}
}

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
		"trailing text after the sentinel": {func(s string) []string { return []string{"out\r\n" + s + ":1\r\nprompt$ "} }, 1, "out\n"},
	} {
		t.Run(name, func(t *testing.T) {
			server := newShellServer(t, func(conn *websocket.Conn) {
				payload, err := readExec(conn)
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

// The command goes to the shell as one line, run by eval in a subshell: nothing it ends with (a comment, `&`, `\`,
// `exit`, a syntax error) can swallow the exit marker.
func TestRunExecWrapsTheCommandSoNothingSwallowsTheExitMarker(t *testing.T) {
	for _, command := range []string{"echo hi # a comment", "sleep 1 &", "echo 'a;b'", "ls \\", "exit 3", "if true; then echo x; fi"} {
		server := newShellServer(t, func(conn *websocket.Conn) { readExec(conn) })
		captureStdout(t, func() { runExec(server.wsURL(), "tok", command) })
		line := lastExecLine.Load().(string)
		if !strings.Contains(line, "; ( command eval "+shellQuote(command)+" ); printf ") || !strings.HasSuffix(line, " $?\n") {
			t.Fatalf("%q: command line = %q", command, line)
		}
	}
}

// Output without a final newline shares its line with the sentinel; it must not be lost.
func TestRunExecKeepsOutputThatHasNoNewline(t *testing.T) {
	for name, tc := range map[string]struct {
		messages func(sentinel string) []string
		want     string
	}{
		"printf abc":          {func(s string) []string { return []string{"abc" + s + ":0\r\n"} }, "abc"},
		"split in two frames": {func(s string) []string { return []string{"ab", "c" + s[:6], s[6:] + ":0\r\n"} }, "abc"},
		"after full lines":    {func(s string) []string { return []string{"one\r\ntwo" + s + ":4\r\n"} }, "one\ntwo"},
	} {
		t.Run(name, func(t *testing.T) {
			server := newShellServer(t, func(conn *websocket.Conn) {
				payload, _ := readExec(conn)
				sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
				sentinel = sentinel[:strings.Index(sentinel, ":")]
				for _, m := range tc.messages(sentinel) {
					conn.WriteMessage(websocket.TextMessage, []byte(m))
				}
			})
			var code int
			out := captureStdout(t, func() { code, _ = runExec(server.wsURL(), "tok", "printf") })
			if out != tc.want {
				t.Fatalf("output = %q, want %q", out, tc.want)
			}
			if strings.Contains(out, "__FUTROU_EXIT_") {
				t.Fatalf("the sentinel must never be shown: %q", out)
			}
			_ = code
		})
	}
}

func TestRunExecTimeoutEndsACommandThatDoesNotFinish(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.ReadMessage()
		time.Sleep(3 * time.Second) // never prints the sentinel
	})
	start := time.Now()
	var err error
	captureStdout(t, func() { _, err = runExecTimeout(server.wsURL(), "tok", "sleep 100", 200*time.Millisecond) })
	if !errors.Is(err, errExecTimeout) {
		t.Fatalf("error = %v, want errExecTimeout", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("the timeout took %s", took)
	}
}

func TestRunExecTimeoutLeavesAFastCommandAlone(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		payload, _ := readExec(conn)
		sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
		sentinel = sentinel[:strings.Index(sentinel, ":")]
		conn.WriteMessage(websocket.TextMessage, []byte("ok\r\n"+sentinel+":7\r\n"))
	})
	var code int
	var err error
	out := captureStdout(t, func() { code, err = runExecTimeout(server.wsURL(), "tok", "true", time.Minute) })
	if err != nil || code != 7 || out != "ok\n" {
		t.Fatalf("code = %d, err = %v, out = %q", code, err, out)
	}
}

func TestRunExecFailsWhenTheConnectionDropsBeforeTheExitCode(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		readExec(conn)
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
		payload, _ := readExec(conn)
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

// runExec runs command without a time limit.
func runExec(wsURL, token, command string) (int, error) {
	return runExecTimeout(wsURL, token, command, 0)
}

// parseSentinelLine is splitSentinelLine without what comes before the sentinel.
func parseSentinelLine(line, sentinel string) (int, bool) {
	_, code, ok := splitSentinelLine(line, sentinel)
	return code, ok
}

const execServerletID = "00000000-0000-4000-8000-100000000001"
const execServerID = "00000000-0000-4000-8000-600000000001"

// recordExit replaces the end of the process by a record of its exit code (-1 while it did not end).
func recordExit(t *testing.T) *int32 {
	t.Helper()
	code := int32(-1)
	old := exitNow
	exitNow = func(c int) { atomic.StoreInt32(&code, int32(c)) }
	t.Cleanup(func() { exitNow = old })
	return &code
}

// execRoute makes the shell of path answer a command with output and the exit code; a negative code never answers.
func execRoute(ts *testServer, path, output string, code int) {
	ts.on("GET", path, func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		payload, err := readExec(conn)
		if err != nil {
			return
		}
		if code < 0 {
			time.Sleep(3 * time.Second)
			return
		}
		sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
		sentinel = sentinel[:strings.Index(sentinel, ":")]
		conn.WriteMessage(websocket.TextMessage, []byte(output+"\r\n"+sentinel+":"+strconv.Itoa(code)+"\r\n"))
	})
}

func TestExecCommandsEndWithTheExitCodeOfTheCommand(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		path string
	}{
		{"serverlet", []string{"serverlet", "exec", execServerletID, "--", "sh", "-c", "exit 3"}, "/v2/serverlets/" + execServerletID + "/shell"},
		{"server", []string{"server", "exec", execServerID, "--", "sh", "-c", "exit 3"}, "/v2/servers/" + execServerID + "/shell"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestServer(t)
			execRoute(ts, tc.path, "bye", 3)
			exited := recordExit(t)
			out, err := runArgs(t, ts, tc.args...)
			assertNoError(t, err)
			assertContains(t, out, "bye")
			if got := atomic.LoadInt32(exited); got != 3 {
				t.Fatalf("exit code = %d, want 3", got)
			}
		})
	}
}

func TestExecCommandsEndWith124WhenTheTimeoutPasses(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		path string
	}{
		{"serverlet", []string{"serverlet", "exec", "--timeout", "200ms", execServerletID, "--", "sleep", "100"}, "/v2/serverlets/" + execServerletID + "/shell"},
		{"server", []string{"server", "exec", "--timeout", "200ms", execServerID, "--", "sleep", "100"}, "/v2/servers/" + execServerID + "/shell"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := newTestServer(t)
			execRoute(ts, tc.path, "", -1)
			exited := recordExit(t)
			start := time.Now()
			_, err := runArgs(t, ts, tc.args...)
			assertNoError(t, err)
			if got := atomic.LoadInt32(exited); got != execTimeoutCode {
				t.Fatalf("exit code = %d, want %d", got, execTimeoutCode)
			}
			if time.Since(start) > 2500*time.Millisecond {
				t.Fatalf("the timeout took %s", time.Since(start))
			}
		})
	}
}

func TestExecCommandsRefuseWrongArgumentsBeforeAnyRequest(t *testing.T) {
	for name, args := range map[string][]string{
		"serverlet without a name":          {"serverlet", "exec"},
		"serverlet without a command":       {"serverlet", "exec", execServerletID},
		"serverlet with an empty command":   {"serverlet", "exec", execServerletID, "--", " "},
		"serverlet with a negative timeout": {"serverlet", "exec", "--timeout", "-5s", execServerletID, "--", "ls"},
		"server without a name":             {"server", "exec"},
		"server without a command":          {"server", "exec", execServerID},
		"server with a negative timeout":    {"server", "exec", "--timeout", "-5s", execServerID, "--", "ls"},
	} {
		t.Run(name, func(t *testing.T) {
			ts := newTestServer(t) // any request fails the test: nothing is mocked
			exited := recordExit(t)
			_, err := runArgs(t, ts, args...)
			assertError(t, err)
			if atomic.LoadInt32(exited) != -1 {
				t.Fatal("a command that was refused must not end the process")
			}
		})
	}
}

func TestExecTimeoutOfZeroWaitsForTheCommand(t *testing.T) {
	ts := newTestServer(t)
	execRoute(ts, "/v2/serverlets/"+execServerletID+"/shell", "done", 0)
	exited := recordExit(t)
	out, err := runArgs(t, ts, "serverlet", "exec", execServerletID, "--", "true")
	assertNoError(t, err)
	assertContains(t, out, "done")
	if got := atomic.LoadInt32(exited); got != 0 {
		t.Fatalf("exit code = %d, want 0", got)
	}
}

func TestFinishExecReportsWhyACommandDidNotRun(t *testing.T) {
	exited := recordExit(t)
	if err := finishExec(0, errors.New("boom")); err == nil || atomic.LoadInt32(exited) != -1 {
		t.Fatalf("an error is returned and the process goes on: %v, exit %d", err, atomic.LoadInt32(exited))
	}
}

// syncBuffer is a terminal that can be written to from several goroutines, as os.Stdout can.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// execToTerminal makes exec believe it prints to a terminal and returns what it writes there.
func execToTerminal(t *testing.T) *syncBuffer {
	t.Helper()
	out := &syncBuffer{}
	old := execTerminal
	execTerminal = func() (io.Writer, func()) { return out, func() {} }
	t.Cleanup(func() { execTerminal = old })
	return out
}

// htopScreen is what a full-screen program prints first: the alternate screen, mouse reports, a hidden cursor.
const htopScreen = "\x1b[?1049h\x1b[?1000h\x1b[?1006h\x1b[?25l\x1b[?2004h"

// A command that switches the terminal's modes (htop, less, vim) must not leave them on, whichever way exec ends.
func TestExecUndoesWhatTheCommandSwitchedOnInTheTerminal(t *testing.T) {
	undo := []string{"\x1b[?1049l", "\x1b[?1000l", "\x1b[?1006l", "\x1b[?25h", "\x1b[?2004l"}
	for name, tc := range map[string]struct {
		serve   func(conn *websocket.Conn, sentinel string)
		timeout time.Duration
		wantErr bool
	}{
		"the command finishes": {func(c *websocket.Conn, s string) {
			c.WriteMessage(websocket.TextMessage, []byte(htopScreen+"screen\r\n"+s+":0\r\n"))
		}, 0, false},
		"the command fails": {func(c *websocket.Conn, s string) {
			c.WriteMessage(websocket.TextMessage, []byte(htopScreen+"boom\r\n"+s+":1\r\n"))
		}, 0, false},
		"the timeout passes": {func(c *websocket.Conn, s string) {
			c.WriteMessage(websocket.TextMessage, []byte(htopScreen))
			time.Sleep(time.Second)
		}, 100 * time.Millisecond, true},
		"the connection drops": {func(c *websocket.Conn, s string) {
			c.WriteMessage(websocket.TextMessage, []byte(htopScreen))
			c.UnderlyingConn().Close()
		}, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			terminal := execToTerminal(t)
			server := newShellServer(t, func(conn *websocket.Conn) {
				payload, err := readExec(conn)
				if err != nil {
					return
				}
				sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
				tc.serve(conn, sentinel[:strings.Index(sentinel, ":")])
			})
			var err error
			captureStdout(t, func() { _, err = runExecTimeout(server.wsURL(), "tok", "htop", tc.timeout) })
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error: %v", err, tc.wantErr)
			}
			for _, want := range undo {
				if !strings.Contains(terminal.String(), want) {
					t.Errorf("the terminal was not given %q: %q", want, terminal.String())
				}
			}
		})
	}
}

// Piped to a file or another program, exec prints exactly what the command printed: no sequences of its own.
func TestExecWritesNoTerminalSequencesWhenItDoesNotPrintToATerminal(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		payload, _ := readExec(conn)
		sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
		sentinel = sentinel[:strings.Index(sentinel, ":")]
		conn.WriteMessage(websocket.TextMessage, []byte("hello\r\n"+sentinel+":0\r\n"))
	})
	var out string
	out = captureStdout(t, func() { runExecTimeout(server.wsURL(), "tok", "echo hello", 0) })
	if out != "hello\n" {
		t.Fatalf("output = %q", out)
	}
}

// The shell service's greeting and the prompt come before the command starts, so they are never shown; the same
// words printed by the command are its output.
func TestRunExecShowsNothingFromBeforeTheCommandStarts(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("\x1b[33mConnecting to serverlet web...\x1b[0m\r\n\x1b[32m✓ Connected to serverlet shell\x1b[0m\r\n/ # "))
		payload, _ := readExec(conn)
		exit := strings.TrimSuffix(string(payload), ":$?")
		conn.WriteMessage(websocket.TextMessage, []byte("Connecting to the database...\r\ndone\r\n"+exit+":0\r\n"))
	})
	out := captureStdout(t, func() { runExec(server.wsURL(), "tok", "migrate") })
	if out != "Connecting to the database...\ndone\n" {
		t.Fatalf("output = %q", out)
	}
}
