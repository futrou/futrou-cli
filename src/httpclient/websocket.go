package httpclient

import (
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

// handshakeTimeout is how long opening a WebSocket may take.
const handshakeTimeout = 45 * time.Second

// dialer opens the CLI's WebSockets, with the same TLS settings as its HTTP
// clients and the proxy of the environment.
var dialer = &websocket.Dialer{
	Proxy:            http.ProxyFromEnvironment,
	HandshakeTimeout: handshakeTimeout,
	TLSClientConfig:  newTLSConfig(),
}

// DialWebSocket opens a WebSocket to url, sending header and the CLI's
// User-Agent (unless header names its own). header is not changed.
func DialWebSocket(url string, header http.Header) (*websocket.Conn, *http.Response, error) {
	h := header.Clone()
	if h == nil {
		h = http.Header{}
	}
	setUserAgent(h)
	return dialer.Dial(url, h)
}
