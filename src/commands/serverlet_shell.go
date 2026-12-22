package commands

import (
	"errors"
	"fmt"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/httpclient"
	"futrou-cli/src/logger"
	"futrou-cli/src/utils"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/urfave/cli/v2"
)

const shellMaxReconnects = 3

// shellMinLife is how long a connection must stay open to count as a working one: shorter ones that
// end without the shell ending are failed attempts and only shellMaxReconnects of them are made in a row.
var shellMinLife = 5 * time.Second

var shellCommand = &cli.Command{
	Name:      "shell",
	Usage:     "Open an interactive shell in a serverlet (exit ends it, Ctrl+C twice disconnects)",
	ArgsUsage: "<name|id>",
	Flags: append([]cli.Flag{
		&cli.StringFlag{Name: "instance", Usage: "Connect to a specific instance ID instead of a random one"},
	}, shellSessionFlags()...),
	Action: func(c *cli.Context) error {
		return shellAction(c, "serverlet", func(client *apiclient.ApiClient) (shellTarget, error) {
			ref := c.Args().First()
			if ref == "" {
				return shellTarget{}, serverletSpec.missing()
			}
			id, err := resolveOne(c, client, serverletSpec, ref)
			return shellTarget{kind: "serverlet", resource: id, instance: c.String("instance")}, err
		}, func(client *apiclient.ApiClient, t shellTarget) (string, error) {
			return shellWebsocketURLFor(client, t.resource, t.instance)
		})
	},
}

// shellWebsocketURLFor builds the shell WebSocket URL for a serverlet,
// optionally targeting a specific instance.
func shellWebsocketURLFor(client *apiclient.ApiClient, serverletID, instanceID string) (string, error) {
	path := "/v2/serverlets/" + serverletID + "/shell"
	if instanceID != "" {
		path = "/v2/serverlets/" + serverletID + "/instances/" + instanceID + "/shell"
	}
	return shellWebsocketURL(client.ApiUrl(), path)
}

// shellWebsocketURL converts an http(s) API base URL + path into a ws(s) URL.
func shellWebsocketURL(apiUrl, path string) (string, error) {
	u, err := url.Parse(apiUrl)
	if err != nil {
		return "", fmt.Errorf("parsing API URL: %w", err)
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	default:
		return "", fmt.Errorf("unsupported API URL scheme: %s", u.Scheme)
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + path
	return u.String(), nil
}

// shellPingInterval is how often the CLI pings the server, like ssh's ServerAliveInterval, so an
// idle terminal keeps traffic flowing through Cloudflare and any NAT. A variable so tests shorten it.
var shellPingInterval = 25 * time.Second

// shellDeadAfter is how long a connection may stay completely silent (no data, no ping, no pong)
// before it counts as lost. A network that drops without a close frame (a NAT, a proxy, a laptop
// that slept) never makes a read fail by itself, so without this the terminal would hang for ever.
var shellDeadAfter = 3 * shellPingInterval

// keepConnAlive pings conn every pingEvery and makes a read fail once nothing has arrived for
// deadAfter. Everything the peer sends (data, pings, pongs) pushes the deadline back. The returned
// function stops the pings; call `extend` after every message read.
func keepConnAlive(conn *websocket.Conn, pingEvery, deadAfter time.Duration) (extend func(), stop func()) {
	extend = func() { _ = conn.SetReadDeadline(time.Now().Add(deadAfter)) }
	extend()
	conn.SetPongHandler(func(string) error { extend(); return nil })
	conn.SetPingHandler(func(data string) error {
		extend()
		// A failed pong shows up as a failed read soon enough
		_ = conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
		return nil
	})

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(pingEvery)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				_ = conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second))
			}
		}
	}()
	return extend, func() { close(done) }
}

// runShell connects to the shell WebSocket and wires it up to the local
// terminal, like ssh: when the connection is lost (network change, idle timeout
// of a proxy, a restart of Cloud or the node) it reconnects by itself, to the same
// shell while the node has it, else to a fresh one. A shell that exits, a server that ends the
// session on purpose or the "~." escape end it for good (a shell joined with --attach is
// left running by "~.").
func runShell(wsURL, token string, state *shellState) error {
	if !isInteractiveTerminal() {
		return fmt.Errorf("shell requires an interactive terminal")
	}

	// The terminal is given back whichever way the shell ends: it returns, panics, gets SIGTERM or SIGHUP, or
	// exits at once on a second Ctrl+C. What the remote switched on (htop's screen, mouse reports) is undone with it.
	raw, err := utils.EnterRawTerminal(int(os.Stdin.Fd()), os.Stdout, state.termModes())
	if err != nil {
		return fmt.Errorf("entering raw terminal mode: %w", err)
	}
	raw.SetExit(exitNow)
	defer raw.Restore()
	defer raw.Recover()
	defer raw.RestoreOnSignals()()

	keys := newShellKeys(os.Stdin)
	keys.keep = state.attach
	keys.forceExit = raw.ExitNow
	return runShellWith(wsURL, token, keys, state)
}

