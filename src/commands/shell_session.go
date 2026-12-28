package commands

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/urfave/cli/v2"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/utils"
)

// A resumable shell lives on its node by itself: after a lost connection the CLI dials again with the
// session's id and gets the same shell, with its programs, variables and output. One nobody is
// connected to is kept for an hour (at most three of them for each serverlet or server).

// sessionAnnouncePrefix starts the node's first message of a connection to a session:
// ESC ] 7717 ; <session> ; new|resumed ; <output offset> ; <input bytes received> BEL.
const sessionAnnouncePrefix = "\x1b]7717;"

type sessionAnnouncement struct {
	session       string
	resumed       bool
	offset, input int64
}

func parseAnnouncement(s string) (sessionAnnouncement, bool) {
	body, ok := strings.CutPrefix(s, sessionAnnouncePrefix)
	if !ok {
		return sessionAnnouncement{}, false
	}
	body, ok = strings.CutSuffix(body, "\x07")
	fields := strings.Split(body, ";")
	if !ok || len(fields) != 4 || !isSessionId(fields[0]) {
		return sessionAnnouncement{}, false
	}
	offset, errOffset := strconv.ParseInt(fields[2], 10, 64)
	input, errInput := strconv.ParseInt(fields[3], 10, 64)
	if errOffset != nil || errInput != nil {
		return sessionAnnouncement{}, false
	}
	return sessionAnnouncement{fields[0], fields[1] == "resumed", offset, input}, true
}

func isSessionId(s string) bool {
	return len(s) == 32 && strings.Trim(s, "0123456789abcdef") == ""
}

// shellState is the session a terminal is connected to.
type shellState struct {
	session  string // empty until the node names it, and with a node without sessions
	received int64  // bytes of its output that reached this terminal
	attach   bool   // joined with --attach: leaving keeps the shell, and only this shell will do
	target   shellTarget
	modes    *utils.TermModes // what the remote switched on in this terminal; shared with the guard that gives it back
}

// termModes is what the remote switched on in the terminal, followed for the whole session.
func (s *shellState) termModes() *utils.TermModes {
	if s.modes == nil {
		s.modes = &utils.TermModes{}
	}
	return s.modes
}

// dialURL is the shell's URL asking for a new session, or for the one the terminal had.
func (s *shellState) dialURL(wsURL string) string {
	u, err := url.Parse(wsURL)
	if err != nil {
		return wsURL // the dial reports it
	}
	query := u.Query()
	if s.session == "" {
		query.Set("session", "new")
	} else {
		query.Set("session", s.session)
		query.Set("redraw", "1")
		if s.received > 0 {
			query.Set("offset", strconv.FormatInt(s.received, 10))
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

// attachHint says how to come back to the shell; empty when there is nothing to come back to.
func (s *shellState) attachHint() string {
	if s.session == "" || s.target.resource == "" {
		return ""
	}
	return fmt.Sprintf("The shell is kept for 1 hour: futrou %s shell --attach %s", s.target.kind, s.target.shellId(s.session))
}

// shellTarget is what a shell is a shell of.
type shellTarget struct {
	kind     string // "serverlet" or "server"
	resource string
	instance string
}

// shellId names a session together with what it is a shell of: <resource>[.<instance>].<session>.
func (t shellTarget) shellId(session string) string {
	if t.instance != "" {
		return t.resource + "." + t.instance + "." + session
	}
	return t.resource + "." + session
}

func parseShellId(kind, id string) (shellTarget, string, error) {
	parts := strings.Split(strings.TrimSpace(id), ".")
	invalid := usageErr("%q is not a %s shell ID (as printed by `futrou %s shell --detached`)", id, kind, kind)
	if len(parts) < 2 || len(parts) > 3 || !isSessionId(parts[len(parts)-1]) {
		return shellTarget{}, "", invalid
	}
	for _, part := range parts[:len(parts)-1] {
		if !utils.IsUuid(part) {
			return shellTarget{}, "", invalid
		}
	}
	target := shellTarget{kind: kind, resource: parts[0]}
	if len(parts) == 3 {
		target.instance = parts[1]
	}
	return target, parts[len(parts)-1], nil
}

func shellSessionFlags() []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{Name: "detached", Usage: "Start a shell, leave it running and print its shell ID"},
		&cli.StringFlag{Name: "attach", Usage: "Connect to the shell with this shell ID"},
	}
}

// shellAction opens, creates or joins a shell, as the flags say.
func shellAction(c *cli.Context, kind string,
	resolve func(*apiclient.ApiClient) (shellTarget, error),
	address func(*apiclient.ApiClient, shellTarget) (string, error),
) error {
	attach := c.String("attach")
	if attach != "" && c.Bool("detached") {
		return usageErr("use --detached or --attach, not both")
	}
	state := &shellState{}
	if attach != "" {
		target, session, err := parseShellId(kind, attach)
		if err != nil {
			return err
		}
		state.attach, state.session, state.target = true, session, target
	}
	client, err := requireAuth(c)
	if err != nil {
		return err
	}
	if attach == "" {
		if state.target, err = resolve(client); err != nil {
			return err
		}
	}
	wsURL, err := address(client, state.target)
	if err != nil {
		return err
	}
	if !c.Bool("detached") {
		return runShell(wsURL, client.ApiToken(), state)
	}
	session, err := createDetachedShell(wsURL, client.ApiToken())
	if err != nil {
		return err
	}
	shellId := state.target.shellId(session)
	if isJSON(c) {
		return printJSON(map[string]string{"shellId": shellId})
	}
	fmt.Printf("✓ Shell started\nshellId: %s\n\nAttach with: futrou %s shell --attach %s\nIt is kept for 1 hour while nobody is attached.\n", shellId, kind, shellId)
	return nil
}

var errShellGone = errors.New("that shell has ended (it exited, or nobody attached to it for an hour)")

// detachedStartWait bounds the wait for a detached shell: a hibernated serverlet is woken first.
var detachedStartWait = 2 * time.Minute

// createDetachedShell starts a shell, leaves it running with nobody connected and returns its session.
func createDetachedShell(wsURL, token string) (string, error) {
	state := &shellState{}
	conn, err := dialShellWithRetry(state.dialURL(wsURL), token)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(detachedStartWait))
	var said []byte
	opened := false
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			if reason := strings.TrimSpace(utils.StripAnsi(string(said))); reason != "" {
				return "", errors.New(strings.TrimPrefix(reason, "✗ "))
			}
			return "", fmt.Errorf("the shell did not start: %w", err)
		}
		text := string(data)
		if a, ok := parseAnnouncement(text); ok {
			state.session = a.session
			opened = true
			continue
		}
		if opened {
			break // its first output: it runs
		}
		if isCloudNotice(text) {
			if strings.Contains(text, "✗ ") {
				said = append(said, data...)
			}
			continue
		}
		// a node without sessions: its shell is ended rather than left behind
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		return "", errors.New("this server does not support detached shells yet (upgrade Nasua)")
	}
	// anything but a normal close leaves the shell running
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "detach"), time.Now().Add(time.Second))
	return state.session, nil
}
