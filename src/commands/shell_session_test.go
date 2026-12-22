package commands

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const testSession = "0123456789abcdef0123456789abcdef"
const otherSession = "ffffffffffffffffffffffffffffffff"

func announce(conn *websocket.Conn, session, kind string, offset, input int) {
	conn.WriteMessage(websocket.BinaryMessage, fmt.Appendf(nil, "\x1b]7717;%s;%s;%d;%d\x07", session, kind, offset, input))
}

type sessionServer struct {
	*httptest.Server
	queries chan string
}

func newSessionServer(t *testing.T, scripts ...func(conn *websocket.Conn)) *sessionServer {
	t.Helper()
	s := &sessionServer{queries: make(chan string, 16)}
	n := make(chan int, 1)
	n <- 0
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := <-n
		n <- i + 1
		s.queries <- r.URL.RawQuery
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if i < len(scripts) {
			scripts[i](conn)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *sessionServer) url() string { return "ws" + strings.TrimPrefix(s.URL, "http") + "/shell" }

func readUntil(conn *websocket.Conn, want string) string {
	var got []byte
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for len(got) < len(want) {
		_, d, err := conn.ReadMessage()
		if err != nil {
			break
		}
		got = append(got, d...)
	}
	return string(got)
}

func quickReconnects(t *testing.T) {
	fastShellTimes(t)
	shellQuietReconnect = time.Minute
	oldSettle, oldSilent := shellSettle, shellSilentReady
	shellSettle, shellSilentReady = 20*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { shellSettle, shellSilentReady = oldSettle, oldSilent })
}

// The same shell is resumed: nothing is shown or reset, what did not arrive of the input is sent again, and
// what was typed meanwhile, Enter included, follows.
func TestShellResumesTheSameSession(t *testing.T) {
	quickReconnects(t)
	down, typed := make(chan struct{}), make(chan struct{})
	got := make(chan string, 1)
	s := newSessionServer(t,
		func(conn *websocket.Conn) {
			announce(conn, testSession, "new", 0, 0)
			conn.WriteMessage(websocket.BinaryMessage, []byte("\x1b[?1049hHTOP"))
			readUntil(conn, "abcd")
			dropped(conn)
			close(down)
		},
		func(conn *websocket.Conn) {
			<-typed
			conn.WriteMessage(websocket.TextMessage, []byte("Connecting to serverlet web..."))
			conn.WriteMessage(websocket.TextMessage, []byte("✓ Connected to serverlet shell"))
			announce(conn, testSession, "resumed", 12, 2) // only "ab" arrived
			got <- readUntil(conn, "cdef\r")
			conn.WriteMessage(websocket.BinaryMessage, []byte("MORE\x1b[?1049l"))
			finished(conn)
		},
	)
	stdin := withPipedStdin(t)
	go func() {
		time.Sleep(60 * time.Millisecond)
		stdin.Write([]byte("abcd"))
		<-down
		time.Sleep(30 * time.Millisecond)
		stdin.Write([]byte("ef\r"))
		time.Sleep(30 * time.Millisecond)
		close(typed)
	}()
	var err error
	out := captureStdout(t, func() { err = runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) })
	if err != nil {
		t.Fatal(err)
	}
	if line := <-got; line != "cdef\r" {
		t.Fatalf("the resumed shell got %q", line)
	}
	if !strings.Contains(out, "\x1b[?1049hHTOPMORE") || strings.Contains(out, "econnecting") || strings.Contains(out, "Connect") {
		t.Fatalf("a resume must look like nothing happened, got %q", out)
	}
	first, second := <-s.queries, <-s.queries
	if first != "session=new" || second != "offset=12&redraw=1&session="+testSession {
		t.Fatalf("queries %q, %q", first, second)
	}
}

