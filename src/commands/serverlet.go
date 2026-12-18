package commands

import (
	"errors"
	"fmt"
	"futrou-cli/src/httpclient"
	"futrou-cli/src/logger"
	"futrou-cli/src/services"
	"futrou-cli/src/utils"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/urfave/cli/v2"
	"golang.org/x/term"
)

var serverletCommand = &cli.Command{
	Name:  "serverlet",
	Usage: "Manage serverlets",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List serverlets (--project: only one project)",
			Flags: []cli.Flag{workspaceFlag, projectFlag},
			Action: func(c *cli.Context) error {
				query, err := listQuery(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				spin := startProgress(c, "Listing serverlets...")
				defer spin.done()
				var result interface{}
				_, err = client.RequestInto("GET", "/v2/serverlets"+query, nil, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				withProjectNames(client, query, result)
				if rows, ok := result.([]interface{}); ok {
					withServerletLinks(client, query, rows)
				}
				spin.done()
				printTable(result, []string{"id", "name", "project", "image", "status", "cpu", "ram", "minMaxInstances", "mountList", "networkList", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a serverlet by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("serverlet", "/v2/serverlets"),
		},
		{
			Name:      "create",
			Usage:     "Create serverlets in the default project, or in --project",
			ArgsUsage: "<name>...",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Serverlet name (or give one or more as arguments)"},
				&cli.StringFlag{Name: "image", Usage: "Container image", DefaultText: "set by Cloud"},
				&cli.StringFlag{Name: "cpu", Usage: "CPU cores of every instance (0.5)", DefaultText: "set by Cloud"},
				&cli.StringFlag{Name: "ram", Usage: "Memory of every instance (512M, 2G)", DefaultText: "set by Cloud"},
				workspaceFlag,
				projectFlag,
			},
			Action: createAction(specFor("serverlet", "/v2/serverlets"), "name", "name", func(c *cli.Context) (map[string]interface{}, error) {
				fields, err := sizingFields(c)
				if err != nil {
					return nil, err
				}
				if image := c.String("image"); image != "" {
					fields["image"] = image // without one Cloud picks its default image
				}
				return fields, nil
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a serverlet",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
				&cli.StringFlag{Name: "image", Usage: "New image"},
				&cli.StringFlag{Name: "cpu", Usage: "New CPU cores (0.5)"},
				&cli.StringFlag{Name: "ram", Usage: "New memory (512M, 2G)"},
			},
			Action: updateAction(specFor("serverlet", "/v2/serverlets"), []string{"name"}, func(c *cli.Context) (map[string]interface{}, error) {
				body, err := sizingFields(c)
				if err != nil {
					return nil, err
				}
				if v := c.String("name"); v != "" {
					body["name"] = v
				}
				if v := c.String("image"); v != "" {
					body["image"] = v
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a serverlet",
			ArgsUsage: "<name|id>",
			Action:    rmAction("serverlet", "/v2/serverlets"),
		},
		{
			Name:      "start",
			Usage:     "Start a serverlet",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("start"),
		},
		{
			Name:      "stop",
			Usage:     "Stop a serverlet",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("stop"),
		},
		{
			Name:      "restart",
			Usage:     "Restart a serverlet",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("restart"),
		},
		{
			Name:      "wake",
			Usage:     "Wake a sleeping serverlet",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("wake"),
		},
		{
			Name:      "logs",
			Usage:     "View serverlet logs",
			ArgsUsage: "<name|id>",
			Flags:     logFlags,
			Action:    resourceLogsAction("serverlet", "/v2/serverlets", logOptions{}),
		},
		{
			Name:      "metrics",
			Usage:     "Show serverlet metrics",
			ArgsUsage: "<name|id>",
			Action:    metricsAction("serverlet", "/v2/serverlets"),
		},
		{
			Name:  "instance",
			Usage: "Manage serverlet instances",
			Subcommands: []*cli.Command{
				{
					Name:      "ls",
					Usage:     "List serverlet instances",
					ArgsUsage: "<name|id>",
					Action:    serverletInstancesAction,
				},
				{
					Name:      "start",
					Usage:     "Start a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    serverletInstanceAction("start"),
				},
				{
					Name:      "stop",
					Usage:     "Stop a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    serverletInstanceAction("stop"),
				},
				{
					Name:      "restart",
					Usage:     "Restart a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    serverletInstanceAction("restart"),
				},
				{
					Name:      "logs",
					Usage:     "View logs of a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Flags:     logFlags,
					Action: func(c *cli.Context) error {
						ref, instanceID := c.Args().Get(0), c.Args().Get(1)
						if ref == "" || instanceID == "" {
							return usageErr("give the serverlet (name or ID) and the instance ID")
						}
						client, err := requireAuth(c)
						if err != nil {
							return err
						}
						id, err := resolveOne(c, client, serverletSpec, ref)
						if err != nil {
							return err
						}
						return streamLogs(c, client, "/v2/serverlets/"+id+"/instances/"+instanceID, logOptions{})
					},
				},
				{
					Name:      "metrics",
					Usage:     "Show metrics of a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    serverletInstanceGet("/metrics"),
				},
			},
			// "instance <id>" keeps working as a shorthand for "instance ls <id>".
			ArgsUsage: "<name|id>",
			Action:    serverletInstancesAction,
		},
		serverletEnvCommand,
		shellCommand,
		execCommand,
	},
}

func serverletAction(action string) cli.ActionFunc {
	return func(c *cli.Context) error {
		ref := c.Args().First()
		if ref == "" {
			return serverletSpec.missing()
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverletSpec, ref)
		if err != nil {
			return err
		}
		_, err = client.RequestInto("POST", "/v2/serverlets/"+id+"/"+action, nil, nil)
		if err != nil {
			return err
		}
		if isJSON(c) {
			return printJSON(map[string]string{"status": action})
		}
		fmt.Printf("✓ Serverlet %s\n", action)
		return nil
	}
}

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
		return shellAction(c, "serverlet", func(client *services.ApiClient) (shellTarget, error) {
			ref := c.Args().First()
			if ref == "" {
				return shellTarget{}, serverletSpec.missing()
			}
			id, err := resolveOne(c, client, serverletSpec, ref)
			return shellTarget{kind: "serverlet", resource: id, instance: c.String("instance")}, err
		}, func(client *services.ApiClient, t shellTarget) (string, error) {
			return shellWebsocketURLFor(client, t.resource, t.instance)
		})
	},
}

var serverletInstancesAction = func(c *cli.Context) error {
	ref := c.Args().First()
	if ref == "" {
		return serverletSpec.missing()
	}
	client, err := requireAuth(c)
	if err != nil {
		return err
	}
	id, err := resolveOne(c, client, serverletSpec, ref)
	if err != nil {
		return err
	}
	var result interface{}
	_, err = client.RequestInto("GET", "/v2/serverlets/"+id+"/instances", nil, &result)
	if err != nil {
		return err
	}
	if isJSON(c) {
		return printJSON(result)
	}
	printTable(result, []string{"id", "number", "state", "readyAt", "createdAt"})
	return nil
}

// serverletGet prints the JSON response of GET /v2/serverlets/<id><suffix>.
func serverletGet(suffix string) cli.ActionFunc {
	return func(c *cli.Context) error {
		ref := c.Args().First()
		if ref == "" {
			return serverletSpec.missing()
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverletSpec, ref)
		if err != nil {
			return err
		}
		var result interface{}
		if _, err := client.RequestInto("GET", "/v2/serverlets/"+id+suffix, nil, &result); err != nil {
			return err
		}
		return printJSON(result)
	}
}

// serverletInstanceGet prints the JSON response of
// GET /v2/serverlets/<id>/instances/<instance-id><suffix>.
func serverletInstanceGet(suffix string) cli.ActionFunc {
	return func(c *cli.Context) error {
		ref, instanceID := c.Args().Get(0), c.Args().Get(1)
		if ref == "" || instanceID == "" {
			return usageErr("give the serverlet (name or ID) and the instance ID")
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverletSpec, ref)
		if err != nil {
			return err
		}
		var result interface{}
		if _, err := client.RequestInto("GET", "/v2/serverlets/"+id+"/instances/"+instanceID+suffix, nil, &result); err != nil {
			return err
		}
		return printJSON(result)
	}
}

// serverletInstanceAction POSTs /v2/serverlets/<id>/instances/<instance-id>/<action>.
func serverletInstanceAction(action string) cli.ActionFunc {
	return func(c *cli.Context) error {
		ref, instanceID := c.Args().Get(0), c.Args().Get(1)
		if ref == "" || instanceID == "" {
			return usageErr("give the serverlet (name or ID) and the instance ID")
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverletSpec, ref)
		if err != nil {
			return err
		}
		_, err = client.RequestInto("POST", "/v2/serverlets/"+id+"/instances/"+instanceID+"/"+action, nil, nil)
		if err != nil {
			return err
		}
		if isJSON(c) {
			return printJSON(map[string]string{"status": action})
		}
		fmt.Printf("✓ Instance %s\n", action)
		return nil
	}
}

// shellWebsocketURLFor builds the shell WebSocket URL for a serverlet,
// optionally targeting a specific instance.
func shellWebsocketURLFor(client *services.ApiClient, serverletID, instanceID string) (string, error) {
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

	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return fmt.Errorf("entering raw terminal mode: %w", err)
	}
	defer term.Restore(fd, oldState)

	keys := newShellKeys(os.Stdin)
	keys.keep = state.attach
	return runShellWith(wsURL, token, keys, state)
}

// runShellSession is runShellWith for a new shell.
func runShellSession(wsURL, token string, keys *shellKeys) error {
	return runShellWith(wsURL, token, keys, &shellState{})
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
	modes := &utils.TermModes{}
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

// shellReconnectFor is how long a session that had a working shell keeps trying to get one back.
var shellReconnectFor = time.Hour

// shellQuietReconnect is how long a lost connection is dialed again without a word: one that is back
// sooner looks like nothing happened, only the keyboard waited.
var shellQuietReconnect = 5 * time.Second

// shellOutage says "Reconnecting..." once an outage has lasted shellQuietReconnect.
type shellOutage struct {
	mu    sync.Mutex
	since time.Time // zero while the shell is connected
	timer *time.Timer
	shown bool
}

// begin starts an outage, or goes on with the one in progress.
func (o *shellOutage) begin() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.since.IsZero() {
		o.since, o.shown = time.Now(), false
	}
	if o.shown || o.timer != nil {
		return
	}
	left := shellQuietReconnect - time.Since(o.since)
	if left <= 0 {
		o.show()
		return
	}
	o.timer = time.AfterFunc(left, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.timer != nil {
			o.show()
		}
	})
}

// show writes the message; the caller holds o.mu.
func (o *shellOutage) show() {
	o.shown, o.timer = true, nil
	os.Stdout.WriteString("\r\n\x1b[33m⟳ Reconnecting...\x1b[0m\r\n")
}

func (o *shellOutage) stop() {
	if o.timer != nil {
		o.timer.Stop()
		o.timer = nil
	}
}

// quiet keeps an outage that is over from being mentioned.
func (o *shellOutage) quiet() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stop()
}

// say says "Reconnecting..." now, if it was not said yet.
func (o *shellOutage) say() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stop()
	if !o.shown {
		o.show()
	}
}

