// Package httpclient is how the CLI talks to Futrou: every HTTP client and
// WebSocket of the CLI (API requests, uploads, the login flow, shells) is made
// here, so all of them share the TLS settings, the HTTP/3 upgrade and the
// User-Agent.
package httpclient

import (
	"crypto/tls"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"futrou-cli/src/constants"

	"github.com/quic-go/quic-go/http3"
)

func init() {
	// Suppress quic-go's informational warning about the OS UDP receive buffer.
	if os.Getenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING") == "" {
		os.Setenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING", "true")
	}
}

// UserAgent is the User-Agent of every request and WebSocket of the CLI: the
// app name and version, such as "Futrou CLI/2.0.18", instead of Go's default
// "Go-http-client/2.0".
func UserAgent() string {
	return constants.Name + "/" + constants.Version
}

// setUserAgent sets the CLI's User-Agent on h unless h already names one.
func setUserAgent(h http.Header) {
	if h.Get("User-Agent") == "" {
		h.Set("User-Agent", UserAgent())
	}
}

// newTLSConfig restricts connections to TLS 1.2 and 1.3.
func newTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		MaxVersion: tls.VersionTLS13,
	}
}

// responseHeaderTimeout is how long a server may stay silent after it got the
// whole request before the client gives up.
const responseHeaderTimeout = 60 * time.Second

// New builds an http.Client restricted to TLS 1.2/1.3, with
// HTTP/2 support over TLS and an opportunistic HTTP/3 upgrade. timeout limits a
// whole exchange, the body included; 0 means no limit.
func New(timeout time.Duration) *http.Client {
	tlsConfig := newTLSConfig()
	h3Transport := &http3.Transport{TLSClientConfig: tlsConfig}
	h1h2Transport := &http.Transport{
		TLSClientConfig:       tlsConfig,
		ForceAttemptHTTP2:     true,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: responseHeaderTimeout,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: &userAgentTransport{base: &fallbackTransport{primary: h3Transport, fallback: h1h2Transport}},
	}
}

// NewTransfer is the client of file uploads and downloads. http.Client's
// Timeout covers reading the body, so it would cut off any transfer that takes
// longer than that; this client has none and relies on the dial, TLS and
// response header timeouts of its transport instead.
func NewTransfer() *http.Client { return New(0) }

// fallbackTransport tries HTTP/3 first for HTTPS and falls back to HTTP/1.1 or
// HTTP/2 when QUIC is unavailable. Only a request that is safe to send twice
// tries HTTP/3 (see triesQUIC), so a failed attempt can never make the server do
// something twice or leave a half-read body behind.
type fallbackTransport struct {
	primary  http.RoundTripper
	fallback http.RoundTripper
	// noQUIC holds the hosts HTTP/3 failed for, which go straight to the
	// fallback from then on (a blocked UDP port would otherwise cost a failed
	// handshake on every request).
	noQUIC sync.Map
}

func (t *fallbackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.triesQUIC(req) {
		return t.fallback.RoundTrip(req)
	}
	resp, err := t.primary.RoundTrip(req.Clone(req.Context()))
	if err == nil {
		return resp, nil
	}
	if req.Context().Err() != nil {
		return nil, err // cancelled or timed out by the caller: QUIC is not at fault
	}
	t.noQUIC.Store(req.URL.Host, true)
	retry := req
	if req.Body != nil && req.Body != http.NoBody {
		body, bodyErr := req.GetBody()
		if bodyErr != nil {
			return nil, err
		}
		retry = req.Clone(req.Context()) // never change the caller's request
		retry.Body = body
	}
	return t.fallback.RoundTrip(retry)
}

// triesQUIC reports whether a request goes over HTTP/3 first: it is HTTPS, QUIC
// did not fail for the host before, the method is idempotent (a POST or PATCH
// that failed after QUIC connected may have been done already, and sending it
// again could do it twice), and its body is none or can be made again
// (GetBody). A file or a pipe cannot, so uploads go over TCP at once instead of
// being half read by a failed HTTP/3 attempt.
func (t *fallbackTransport) triesQUIC(req *http.Request) bool {
	if req.URL.Scheme != "https" {
		return false
	}
	if _, failed := t.noQUIC.Load(req.URL.Host); failed {
		return false
	}
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete:
	default:
		return false
	}
	return req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
}

// userAgentTransport sends every request with the CLI's User-Agent, unless the
// request sets its own. It never changes the caller's request: it sends a copy
// with the header added.
type userAgentTransport struct {
	base http.RoundTripper
}

func (t *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") != "" {
		return t.base.RoundTrip(req)
	}
	out := req.Clone(req.Context())
	setUserAgent(out.Header)
	return t.base.RoundTrip(out)
}
