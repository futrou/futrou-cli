package cliconfig

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
)

// callbackPageWait is how long the browser's request waits for the login to end
// before it shows a page without a result.
const callbackPageWait = 30 * time.Second

// callbackServer is the local web server the browser is sent back to after the
// user has logged in. It hands the authorization code (or an error) to the login
// and shows the browser a page once the login has ended.
type callbackServer struct {
	srv        *http.Server
	codeCh     chan string
	errCh      chan error
	finished   chan struct{}
	finishOnce sync.Once
	finishErr  error
}

func newCallbackServer() *callbackServer {
	s := &callbackServer{
		codeCh:   make(chan string, 1),
		errCh:    make(chan error, 1),
		finished: make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handle)
	s.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return s
}

// serve starts answering on listener in the background.
func (s *callbackServer) serve(listener net.Listener) { go s.srv.Serve(listener) }

// shutdown stops the server, closing connections that do not end in time.
func (s *callbackServer) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if s.srv.Shutdown(ctx) != nil {
		s.srv.Close()
	}
}

// sendCode delivers the first result and drops later ones, so a repeat request
// (the browser also asks for /favicon.ico) can never block a handler.
func (s *callbackServer) sendCode(code string) {
	select {
	case s.codeCh <- code:
	default:
	}
}

func (s *callbackServer) sendErr(err error) {
	select {
	case s.errCh <- err:
	default:
	}
}

// finish records how the login ended (token exchanged or failed). The page the
// browser shows is written only then, so it tells the truth about the result.
func (s *callbackServer) finish(err error) {
	s.finishOnce.Do(func() {
		s.finishErr = err
		close(s.finished)
	})
}

// waitForCode returns the authorization code the browser brought, the error it
// reported, or a timeout error.
func (s *callbackServer) waitForCode(timeout time.Duration) (string, error) {
	select {
	case code := <-s.codeCh:
		return code, nil
	case err := <-s.errCh:
		return "", err
	case <-time.After(timeout):
		return "", fmt.Errorf("login timed out")
	}
}

func writeCallbackPage(w http.ResponseWriter, failure error, theme string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, renderCallbackPage(failure, theme))
}

func (s *callbackServer) handle(w http.ResponseWriter, r *http.Request) {
	// only the redirect itself counts: anything else (favicon, probes,
	// requests without a result) is ignored and never ends the login
	if r.Method != http.MethodGet || r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	code := r.URL.Query().Get("code")
	errParam := r.URL.Query().Get("error")
	theme := r.URL.Query().Get("theme")
	switch {
	case errParam != "":
		s.sendErr(fmt.Errorf("authorization denied: %s", errParam))
		writeCallbackPage(w, fmt.Errorf("authorization denied (%s)", errParam), theme)
	case code != "":
		s.sendCode(code)
		select {
		case <-s.finished:
			writeCallbackPage(w, s.finishErr, theme)
		case <-time.After(callbackPageWait):
			writeCallbackPage(w, nil, theme)
		case <-r.Context().Done():
		}
	default:
		http.NotFound(w, r)
	}
}