// answered is called before the first output of the new shell. When nothing was said about the outage,
// the old line (prompt and typed text) is cleared for the new shell to draw over.
func (o *shellOutage) answered() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stop()
	if !o.shown {
		os.Stdout.WriteString("\r\x1b[2K")
	}
}

// end forgets the outage: the shell is back, or the session is over.
func (o *shellOutage) end() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stop()
	o.since = time.Time{}
}

func (o *shellOutage) lasted() time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	return time.Since(o.since)
}

// shellMaxBackoffSteps caps the wait between two dials at this many reconnectUnits.
const shellMaxBackoffSteps = 5

// A new shell gets the kept input once it has been quiet for shellSettle after its first output; a
// server that says nothing at all gets it after shellSilentReady.
var (
	shellSettle      = 300 * time.Millisecond
	shellSilentReady = time.Second
)

// shellKeys reads the keyboard for as long as the shell is used and sends it to the
// current connection, which changes when the connection is replaced. What is typed while
// there is no shell is kept and typed into the next one.
type shellKeys struct {
	mu            sync.Mutex
	conn          *websocket.Conn
	state         escapeState
	disconnecting bool
	left          chan struct{} // closed once the user typed "~."
	interrupted   chan struct{} // gets a value when Ctrl+C is typed while there is no connection
	line          []byte        // what was typed on the current line, to notice "exit"
	exitTyped     time.Time     // when "exit", "logout" or Ctrl+D on an empty line was last sent
	lastCtrlC     time.Time     // when Ctrl+C was last typed on a live connection
	holding       bool          // there is no shell ready to type into
	pending       utils.PendingInput
	keep          bool   // leaving keeps the shell running (--attach)
	sent          []byte // the end of what was sent to the session, to send again what did not arrive
	sentFrom      int64  // how many bytes were sent before sent
	held          []byte // what was typed while there was no shell, as typed
}