// runShellWith keeps one shell session connected: it dials, pumps, and dials again when
// the connection is lost, until the session is over. When the node no longer has the shell, what
// the user had typed and not submitted is typed into the new one (see utils.PendingInput).
func runShellWith(wsURL, token string, keys *shellKeys, state *shellState) error {
	if state.attach {
		keys.hold()
	}
	conn, err := dialShellWithRetry(state.dialURL(wsURL), token)
	if err != nil {
		return err
	}
	modes := state.termModes()
	quickLosses := 0
	restarts := 0
	worked := false              // a shell was open at some point: from then on the session is worth keeping
	reconnecting := state.attach // the connection is down, or the shell is not ready yet
	outage := &shellOutage{}
	defer outage.end()
	attempt := 0 // dials of the current outage
	for {
		openedAt := time.Now()
		var back *shellOutage
		if reconnecting {
			back = outage
		}
		result := pumpShellConn(conn, keys, modes, back, state)
		conn.Close()
		// What the remote program left switched on in this terminal (mouse reporting, the alternate
		// screen, ...) is undone when the shell is over, or before another shell would get mouse reports
		// typed into it. A shell that can be resumed keeps it all.
		if state.session == "" || result.end == shellEnded {
			os.Stdout.Write(modes.Reset())
		}
		// leaving ends the terminal's part in the session
		left := func(err error) error {
			os.Stdout.Write(modes.Reset())
			if hint := state.attachHint(); hint != "" && !result.byExit {
				fmt.Fprintf(os.Stdout, "\r\n%s\r\n", hint)
			}
			return err
		}
		lived := time.Since(openedAt) >= shellMinLife
		if result.ready || lived {
			worked = true
		}
		if result.ready && reconnecting {
			reconnecting, attempt = false, 0
			outage.end()
		}
		if result.end == shellEnded {
			outage.end()
			// Why the server ended it, which was held back while reconnecting
			os.Stdout.Write(result.notice)
			if keys.userLeft() && keys.keep {
				return left(nil)
			}
			return result.err
		}
		// Whatever is typed from here on waits for the next shell
		keys.hold()
		pause := shellRestartPause
		if result.end == shellRestarted {
			// Cloud is being replaced: hold for a moment and dial again, without counting it
			// as a failed attempt (the shell itself is gone with the old container, the new one starts fresh)
			restarts++
			if restarts > shellMaxRestarts {
				return left(keys.giveUp(fmt.Errorf("Futrou keeps restarting, giving up")))
			}
			reconnecting = true
			outage.begin()
		} else {
			restarts = 0
			// A server that never gave a shell and keeps closing at once (an instance that does not start) is
			// given up on; a session that worked is kept trying for shellReconnectFor
			if lived || result.ready {
				quickLosses = 0
			} else if quickLosses++; !worked && quickLosses > shellMaxReconnects {
				os.Stdout.Write(result.notice) // why the server closed it, held back while dialing
				return left(keys.giveUp(fmt.Errorf("the shell keeps closing right after it connects, giving up")))
			}
			reconnecting = true
			outage.begin()
			attempt++
			pause = reconnectPause(attempt)
		}
		for {
			if worked && outage.lasted() > shellReconnectFor {
				os.Stdout.Write(result.notice)
				return left(keys.giveUp(fmt.Errorf("could not reconnect the shell for %s, giving up", shellReconnectFor)))
			}
			// Like ssh, Ctrl+C while the connection is down gives up instead of waiting for it
			select {
			case <-time.After(pause):
			case <-keys.interrupted:
				os.Stdout.WriteString("\r\n")
				return left(nil)
			case <-keys.left:
				os.Stdout.WriteString("\r\n")
				return left(nil)
			}
			if !worked {
				conn, err = dialShellWithRetry(state.dialURL(wsURL), token)
				if err != nil {
					return left(keys.giveUp(err))
				}
				break
			}
			if conn, err = dialShell(state.dialURL(wsURL), token); err == nil {
				break
			}
			attempt++
			pause = reconnectPause(attempt)
		}
		select {
		case <-keys.interrupted:
			conn.Close()
			return left(nil)
		default:
		}
	}
}

// reconnectPause is the wait before a dial of an outage: the first comes quickly.
func reconnectPause(attempt int) time.Duration {
	if attempt <= 1 {
		return reconnectUnit / 5
	}
	return reconnectBackoff(min(attempt-1, shellMaxBackoffSteps))
}