// When the shell is gone, that is said, and the new one gets the unsent line without Enter.
func TestShellStartsANewSessionWhenTheOldOneIsGone(t *testing.T) {
	quickReconnects(t)
	got := make(chan string, 1)
	s := newSessionServer(t,
		func(conn *websocket.Conn) {
			announce(conn, testSession, "new", 0, 0)
			conn.WriteMessage(websocket.BinaryMessage, []byte("$ "))
			readUntil(conn, "make")
			dropped(conn)
		},
		func(conn *websocket.Conn) {
			announce(conn, otherSession, "new", 0, 0)
			conn.WriteMessage(websocket.BinaryMessage, []byte("new$ "))
			got <- readUntil(conn, "make")
			finished(conn)
		},
	)
	stdin := withPipedStdin(t)
	go func() { time.Sleep(60 * time.Millisecond); stdin.Write([]byte("make")) }()
	var err error
	out := captureStdout(t, func() { err = runShellSession(s.url(), "tok", newShellKeys(os.Stdin)) })
	if err != nil {
		t.Fatal(err)
	}
	if line := <-got; line != "make" {
		t.Fatalf("the new shell got %q", line)
	}
	if strings.Count(out, "Reconnecting") != 1 || strings.Index(out, "Reconnecting") > strings.Index(out, "new$") {
		t.Fatalf("out = %q", out)
	}
}

func TestShellCreatedDetachedIsLeftRunning(t *testing.T) {
	closed := make(chan int, 1)
	s := newSessionServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("Connecting to serverlet web..."))
		conn.WriteMessage(websocket.TextMessage, []byte("✓ Connected to serverlet shell"))
		announce(conn, testSession, "new", 0, 0)
		conn.WriteMessage(websocket.BinaryMessage, []byte("$ "))
		_, _, err := conn.ReadMessage()
		if e, ok := err.(*websocket.CloseError); ok {
			closed <- e.Code
		}
	})
	session, err := createDetachedShell(s.url(), "tok")
	if err != nil || session != testSession {
		t.Fatalf("session %q, %v", session, err)
	}
	if code := <-closed; code != websocket.CloseGoingAway {
		t.Fatalf("closed with %d: that would end the shell", code)
	}
}

func TestAttachJoinsThatShellOrFails(t *testing.T) {
	quickReconnects(t)
	s := newSessionServer(t, func(conn *websocket.Conn) {
		announce(conn, testSession, "resumed", 0, 7)
		conn.WriteMessage(websocket.BinaryMessage, []byte("where you left it$ "))
		finished(conn)
	})
	withPipedStdin(t)
	var err error
	out := captureStdout(t, func() {
		err = runShellWith(s.url(), "tok", newShellKeys(os.Stdin), &shellState{attach: true, session: testSession})
	})
	if err != nil || !strings.Contains(out, "where you left it") {
		t.Fatalf("err %v, out %q", err, out)
	}
	if q := <-s.queries; q != "redraw=1&session="+testSession {
		t.Fatalf("query %q", q)
	}

	gone := newSessionServer(t, func(conn *websocket.Conn) {
		announce(conn, otherSession, "new", 0, 0)
		conn.ReadMessage()
	})
	withPipedStdin(t)
	captureStdout(t, func() {
		err = runShellWith(gone.url(), "tok", newShellKeys(os.Stdin), &shellState{attach: true, session: testSession})
	})
	if err != errShellGone {
		t.Fatalf("err = %v, want that the shell has ended", err)
	}
}