// maxSentKept bounds the input kept to be sent again.
const maxSentKept = 64 * 1024

// hold keeps what is typed from now on until release.
func (k *shellKeys) hold() {
	k.mu.Lock()
	k.holding = true
	k.mu.Unlock()
}

// release types what was kept into the new shell and sends keys as they come again.
func (k *shellKeys) release(conn *websocket.Conn) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.conn != conn || !k.holding {
		return false
	}
	if line := k.pending.Replay(); len(line) > 0 && !k.write(line) {
		return false
	}
	k.holding, k.held = false, nil
	return true
}

// resume goes on with the same shell: what it did not get of the input is sent again, then what was
// typed meanwhile, as it was typed.
func (k *shellKeys) resume(conn *websocket.Conn, received int64) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.conn != conn || !k.holding {
		return false
	}
	var again []byte
	if i := received - k.sentFrom; i >= 0 && i <= int64(len(k.sent)) {
		again = append(again, k.sent[i:]...)
		k.sent = k.sent[:i]
	} else {
		k.sent, k.sentFrom = nil, received
	}
	for _, b := range k.held {
		k.track(b)
		k.pending.Typed(b)
	}
	again = append(again, k.held...)
	k.holding, k.held = false, nil
	return len(again) == 0 || k.write(again)
}