// dialShell dials the shell WebSocket once.
func dialShell(wsURL, token string) (*websocket.Conn, error) {
	header := http.Header{}
	header.Set("Cookie", "authorization="+token)
	conn, _, err := httpclient.DialWebSocket(wsURL, header)
	if err != nil {
		return nil, fmt.Errorf("connecting to shell: %w", err)
	}
	return conn, nil
}

// dialShellWithRetry dials the shell WebSocket, retrying up to
// shellMaxReconnects times when the connection can't be established.
func dialShellWithRetry(wsURL, token string) (*websocket.Conn, error) {
	var lastErr error
	for attempt := 0; attempt <= shellMaxReconnects; attempt++ {
		if attempt > 0 {
			logger.StartLoader(fmt.Sprintf("Reconnecting (%d/%d)...", attempt, shellMaxReconnects))
			time.Sleep(reconnectBackoff(attempt))
		}

		conn, err := dialShell(wsURL, token)
		if err != nil {
			lastErr = err
			continue
		}
		if attempt > 0 {
			logger.StopLoader()
		}
		return conn, nil
	}

	logger.StopLoader()
	if lastErr == nil {
		lastErr = fmt.Errorf("shell connection failed")
	}
	return nil, fmt.Errorf("could not connect to shell after %d attempts: %w", shellMaxReconnects+1, lastErr)
}

// reconnectUnit is the delay added per reconnect attempt.
var reconnectUnit = time.Second

func reconnectBackoff(attempt int) time.Duration {
	return time.Duration(attempt) * reconnectUnit
}

// escapeState tracks progress through the SSH-style "~." disconnect escape:
// the sequence is only recognized right after a newline, so ordinary input
// (including Ctrl+C, which always reaches the remote shell) never triggers
// it by accident.
type escapeState int

const (
	escNone  escapeState = iota // not at a fresh line
	escLine                     // at start of a line
	escTilde                    // just saw "~" at start of a line
)

// shellEnd says why a connection ended.
type shellEnd int

const (
	shellEnded     shellEnd = iota // the shell exited, the server ended it, or the user left: done
	shellLost                      // the connection closed without the shell ending: reconnect
	shellRestarted                 // Cloud is being replaced by a new container (a deploy): dial again at once, quietly
)

// shellRestartPause is how long the CLI holds before dialing again after Cloud said it is restarting: the
// other container is already serving, so this is a moment, not a back-off.
var shellRestartPause = 300 * time.Millisecond

// shellMaxRestarts bounds the quiet redials in a row (each goes to a container that may be leaving too).
const shellMaxRestarts = 20

// closeIsRestart reports whether Cloud closed the connection because the container is being replaced (1012).
func closeIsRestart(err error) bool {
	var closeErr *websocket.CloseError
	return errors.As(err, &closeErr) && closeErr.Code == websocket.CloseServiceRestart
}

// A new shell gets the kept input once it has been quiet for shellSettle after its first output; a
// server that says nothing at all gets it after shellSilentReady.
var (
	shellSettle      = 300 * time.Millisecond
	shellSilentReady = time.Second
)

// closeEndsShell reports whether a close frame means the session is over (the shell
// exited, the server gave up or ended it on purpose) rather than a lost connection.
func closeEndsShell(err error) bool {
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) {
		return false
	}
	// Cloud tried its own retries and could not reach the node; the shell is kept there for a
	// while, so trying again from here is worth it (any other reason Cloud gives is final).
	if closeErr.Code == 4000 && closeErr.Text == "remote unavailable" {
		return false
	}
	switch closeErr.Code {
	case websocket.CloseGoingAway, websocket.CloseAbnormalClosure, websocket.CloseInternalServerErr,
		websocket.CloseServiceRestart, websocket.CloseTryAgainLater, 1014:
		return false // the server or something on the way went away
	}
	return true
}

// pumpResult is how a connection went.
type pumpResult struct {
	end    shellEnd
	ready  bool   // a shell was ready for input on it
	byExit bool   // the shell itself ended
	err    error  // why a session ends badly
	notice []byte // what the server said while reconnecting, shown only if the session ends
}

// isCloudNotice reports whether a message is Futrou Cloud talking about the connection rather than
// the shell's output. Only messages before the shell is ready are asked about.
func isCloudNotice(s string) bool {
	return strings.Contains(s, "Connecting to ") || strings.Contains(s, "API URL: ") ||
		strings.Contains(s, "✓ Connected to ") || strings.Contains(s, "✗ ")
}

// maxControlMessage is the longest message that can be the node's announcement or one of Cloud's notices.
const maxControlMessage = 1024

