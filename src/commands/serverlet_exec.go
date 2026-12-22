package commands

import (
	"errors"
	"fmt"
	"futrou-cli/src/utils"
	"io"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/urfave/cli/v2"
	"golang.org/x/term"
)

var execCommand = &cli.Command{
	Name:      "exec",
	Usage:     "Run a command in a serverlet and wait for it to exit",
	ArgsUsage: "<name|id> -- <command>",
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "instance", Usage: "Run in a specific instance ID instead of a random one"},
		execTimeoutFlag,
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
		timeout, err := execTimeout(c)
		if err != nil {
			return err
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

		return finishExec(runExecTimeout(wsURL, client.ApiToken(), command, timeout))
	},
}

// execTimeoutFlag is --timeout of serverlet exec and server exec.
var execTimeoutFlag = &cli.DurationFlag{Name: "timeout", Usage: "Give up and exit with 124 when the command has not finished after this long, e.g. 30s or 5m (default: wait for it)"}

// execTimeout is the --timeout of an exec command: none (0) unless given, never negative.
func execTimeout(c *cli.Context) (time.Duration, error) {
	if c.Duration("timeout") < 0 {
		return 0, usageErr("--timeout must not be negative")
	}
	return c.Duration("timeout"), nil
}

// finishExec ends the process with the exit code of the command that ran (124 when it timed out) or
// returns why it did not run.
func finishExec(code int, err error) error {
	if errors.Is(err, errExecTimeout) {
		fmt.Fprintln(os.Stderr, "✗ "+err.Error())
		exitNow(execTimeoutCode)
		return nil
	}
	if err != nil {
		return err
	}
	exitNow(code)
	return nil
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

// errExecTimeout is what runExecTimeout returns when the command did not finish in time.
var errExecTimeout = errors.New("the command did not finish in time")

// execTimeoutCode is the exit code of a command that timed out, the one timeout(1) uses.
const execTimeoutCode = 124

// runExecTimeout connects to the shell WebSocket, runs command non-interactively,
// streams its combined stdout/stderr to the local terminal as it arrives
// (the remote PTY interleaves them, so they can't be separated), and
// returns the command's exit code once it finishes. A timeout above zero ends the
// connection and returns errExecTimeout when the command is still running after it.
//
// The exit code is recovered by echoing a sentinel on a line of its own after the
// command; the sentinel line is parsed out of the stream and never shown. It is a
// line of its own so that nothing the command ends with can swallow it: a comment
// (`ls # all`) would hide `; echo ...` and `cmd &; echo ...` is a syntax error.
func runExecTimeout(wsURL, token, command string, timeout time.Duration) (int, error) {
	sentinel := fmt.Sprintf("__FUTROU_EXIT_%d__", rand.Int63())

	conn, err := dialShellWithRetry(wsURL, token)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	// What the command prints goes to the terminal as it is, so a program that switches the terminal's modes
	// (htop, less, vim: the alternate screen, mouse reports) would leave them on. They are undone when exec ends,
	// however it ends: it finishes, times out, fails, or is stopped with Ctrl+C or a kill.
	modes := &utils.TermModes{}
	if terminal, done := execTerminal(); terminal != nil {
		defer done()
		defer func() { _, _ = terminal.Write(modes.Reset()) }()
		defer utils.ResetModesOnSignals(terminal, modes, exitNow)()
	}

	var timedOut atomic.Bool
	if timeout > 0 {
		timer := time.AfterFunc(timeout, func() {
			timedOut.Store(true)
			conn.Close()
		})
		defer timer.Stop()
	}

	payload := command + fmt.Sprintf("\necho %s:$?\n", sentinel)
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte(payload)); err != nil {
		if timedOut.Load() {
			return 0, fmt.Errorf("%w (%s)", errExecTimeout, timeout)
		}
		return 0, fmt.Errorf("sending command: %w", err)
	}

	code, err := pumpExec(conn, sentinel, modes)
	if err != nil {
		if timedOut.Load() {
			return 0, fmt.Errorf("%w (%s)", errExecTimeout, timeout)
		}
		return 0, err
	}
	return code, nil
}

// execTerminal is where the terminal sequences that undo what a command switched on go: the terminal exec prints
// to, or nil when its output goes to a file or a pipe (it is left exactly as the command printed it). Tests replace it.
// On Windows the console is asked to understand escape sequences first; done puts it back.
var execTerminal = func() (terminal io.Writer, done func()) {
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		return nil, nil
	}
	ok, restore := utils.EnableVirtualTerminal(os.Stdout)
	if !ok {
		return nil, nil // plain text only: a sequence would be printed as it is
	}
	return os.Stdout, restore
}

// pumpExec reads the shell's output stream until it finds a line containing
// "sentinel:<exit code>", writing everything else to stdout as it arrives.
// It returns the parsed exit code.
func pumpExec(conn *websocket.Conn, sentinel string, modes *utils.TermModes) (int, error) {
	var pending strings.Builder

	// A command may be silent for minutes; only a dead connection ends it.
	extend, stopPings := keepConnAlive(conn, shellPingInterval, shellDeadAfter)
	defer stopPings()

	printed := false
	flushLine := func(line string) {
		// The shell service's own greeting is not the command's output (it would break `exec | jq`).
		// It comes before anything else, so a command that prints such a line itself keeps it.
		if text := strings.TrimSpace(utils.StripAnsi(line)); !printed && isShellGreeting(text) {
			return
		}
		printed = true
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

		modes.Feed(data)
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

			if before, code, ok := splitSentinelLine(line, sentinel); ok {
				// the command's last output had no newline: it shares the line with the sentinel
				if before != "" {
					fmt.Fprint(os.Stdout, before)
				}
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

// isShellGreeting is a line the shell service prints when it connects: "Connecting to remote shell...",
// "Connecting to serverlet web...", "✓ Connected to server shell".
func isShellGreeting(text string) bool {
	for _, prefix := range []string{"Connecting to remote shell", "Connecting to serverlet ", "Connecting to server ", "✓ Connected to "} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// splitSentinelLine checks whether line is "<sentinel>:<exit code>" and returns the parsed code, and what the line holds before
// the sentinel: the end of the command's output when that had no newline (`printf abc`).
func splitSentinelLine(line, sentinel string) (before string, code int, ok bool) {
	prefix := sentinel + ":"
	idx := strings.Index(line, prefix)
	if idx < 0 {
		return "", 0, false
	}
	rest := strings.TrimSpace(line[idx+len(prefix):])
	code, err := strconv.Atoi(rest)
	if err != nil {
		return "", 0, false
	}
	return line[:idx], code, true
}