// newShell forgets what belonged to the previous shell's input; the unsubmitted line stays.
func (k *shellKeys) newShell() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sent, k.sentFrom = nil, 0
	k.held = nil
	k.pending.NewShell()
}

func (k *shellKeys) output(data []byte) {
	k.mu.Lock()
	k.pending.Output(data)
	k.mu.Unlock()
}

// giveUp ends a session that cannot be reconnected, showing what was typed so it can be copied.
func (k *shellKeys) giveUp(err error) error {
	k.mu.Lock()
	line := k.pending.Replay()
	k.mu.Unlock()
	if len(line) > 0 {
		fmt.Fprintf(os.Stdout, "\r\nWhat you had typed: %q\r\n", line)
	}
	return err
}

// shellCtrlCWindow is how quickly Ctrl+C must be pressed twice to close the shell. The first one
// still goes to the remote shell, so it can interrupt a running command.
var shellCtrlCWindow = 800 * time.Millisecond

// shellExitWindow is how long after typing "exit" a closing connection counts as the shell
// that ended, whatever close code the servers on the way turned it into.
var shellExitWindow = 10 * time.Second

// typedExit reports whether the user just asked the remote shell to end.
func (k *shellKeys) typedExit() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return !k.exitTyped.IsZero() && time.Since(k.exitTyped) <= shellExitWindow
}