func TestShellIds(t *testing.T) {
	const server = "01a20e5c-18ad-7531-b5c0-c56691c8b498"
	target := shellTarget{kind: "serverlet", resource: server, instance: server}
	got, session, err := parseShellId("serverlet", target.shellId(testSession))
	if err != nil || got != target || session != testSession {
		t.Fatalf("%+v %q %v", got, session, err)
	}
	for _, bad := range []string{"", testSession, server, "x." + testSession, server + ".nope"} {
		if _, _, err := parseShellId("serverlet", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A shell that cannot be joined says why: Cloud's message is held back while dialing, not lost.
func TestShellAttachThatCannotConnectSaysWhy(t *testing.T) {
	quickReconnects(t)
	refuse := func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("✗ Error: Server is not connected to Futrou Cloud\r\n"))
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4000, "remote unavailable"), time.Now().Add(time.Second))
		time.Sleep(50 * time.Millisecond)
	}
	withPipedStdin(t)
	s := newSessionServer(t, refuse, refuse, refuse, refuse, refuse, refuse)
	var err error
	out := captureStdout(t, func() {
		err = runShellWith(s.url(), "tok", newShellKeys(os.Stdin), &shellState{attach: true, session: testSession})
	})
	if err == nil || !strings.Contains(out, "Server is not connected") {
		t.Fatalf("err %v, output %q", err, out)
	}
}

// detachedRoute makes the shell of path start a session and print its first output, as a node with sessions does.
func detachedRoute(ts *testServer, path string, queries chan<- string) {
	ts.on("GET", path, func(w http.ResponseWriter, r *http.Request) {
		if queries != nil {
			queries <- r.URL.RawQuery
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		announce(conn, testSession, "new", 0, 0)
		conn.WriteMessage(websocket.BinaryMessage, []byte("$ "))
		readUntil(conn, "x")
	})
}

// Both kinds of shell start a detached session and print the ID to attach with, as text or as JSON.
func TestShellDetachedPrintsTheShellID(t *testing.T) {
	for _, tc := range []struct{ kind, id, path string }{
		{"serverlet", execServerletID, "/v2/serverlets/" + execServerletID + "/shell"},
		{"server", execServerID, "/v2/servers/" + execServerID + "/shell"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ts := newTestServer(t)
			detachedRoute(ts, tc.path, nil)
			out, err := runArgs(t, ts, tc.kind, "shell", tc.id, "--detached")
			assertNoError(t, err)
			assertContains(t, out, "shellId: "+tc.id+"."+testSession)
			assertContains(t, out, "Attach with: futrou "+tc.kind+" shell --attach "+tc.id+"."+testSession)

			out, err = runArgs(t, ts, "--log-format", "json", tc.kind, "shell", tc.id, "--detached")
			assertNoError(t, err)
			assertContains(t, out, "shellId") // the JSON mode prints it as a log entry
			assertContains(t, out, tc.id+"."+testSession)
		})
	}
}

func TestShellRefusesDetachedAndAttachTogether(t *testing.T) {
	ts := newTestServer(t) // nothing is mocked: no request may be made
	_, err := runArgs(t, ts, "serverlet", "shell", execServerletID, "--detached", "--attach", execServerletID+"."+testSession)
	assertError(t, err)
	assertContains(t, err.Error(), "not both")
}

func TestShellAttachNeedsAShellID(t *testing.T) {
	for _, id := range []string{"web", "not-a-uuid." + testSession, execServerletID, execServerletID + ".short", execServerletID + "." + testSession + ".extra.more"} {
		ts := newTestServer(t)
		_, err := runArgs(t, ts, "serverlet", "shell", "--attach", id)
		assertError(t, err)
		assertContains(t, err.Error(), "shell ID")
	}
}

// --attach needs no name: the ID says which serverlet and instance, and it reaches the shell (which needs a terminal here).
func TestShellAttachGoesStraightToTheSession(t *testing.T) {
	ts := newTestServer(t) // the serverlet is not looked up
	_, err := runArgs(t, ts, "serverlet", "shell", "--attach", execServerletID+"."+testSession)
	assertError(t, err)
	assertContains(t, err.Error(), "terminal")
}

func TestShellDetachedFailsWhenTheNodeHasNoSessions(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets/"+execServerletID+"/shell", func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		conn.WriteMessage(websocket.BinaryMessage, []byte("$ ")) // output without announcing a session
		readUntil(conn, "x")
	})
	_, err := runArgs(t, ts, "serverlet", "shell", execServerletID, "--detached")
	assertError(t, err)
	assertContains(t, err.Error(), "detached")
}
