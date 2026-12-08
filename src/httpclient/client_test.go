package httpclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"futrou-cli/src/constants"
)

func TestUserAgentIsNameSlashVersion(t *testing.T) {
	name, version := constants.Name, constants.Version
	t.Cleanup(func() { constants.Name, constants.Version = name, version })
	constants.Name, constants.Version = "Futrou CLI", "2.0.18"
	if got := UserAgent(); got != "Futrou CLI/2.0.18" {
		t.Fatalf("UserAgent() = %q", got)
	}
}

// Every client of New sends the CLI's User-Agent, including one whose redirect
// policy a caller changed, and keeps a User-Agent the request sets itself.
func TestClientsSendTheCliUserAgent(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("User-Agent"))
	}))
	defer server.Close()

	for _, client := range []*http.Client{New(requestTimeoutForTests), NewTransfer()} {
		req, _ := http.NewRequest("PATCH", server.URL, strings.NewReader("{}"))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if req.Header.Get("User-Agent") != "" {
			t.Error("the caller's request must not be changed")
		}
	}
	custom, _ := http.NewRequest("GET", server.URL, nil)
	custom.Header.Set("User-Agent", "custom/1")
	resp, err := New(requestTimeoutForTests).Do(custom)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	want := []string{UserAgent(), UserAgent(), "custom/1"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("User-Agents = %q, want %q", got, want)
	}
}

// requestTimeoutForTests keeps a broken test from hanging.
const requestTimeoutForTests = 10 * time.Second

func TestTransferTransportTimeouts(t *testing.T) {
	client := NewTransfer()
	if client.Timeout != 0 {
		t.Errorf("transfer timeout = %v, want none", client.Timeout)
	}
	// a server that never answers is still given up on
	transport := client.Transport.(*userAgentTransport).base.(*fallbackTransport).fallback.(*http.Transport)
	if transport.ResponseHeaderTimeout <= 0 || transport.TLSHandshakeTimeout <= 0 || transport.DialContext == nil {
		t.Errorf("the transfer transport has no dial, TLS or response header timeout: %+v", transport)
	}
	if transport.TLSClientConfig.MinVersion != newTLSConfig().MinVersion {
		t.Errorf("TLS minimum = %x", transport.TLSClientConfig.MinVersion)
	}
}

type stubTransport struct {
	err   error
	calls int
}

func (s *stubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return &http.Response{StatusCode: 200, Body: http.NoBody, Request: req}, nil
}

func TestFallbackTransportFallsBackWhenHTTP3Fails(t *testing.T) {
	https, _ := http.NewRequest("GET", "https://api.example.com/v2", nil)
	plain, _ := http.NewRequest("GET", "http://localhost/v2", nil)

	primary, fallback := &stubTransport{err: fmt.Errorf("quic unavailable")}, &stubTransport{}
	tr := &fallbackTransport{primary: primary, fallback: fallback}
	if resp, err := tr.RoundTrip(https); err != nil || resp.StatusCode != 200 || primary.calls != 1 || fallback.calls != 1 {
		t.Fatalf("a failing HTTP/3 attempt falls back: %v, primary %d, fallback %d", err, primary.calls, fallback.calls)
	}
	primary, fallback = &stubTransport{}, &stubTransport{}
	tr = &fallbackTransport{primary: primary, fallback: fallback}
	if _, err := tr.RoundTrip(https); err != nil || fallback.calls != 0 {
		t.Fatalf("a working HTTP/3 attempt needs no fallback: %v, %d", err, fallback.calls)
	}
	primary, fallback = &stubTransport{}, &stubTransport{}
	tr = &fallbackTransport{primary: primary, fallback: fallback}
	if _, err := tr.RoundTrip(plain); err != nil || primary.calls != 0 || fallback.calls != 1 {
		t.Fatalf("plain HTTP never tries QUIC: %v, primary %d, fallback %d", err, primary.calls, fallback.calls)
	}
	failing := &fallbackTransport{primary: &stubTransport{err: fmt.Errorf("a")}, fallback: &stubTransport{err: fmt.Errorf("b")}}
	if _, err := failing.RoundTrip(https); err == nil || err.Error() != "b" {
		t.Fatalf("the fallback's error is reported: %v", err)
	}
}

// bodyTransport records the body of every request it gets.
type bodyTransport struct {
	err    error
	calls  int
	bodies []string
}