// track follows the current input line and remembers when it was an exit command; the caller
// holds k.mu.
func (k *shellKeys) track(b byte) {
	switch {
	case b == '\r' || b == '\n':
		if cmd := strings.TrimSpace(string(k.line)); cmd == "exit" || cmd == "logout" {
			k.exitTyped = time.Now()
		}
		k.line = k.line[:0]
	case b == 4 && len(k.line) == 0: // Ctrl+D on an empty line ends a shell
		k.exitTyped = time.Now()
	case b == 3 || b == 21: // Ctrl+C, Ctrl+U: the line is gone
		k.line = k.line[:0]
	case b == 0x7f || b == 8:
		if len(k.line) > 0 {
			k.line = k.line[:len(k.line)-1]
		}
	case b >= 0x20 && len(k.line) < 64:
		k.line = append(k.line, b)
	}
}

// leave closes the connection gracefully; the caller holds k.mu. Asked again while the close
// is still in flight, it exits at once in case the close hangs.
func (k *shellKeys) leave(stdin *os.File) {
	if k.disconnecting {
		term.Restore(int(stdin.Fd()), nil)
		os.Exit(130)
	}
	k.disconnecting = true
	close(k.left)
	if k.conn != nil {
		// a normal close ends the shell; "going away" leaves it running
		code := websocket.CloseNormalClosure
		if k.keep {
			code = websocket.CloseGoingAway
		}
		k.conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(code, ""),
			time.Now().Add(time.Second))
	}
}

// newShellKeys starts reading stdin.
func newShellKeys(stdin *os.File) *shellKeys {
	k := &shellKeys{state: escLine, left: make(chan struct{}), interrupted: make(chan struct{}, 1)}
	go k.read(stdin)
	return k
}

func (k *shellKeys) setConn(conn *websocket.Conn) {
	k.mu.Lock()
	k.conn = conn
	if conn != nil {
		k.exitTyped = time.Time{}
	}
	k.mu.Unlock()
}

func (k *shellKeys) userLeft() bool {
	select {
	case <-k.left:
		return true
	default:
		return false
	}
}

// write sends data to the current connection; false when there is none or it failed.
func (k *shellKeys) write(data []byte) bool {
	if k.conn == nil {
		return false
	}
	k.sent = append(k.sent, data...)
	if over := len(k.sent) - maxSentKept; over > 0 {
		k.sent, k.sentFrom = k.sent[over:], k.sentFrom+int64(over)
	}
	return k.conn.WriteMessage(websocket.BinaryMessage, data) == nil
}

func (k *shellKeys) read(stdin *os.File) {
	buf := make([]byte, 4096)
	for {
		n, err := stdin.Read(buf)
		k.mu.Lock()
		for i := 0; i < n; i++ {
			b := buf[i]
			if !k.holding {
				k.track(b)
			}
			if b == 3 {
				if k.conn == nil || k.holding {
					if k.conn != nil && !k.disconnecting {
						k.leave(stdin)
					}
					select {
					case k.interrupted <- struct{}{}:
					default:
					}
				} else if now := time.Now(); k.disconnecting || now.Sub(k.lastCtrlC) <= shellCtrlCWindow {
					// Ctrl+C twice in a row closes the shell instead of interrupting it again
					k.lastCtrlC = time.Time{}
					k.leave(stdin)
					k.state = escLine
					continue
				} else {
					k.lastCtrlC = now
				}
			}

			switch k.state {
			case escLine:
				if b == '~' {
					k.state = escTilde
					continue // hold back; may be part of the escape
				}
			case escTilde:
				if b == '.' {
					k.leave(stdin)
					k.state = escLine
					continue
				}
				// Not a disconnect: forward the held-back "~" first.
				if !k.disconnecting {
					k.send('~')
				}
			}

			k.state = escNone
			if b == '\r' || b == '\n' {
				k.state = escLine
			}

			if !k.disconnecting {
				k.send(b)
			}
		}
		k.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// send types a key into the shell, or keeps it while there is none; the caller holds k.mu.
func (k *shellKeys) send(b byte) {
	if k.holding {
		k.pending.Held(b)
		if len(k.held) < maxSentKept {
			k.held = append(k.held, b)
		}
		return
	}
	k.pending.Typed(b)
	k.write([]byte{b})
}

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

var execCommand = &cli.Command{
	Name:      "exec",
	Usage:     "Run a command in a serverlet and wait for it to exit",
	ArgsUsage: "<name|id> -- <command>",
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "instance", Usage: "Run in a specific instance ID instead of a random one"},
	},
	Action: func(c *cli.Context) error {
		ref := c.Args().First()
		if ref == "" {
			return serverletSpec.missing()
		}
		args := c.Args().Tail()
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		command := execCommandLine(args)
		if command == "" {
			return usageErr("give the command to run after --")
		}

		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverletSpec, ref)
		if err != nil {
			return err
		}

		wsURL, err := shellWebsocketURLFor(client, id, c.String("instance"))
		if err != nil {
			return err
		}

		code, err := runExec(wsURL, client.ApiToken(), command)
		if err != nil {
			return err
		}
		os.Exit(code)
		return nil
	},
}

