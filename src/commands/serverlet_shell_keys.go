package commands

import (
	"fmt"
	"futrou-cli/src/utils"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// shellKeys reads the keyboard for as long as the shell is used and sends it to the
// current connection, which changes when the connection is replaced. What is typed while
// there is no shell is kept and typed into the next one.
type shellKeys struct {
	mu            sync.Mutex
	conn          *websocket.Conn
	state         escapeState
	disconnecting bool
	forceExit     func(code int) // gives the terminal back and ends the process; nil: just ends it
	left          chan struct{}  // closed once the user typed "~."
	interrupted   chan struct{}  // gets a value when Ctrl+C is typed while there is no connection
	line          []byte         // what was typed on the current line, to notice "exit"
	exitTyped     time.Time      // when "exit", "logout" or Ctrl+D on an empty line was last sent
	lastCtrlC     time.Time      // when Ctrl+C was last typed on a live connection
	holding       bool           // there is no shell ready to type into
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
		// the terminal is given back by whoever put it in raw mode before the process ends
		if k.forceExit != nil {
			k.forceExit(130)
		} else {
			exitNow(130)
		}
		return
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