func (b *bodyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	b.calls++
	body := ""
	if req.Body != nil {
		data, _ := io.ReadAll(req.Body)
		body = string(data)
	}
	b.bodies = append(b.bodies, body)
	if b.err != nil {
		return nil, b.err
	}
	return &http.Response{StatusCode: 200, Body: http.NoBody, Request: req}, nil
}

func TestFallbackTransportNeverRepeatsAnUnsafeRequest(t *testing.T) {
	cases := map[string]struct {
		method string
		body   io.Reader
	}{
		"POST with a body":  {"POST", strings.NewReader("{}")},
		"PATCH with a body": {"PATCH", strings.NewReader("{}")},
		"POST without body": {"POST", nil},
		"PUT of a file":     {"PUT", io.NopCloser(strings.NewReader("file"))}, // no GetBody: cannot be replayed
		"POST of a pipe":    {"POST", io.NopCloser(strings.NewReader("pipe"))},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequest(tc.method, "https://api.example.com/v2/x", tc.body)
			primary, fallback := &bodyTransport{err: fmt.Errorf("quic")}, &bodyTransport{}
			tr := &fallbackTransport{primary: primary, fallback: fallback}
			if _, err := tr.RoundTrip(req); err != nil {
				t.Fatal(err)
			}
			if primary.calls != 0 || fallback.calls != 1 {
				t.Errorf("HTTP/3 was tried (%d) or the fallback not used once (%d)", primary.calls, fallback.calls)
			}
		})
	}
}

func TestFallbackTransportGivesTheFallbackAFreshBody(t *testing.T) {
	req, _ := http.NewRequest("PUT", "https://api.example.com/v2/x", strings.NewReader("whole body"))
	primary, fallback := &bodyTransport{err: fmt.Errorf("quic")}, &bodyTransport{}
	tr := &fallbackTransport{primary: primary, fallback: fallback}
	if _, err := tr.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if primary.calls != 1 || fallback.calls != 1 {
		t.Fatalf("calls: primary %d, fallback %d", primary.calls, fallback.calls)
	}
	if primary.bodies[0] != "whole body" || fallback.bodies[0] != "whole body" {
		t.Errorf("bodies: primary %q, fallback %q; the fallback must get the whole body again", primary.bodies[0], fallback.bodies[0])
	}
}

func TestFallbackTransportRemembersAHostWithoutQUIC(t *testing.T) {
	primary, fallback := &bodyTransport{err: fmt.Errorf("quic")}, &bodyTransport{}
	tr := &fallbackTransport{primary: primary, fallback: fallback}
	for i := 0; i < 3; i++ {
		req, _ := http.NewRequest("GET", "https://api.example.com/v2/x", nil)
		if _, err := tr.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
	}
	if primary.calls != 1 || fallback.calls != 3 {
		t.Errorf("primary %d (want 1), fallback %d (want 3): a host QUIC failed for goes straight to TCP", primary.calls, fallback.calls)
	}
	other, _ := http.NewRequest("GET", "https://other.example.com/v2/x", nil)
	if _, err := tr.RoundTrip(other); err != nil || primary.calls != 2 {
		t.Errorf("another host still tries QUIC: %v, primary %d", err, primary.calls)
	}
}

func TestFallbackTransportKeepsQUICAfterACancelledRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.example.com/v2", nil)
	primary, fallback := &stubTransport{err: context.Canceled}, &stubTransport{}
	tr := &fallbackTransport{primary: primary, fallback: fallback}
	if _, err := tr.RoundTrip(req); err == nil || fallback.calls != 0 {
		t.Fatalf("a cancelled request is not retried: %v, fallback %d", err, fallback.calls)
	}
	if _, failed := tr.noQUIC.Load("api.example.com"); failed {
		t.Error("a cancelled request must not disable QUIC for the host")
	}
}

func TestFallbackTransportDoesNotChangeTheCallersRequest(t *testing.T) {
	req, _ := http.NewRequest("PUT", "https://api.example.com/v2/x", strings.NewReader("body"))
	original := req.Body
	tr := &fallbackTransport{primary: &bodyTransport{err: fmt.Errorf("quic")}, fallback: &bodyTransport{}}
	if _, err := tr.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if req.Body != original {
		t.Error("RoundTrip replaced req.Body")
	}
}