// execCommandLine is what the remote shell runs for the words after `--`. One word is a script, as written
// (`-- 'ls | head'`). Several words are a command with arguments, as the local shell split them, so each is quoted for
// the remote shell: `-- bash -c 'a | b'` runs bash with the script `a | b`, where joining them with spaces ran
// `bash -c a` and piped it to `b`.
func execCommandLine(args []string) string {
	if len(args) == 1 {
		return strings.TrimSpace(args[0])
	}
	words := make([]string, len(args))
	for i, arg := range args {
		words[i] = shellQuote(arg)
	}
	return strings.Join(words, " ")
}

// shellQuote writes one argument as a word of a POSIX shell command line: as it is when that is safe, else in single
// quotes with each single quote written '\”.
func shellQuote(word string) string {
	safe := word != ""
	for _, r := range word {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@%+=:,./-", r)) {
			safe = false
			break
		}
	}
	if safe {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// runExec connects to the shell WebSocket, runs command non-interactively,
// streams its combined stdout/stderr to the local terminal as it arrives
// (the remote PTY interleaves them, so they can't be separated), and
// returns the command's exit code once it finishes.
//
// The exit code is recovered by appending a sentinel echo after the
// command; the sentinel line is parsed out of the stream and never shown.
func runExec(wsURL, token, command string) (int, error) {
	sentinel := fmt.Sprintf("__FUTROU_EXIT_%d__", rand.Int63())

	conn, err := dialShellWithRetry(wsURL, token)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	payload := command + fmt.Sprintf("; echo %s:$?\n", sentinel)
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte(payload)); err != nil {
		return 0, fmt.Errorf("sending command: %w", err)
	}

	code, err := pumpExec(conn, sentinel)
	if err != nil {
		return 0, err
	}
	return code, nil
}

// pumpExec reads the shell's output stream until it finds a line containing
// "sentinel:<exit code>", writing everything else to stdout as it arrives.
// It returns the parsed exit code.
func pumpExec(conn *websocket.Conn, sentinel string) (int, error) {
	var pending strings.Builder

	// A command may be silent for minutes; only a dead connection ends it.
	extend, stopPings := keepConnAlive(conn, shellPingInterval, shellDeadAfter)
	defer stopPings()

	flushLine := func(line string) {
		// The shell service's own greeting is not the command's output (it would break `exec | jq`).
		if text := strings.TrimSpace(utils.StripAnsi(line)); strings.HasPrefix(text, "Connecting to remote shell") || strings.HasPrefix(text, "✓ Connected to ") {
			return
		}
		fmt.Fprintln(os.Stdout, line)
	}

	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			return 0, fmt.Errorf("command did not complete: %w", err)
		}
		extend()
		if msgType != websocket.TextMessage && msgType != websocket.BinaryMessage {
			continue
		}

		pending.WriteString(string(data))
		buf := pending.String()

		for {
			idx := strings.IndexAny(buf, "\r\n")
			if idx < 0 {
				break
			}
			line := buf[:idx]
			rest := buf[idx+1:]
			// Collapse a \r\n pair.
			if idx+1 < len(buf) && buf[idx] == '\r' && buf[idx+1] == '\n' {
				rest = buf[idx+2:]
			}

			if code, ok := parseSentinelLine(line, sentinel); ok {
				if rem := strings.TrimRight(rest, "\r\n"); rem != "" {
					flushLine(rem)
				}
				return code, nil
			}

			flushLine(line)
			buf = rest
		}
		pending.Reset()
		pending.WriteString(buf)
	}
}

