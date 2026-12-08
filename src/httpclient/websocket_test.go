package httpclient

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestDialWebSocketSendsTheCliUserAgent(t *testing.T) {
	var agent, cookie string
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent, cookie = r.Header.Get("User-Agent"), r.Header.Get("Cookie")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			conn.Close()
		}
	}))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")

	header := http.Header{"Cookie": {"authorization=t"}}
	conn, _, err := DialWebSocket(url, header)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if agent != UserAgent() || cookie != "authorization=t" {
		t.Fatalf("User-Agent = %q, Cookie = %q", agent, cookie)
	}
	if header.Get("User-Agent") != "" {
		t.Error("the caller's header must not be changed")
	}

	if conn, _, err = DialWebSocket(url, nil); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if agent != UserAgent() {
		t.Fatalf("without a header: User-Agent = %q", agent)
	}

	if conn, _, err = DialWebSocket(url, http.Header{"User-Agent": {"custom/1"}}); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if agent != "custom/1" {
		t.Fatalf("an explicit User-Agent was replaced: %q", agent)
	}
}

func TestDialWebSocketReportsARefusedUpgrade(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusForbidden) }))
	defer server.Close()
	_, resp, err := DialWebSocket("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("err = %v, resp = %v", err, resp)
	}
}
