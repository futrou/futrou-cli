package commands

import (
	"futrou-cli/src/apiclient"
	"futrou-cli/src/httpclient"
	"futrou-cli/src/utils"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestShellWebsocketURL(t *testing.T) {
	for name, tc := range map[string]struct {
		apiURL, path, want, wantErr string
	}{
		"https becomes wss":  {"https://api.futrou.com", "/v2/x/shell", "wss://api.futrou.com/v2/x/shell", ""},
		"http becomes ws":    {"http://localhost:4000", "/v2/x/shell", "ws://localhost:4000/v2/x/shell", ""},
		"trailing slash":     {"https://api.futrou.com/", "/v2/x/shell", "wss://api.futrou.com/v2/x/shell", ""},
		"base path is kept":  {"https://example.com/api", "/v2/x/shell", "wss://example.com/api/v2/x/shell", ""},
		"unsupported scheme": {"ftp://example.com", "/v2/x", "", "unsupported API URL scheme"},
		"no scheme":          {"example.com", "/v2/x", "", "unsupported API URL scheme"},
		"unparsable URL":     {"http://[::1", "/v2/x", "", "parsing API URL"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := shellWebsocketURL(tc.apiURL, tc.path)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestShellWebsocketURLForTargetsAnInstance(t *testing.T) {
	client := apiclient.NewApiClientWithToken("https://api.futrou.com", "token")
	if got, _ := shellWebsocketURLFor(client, "00000000-0000-4000-8000-100000000001", ""); got != "wss://api.futrou.com/v2/serverlets/00000000-0000-4000-8000-100000000001/shell" {
		t.Fatalf("url = %s", got)
	}
	if got, _ := shellWebsocketURLFor(client, "00000000-0000-4000-8000-100000000001", "i-2"); got != "wss://api.futrou.com/v2/serverlets/00000000-0000-4000-8000-100000000001/instances/i-2/shell" {
		t.Fatalf("url = %s", got)
	}
}

func TestReconnectBackoffGrowsWithEachAttempt(t *testing.T) {
	if reconnectBackoff(1) != time.Second || reconnectBackoff(3) != 3*time.Second {
		t.Fatalf("backoff = %v %v", reconnectBackoff(1), reconnectBackoff(3))
	}
}

func TestDialShellSendsTheTokenAndRetries(t *testing.T) {
	reconnectUnit = time.Millisecond
	t.Cleanup(func() { reconnectUnit = time.Second })

	server := newShellServer(t, func(conn *websocket.Conn) {})
	conn, err := dialShellWithRetry(server.wsURL(), "secret")
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if server.cookie != "authorization=secret" {
		t.Fatalf("cookie = %q", server.cookie)
	}
	if server.userAgent != httpclient.UserAgent() {
		t.Fatalf("User-Agent = %q, want %q", server.userAgent, httpclient.UserAgent())
	}

	// nothing listens: every attempt fails and the error says how often it tried
	dead := httptest.NewServer(http.NotFoundHandler())
	url := "ws" + strings.TrimPrefix(dead.URL, "http")
	dead.Close()
	_, err = dialShellWithRetry(url, "secret")
	if err == nil || !strings.Contains(err.Error(), "after 4 attempts") {
		t.Fatalf("error = %v", err)
	}

	// an endpoint that refuses the upgrade fails the same way
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 403) }))
	defer refuse.Close()
	if _, err := dialShellWithRetry("ws"+strings.TrimPrefix(refuse.URL, "http"), "x"); err == nil {
		t.Fatal("a refused upgrade must fail")
	}
}

func TestShellAndExecCommandsValidateTheirArguments(t *testing.T) {
	ts := newTestServer(t)
	for args, want := range map[string]string{
		"serverlet shell": "missing the serverlet",
		"serverlet exec":  "missing the serverlet",
		"serverlet exec 00000000-0000-4000-8000-100000000001":    "give the command",
		"serverlet exec 00000000-0000-4000-8000-100000000001 --": "give the command",
	} {
		_, err := runArgs(t, ts, strings.Fields(args)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error = %v, want %q", args, err, want)
		}
	}
	// without a terminal an interactive shell cannot start
	if err := runShell("ws://127.0.0.1:1/x", "tok", &shellState{}); err == nil || !strings.Contains(err.Error(), "interactive terminal") {
		t.Fatalf("runShell without a terminal: %v", err)
	}
}

func TestPumpShellForwardsKeystrokesAndPrintsServerOutput(t *testing.T) {
	received := make(chan []byte, 1)
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte("welcome\r\n"))
		var typed []byte
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				received <- typed
				return
			}
			typed = append(typed, data...)
		}
	})
	stdin := withPipedStdin(t)
	conn, err := dialShellWithRetry(server.wsURL(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// "~x" at the start of a line is ordinary input; "~." then disconnects
	out := captureStdout(t, func() {
		go stdin.Write([]byte("ls\r~x\r~."))
		pumpShellConn(conn, newShellKeys(os.Stdin), &utils.TermModes{}, nil, &shellState{})
	})
	if !strings.Contains(out, "welcome") {
		t.Fatalf("server output was not printed: %q", out)
	}
	if typed := string(<-received); typed != "ls\r~x\r" {
		t.Fatalf("the server received %q, want %q (the ~. escape must not be forwarded)", typed, "ls\r~x\r")
	}
}

func TestPumpShellStopsWhenTheServerCloses(t *testing.T) {
	server := newShellServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.TextMessage, []byte("bye\n"))
	})
	withPipedStdin(t)
	conn, err := dialShellWithRetry(server.wsURL(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	done := make(chan struct{})
	var out string
	go func() {
		out = captureStdout(t, func() { pumpShellConn(conn, newShellKeys(os.Stdin), &utils.TermModes{}, nil, &shellState{}) })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("pumpShell must return when the server ends the session")
	}
	if !strings.Contains(out, "bye") {
		t.Fatalf("output = %q", out)
	}
}
