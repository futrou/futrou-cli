package commands

import (
	"fmt"
	"futrou-cli/src/utils"
	"math/rand"
	"os"
	"strconv"
	"strings"

	"github.com/gorilla/websocket"
	"github.com/urfave/cli/v2"
)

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
