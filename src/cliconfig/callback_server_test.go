package cliconfig

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func request(s *callbackServer, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.handle(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestCallbackServerHandsOverTheCodeAndShowsTheResultOnceFinished(t *testing.T) {
	s := newCallbackServer()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request(s, http.MethodGet, "/?code=abc") }()

	code, err := s.waitForCode(time.Second)
	if err != nil || code != "abc" {
		t.Fatalf("code = %q, err = %v, want abc", code, err)
	}
	select {
	case <-done:
		t.Fatal("the page must wait until the login has ended")
	case <-time.After(50 * time.Millisecond):
	}
	s.finish(nil)
	rec := <-done
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the result page must not be cached")
	}
}

func TestCallbackServerShowsAFailureOfTheLogin(t *testing.T) {
	s := newCallbackServer()
	done := make(chan string, 1)
	go func() { done <- request(s, http.MethodGet, "/?code=abc").Body.String() }()
	if _, err := s.waitForCode(time.Second); err != nil {
		t.Fatal(err)
	}
	s.finish(errors.New("token exchange exploded"))
	if page := <-done; !strings.Contains(page, "token exchange exploded") {
		t.Errorf("the page must tell why the login failed, got %q", page)
	}
}

func TestCallbackServerReportsADeniedAuthorization(t *testing.T) {
	s := newCallbackServer()
	rec := request(s, http.MethodGet, "/?error=access_denied")
	if rec.Code != http.StatusOK {
		t.Errorf("the denial page status = %d", rec.Code)
	}
	_, err := s.waitForCode(time.Second)
	if err == nil || !strings.Contains(err.Error(), "authorization denied: access_denied") {
		t.Fatalf("err = %v, want the denial", err)
	}
}

func TestCallbackServerIgnoresEverythingButTheRedirect(t *testing.T) {
	s := newCallbackServer()
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "/favicon.ico"},
		{http.MethodGet, "/"},
		{http.MethodGet, "/?theme=dark"},
		{http.MethodPost, "/?code=abc"},
		{http.MethodGet, "/other?code=abc"},
	} {
		if rec := request(s, tc.method, tc.target); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s answered %d, want 404", tc.method, tc.target, rec.Code)
		}
	}
	if _, err := s.waitForCode(20 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("nothing counted, so the login must time out, got %v", err)
	}
}

func TestCallbackServerKeepsTheFirstResultAndNeverBlocks(t *testing.T) {
	s := newCallbackServer()
	for i := 0; i < 5; i++ {
		s.sendCode("first")
	}
	if code, err := s.waitForCode(time.Second); err != nil || code != "first" {
		t.Fatalf("code = %q, err = %v", code, err)
	}

	s = newCallbackServer()
	for i := 0; i < 5; i++ {
		s.sendErr(errors.New("first"))
	}
	if _, err := s.waitForCode(time.Second); err == nil || err.Error() != "first" {
		t.Fatalf("err = %v, want the first error", err)
	}
}

func TestCallbackServerFinishKeepsTheFirstResult(t *testing.T) {
	s := newCallbackServer()
	first := errors.New("first")
	s.finish(first)
	s.finish(nil)
	if s.finishErr != first {
		t.Fatalf("finishErr = %v, want the first result", s.finishErr)
	}
}

func TestCallbackServerServesAndShutsDown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := newCallbackServer()
	s.serve(listener)
	resp, err := http.Get("http://" + listener.Addr().String() + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
	s.shutdown()
	if _, err := http.Get("http://" + listener.Addr().String() + "/"); err == nil {
		t.Error("the server must be down after shutdown")
	}
}