// parseSentinelLine checks whether line is "<sentinel>:<exit code>" and
// returns the parsed code.
func parseSentinelLine(line, sentinel string) (int, bool) {
	prefix := sentinel + ":"
	idx := strings.Index(line, prefix)
	if idx < 0 {
		return 0, false
	}
	rest := line[idx+len(prefix):]
	rest = strings.TrimSpace(rest)
	code, err := strconv.Atoi(rest)
	if err != nil {
		return 0, false
	}
	return code, true
}

// sizingFields reads the --cpu and --ram flags that are set as request fields: CPU cores and memory in MB.
func sizingFields(c *cli.Context) (map[string]interface{}, error) {
	fields := map[string]interface{}{}
	if c.IsSet("cpu") {
		cpu, err := utils.ParseCPU(c.String("cpu"))
		if err != nil {
			return nil, fmt.Errorf("--cpu: %w", err)
		}
		fields["cpu"] = cpu
	}
	if c.IsSet("ram") {
		ram, err := utils.ParseMemoryMB(c.String("ram"))
		if err != nil {
			return nil, fmt.Errorf("--ram: %w", err)
		}
		fields["ram"] = ram
	}
	return fields, nil
}

// withServerletLinks prepares the rows of a serverlet listing for the text output
// only (JSON is untouched): the smallest and largest number of instances are one
// value, "1/3"; the mounts are "storage:/path" and the networks are names, each
// comma separated. The API gives IDs, so the names of the storages and networks are
// looked up (only when a serverlet has any); an ID that has no name stays as it is.
func withServerletLinks(client *services.ApiClient, query string, rows []interface{}) {
	var storages, networks map[string]string
	names := func(path string) map[string]string {
		var items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		found := map[string]string{}
		if _, err := client.RequestInto("GET", path+query, nil, &items); err == nil {
			for _, item := range items {
				found[item.ID] = item.Name
			}
		}
		return found
	}
	for _, row := range rows {
		serverlet, ok := row.(map[string]interface{})
		if !ok {
			continue
		}
		low, lowOK := serverlet["minInstances"].(float64)
		high, highOK := serverlet["maxInstances"].(float64)
		if lowOK && highOK {
			serverlet["minMaxInstances"] = fmt.Sprintf("%g/%g", low, high)
		}
		if mounts, _ := serverlet["mounts"].(map[string]interface{}); len(mounts) > 0 {
			if storages == nil {
				storages = names("/v2/storages")
			}
			var parts []string
			for id, path := range mounts {
				name := storages[id]
				if name == "" {
					name = id
				}
				parts = append(parts, fmt.Sprintf("%s:%v", name, path))
			}
			sort.Strings(parts)
			serverlet["mountList"] = strings.Join(parts, ", ")
		}
		if list, _ := serverlet["networks"].([]interface{}); len(list) > 0 {
			if networks == nil {
				networks = names("/v2/networks")
			}
			var parts []string
			for _, entry := range list {
				id := fmt.Sprint(entry)
				if name := networks[id]; name != "" {
					id = name
				}
				parts = append(parts, id)
			}
			sort.Strings(parts)
			serverlet["networkList"] = strings.Join(parts, ", ")
		}
	}
}