// pumpShellConn prints what the server sends and pings to keep the connection open until it
// closes: the server ends it, it drops, or the user disconnects via the "~." escape. On a
// reconnect (outage is not nil), Cloud's messages about connecting are not shown, and the kept input is typed once the
// new shell is ready.
//
// A second "~." sent while a graceful close is already in flight force-exits
// the process immediately, in case the close hangs.
func pumpShellConn(conn *websocket.Conn, keys *shellKeys, modes *utils.TermModes, outage *shellOutage, state *shellState) (result pumpResult) {
	reconnect := outage != nil
	keys.setConn(conn)
	defer keys.setConn(nil)

	extend, stopPings := keepConnAlive(conn, shellPingInterval, shellDeadAfter) // read once: tests change them
	defer stopPings()

	var readyMu sync.Mutex
	var readyTimer *time.Timer
	ready, closed := !reconnect, false
	settle, silent := shellSettle, shellSilentReady
	readyIn := func(d time.Duration) {
		readyMu.Lock()
		defer readyMu.Unlock()
		if readyTimer != nil {
			readyTimer.Stop()
			readyTimer = nil
		}
		if d <= 0 || ready || closed {
			return
		}
		readyTimer = time.AfterFunc(d, func() {
			readyMu.Lock()
			defer readyMu.Unlock()
			if !ready && !closed && keys.release(conn) {
				ready = true
			}
		})
	}
	isReady := func() bool {
		readyMu.Lock()
		defer readyMu.Unlock()
		return ready
	}
	defer func() {
		readyIn(0)
		readyMu.Lock()
		closed = true
		// A first connection counts once the server said the shell is open
		result.ready = result.ready || (reconnect && ready)
		readyMu.Unlock()
	}()
	if reconnect {
		if state.session == "" {
			keys.newShell()
		}
		readyIn(silent)
	}

	opened := false    // the server said the shell is open
	answered := false  // the new shell has written something
	announced := false // the node named the session of this connection
	for {
		msgType, data, err := conn.ReadMessage()
		extend()
		if err != nil {
			switch {
			case keys.userLeft() || keys.typedExit():
				result.end, result.byExit = shellEnded, keys.typedExit()
			case closeIsRestart(err):
				result.end = shellRestarted
			case closeEndsShell(err):
				var closeErr *websocket.CloseError
				errors.As(err, &closeErr)
				result.end = shellEnded
				result.byExit = closeErr != nil && (closeErr.Code == websocket.CloseNormalClosure || closeErr.Code == websocket.CloseNoStatusReceived)
				if closeErr != nil && closeErr.Text == "taken over" {
					result.notice = append(result.notice, "\r\nThe shell was attached somewhere else.\r\n"...)
				}
			default:
				result.end = shellLost
			}
			return result
		}
		if msgType != websocket.TextMessage && msgType != websocket.BinaryMessage {
			continue
		}
		// The node's announcement and Cloud's notices are short: a burst of output is neither copied into a string
		// nor searched for them (that was a full copy and several scans of every message)
		text := ""
		if len(data) <= maxControlMessage {
			text = string(data)
		}
		if a, ok := parseAnnouncement(text); ok {
			announced, opened = true, true
			switch {
			case !reconnect:
			case a.resumed:
				// the same shell goes on where this terminal was: nothing is reset, cleared or typed again
				outage.quiet()
				answered = true
				readyIn(0)
				readyMu.Lock()
				ready = ready || keys.resume(conn, a.input)
				result.ready = ready
				readyMu.Unlock()
			case state.attach:
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
				result.end, result.byExit, result.err = shellEnded, true, errShellGone
				return result
			default:
				if state.session != "" { // the shell is gone: say so and go on with the new one
					outage.say()
					os.Stdout.Write(modes.Reset())
					keys.newShell()
				}
				readyIn(max(silent, 2*time.Second))
			}
			state.session, state.received = a.session, a.offset
			continue
		}
		if !isReady() && !opened && isCloudNotice(text) {
			switch {
			case strings.Contains(text, "✓ Connected to "):
				opened = true
				readyIn(max(silent, 2*time.Second))
			case strings.Contains(text, "✗ "):
				result.notice = append(result.notice, data...)
			default:
				readyIn(0) // Cloud is still connecting and will say when the shell is open
			}
			continue
		}
		if strings.Contains(text, "✓ Connected to ") {
			result.ready = true
		}
		// Older Clouds write this just before closing; the reconnect says what needs saying
		if len(text) < 100 && strings.Contains(text, "✗ Connection to the server was lost") {
			result.notice = append(result.notice, data...)
			continue
		}
		if reconnect && !answered && !isReady() {
			answered = true
			outage.answered()
		}
		if announced {
			state.received += int64(len(data))
		} else if state.session != "" && reconnect {
			// a node without sessions answered: this is another shell
			state.session, state.received = "", 0
			os.Stdout.Write(modes.Reset())
			keys.newShell()
		}
		modes.Feed(data)
		keys.output(data)
		os.Stdout.Write(data)
		readyIn(settle)
	}
}
