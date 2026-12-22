//go:build linux

package commands

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/sys/unix"
)

// ptyTerminal is a real terminal (a pseudo-terminal) the shell runs in: stdin and stdout of the test are its slave
// side, so the terminal settings and everything printed to it are the ones a user's terminal would get.
type ptyTerminal struct {
	t      *testing.T
	master *os.File
	slave  *os.File
	mu     sync.Mutex
	output bytes.Buffer
}

func openPTY(t *testing.T) *ptyTerminal {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal here: %v", err)
	}
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		master.Close()
		t.Skipf("cannot unlock the pseudo-terminal: %v", err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		master.Close()
		t.Skipf("cannot name the pseudo-terminal: %v", err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		t.Skipf("cannot open the pseudo-terminal: %v", err)
	}
	p := &ptyTerminal{t: t, master: master, slave: slave}
	go func() { // everything the terminal would show
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			p.mu.Lock()
			p.output.Write(buf[:n])
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = slave, slave
	t.Cleanup(func() {
		os.Stdin, os.Stdout = stdin, stdout
		slave.Close()
		master.Close()
	})
	return p
}

// shown is what the terminal has printed so far.
func (p *ptyTerminal) shown() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.output.String()
}

// waitFor waits until the terminal has printed text.
func (p *ptyTerminal) waitFor(text string) {
	p.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(p.shown(), text) {
		if time.Now().After(deadline) {
			p.t.Fatalf("the terminal never showed %q, only %q", text, p.shown())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// type_ writes what the user types.
func (p *ptyTerminal) type_(text string) {
	if _, err := p.master.WriteString(text); err != nil {
		p.t.Fatal(err)
	}
}

// cooked reports whether the terminal is in its normal line mode: input is echoed and edited by the terminal.
func (p *ptyTerminal) cooked() bool {
	termios, err := unix.IoctlGetTermios(int(p.slave.Fd()), unix.TCGETS)
	if err != nil {
		p.t.Fatal(err)
	}
	return termios.Lflag&unix.ICANON != 0 && termios.Lflag&unix.ECHO != 0 && termios.Lflag&unix.ISIG != 0
}

// assertGivenBack checks what a user needs after a shell ended, whichever way: the terminal is in line mode again,
// what the remote switched on (htop's screen, mouse reports, a hidden cursor) is switched off, and the cursor is on a
// fresh line for the prompt and the error that follow.
func (p *ptyTerminal) assertGivenBack() {
	p.t.Helper()
	if !p.cooked() {
		p.t.Error("the terminal is still in raw mode: it echoes nothing and Ctrl+C does nothing")
	}
	// the slave's output reaches the master asynchronously
	time.Sleep(30 * time.Millisecond)
	shown := p.shown()
	for _, undo := range []string{"\x1b[?1049l", "\x1b[?1000l", "\x1b[?25h", "\x1b[?2004l"} {
		on := strings.LastIndex(shown, strings.Replace(undo, "l", "h", 1))
		if strings.Contains(undo, "25") { // the cursor is hidden with l and shown with h
			on = strings.LastIndex(shown, "\x1b[?25l")
		}
		if on >= 0 && strings.LastIndex(shown, undo) < on {
			p.t.Errorf("%q was switched on and not off again: %q", undo, shown)
		}
	}
	// the resets that follow the last line are escape sequences: they do not move the cursor
	if text := escapeSequence.ReplaceAllString(shown, ""); !strings.HasSuffix(text, "\r\n") {
		p.t.Errorf("the cursor is not on a fresh line: %q", text[max(0, len(text)-60):])
	}
}

// escapeSequence matches the control sequences a terminal does not print.
var escapeSequence = regexp.MustCompile("\x1b\\[[0-9;?<>]*[a-zA-Z]")

// What a full-screen program such as htop switches on.
const fullScreen = htopScreen

func TestShellGivesTheTerminalBackWhenTheConnectionKeepsDropping(t *testing.T) {
	fastShellTimes(t)
	pty := openPTY(t)
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte(fullScreen+"htop is running"))
		dropped(conn)
	}) // every later connection closes at once
	err := runShell(s.url(), "tok", &shellState{})
	if err == nil || !strings.Contains(err.Error(), "giving up") {
		t.Fatalf("err = %v, want it to give up", err)
	}
	pty.assertGivenBack()
}

func TestShellGivesTheTerminalBackWhenTheServerletIsNotStarted(t *testing.T) {
	fastShellTimes(t)
	pty := openPTY(t)
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte(fullScreen+"htop is running"))
		conn.WriteMessage(websocket.BinaryMessage, []byte("\x1b[31m✗ the serverlet is stopped, start it first\x1b[0m\r\n"))
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4000, "remote error"), time.Now().Add(time.Second))
	})
	runShell(s.url(), "tok", &shellState{})
	pty.assertGivenBack()
	pty.waitFor("start it first")
}

func TestShellGivesTheTerminalBackAfterATypedExit(t *testing.T) {
	fastShellTimes(t)
	pty := openPTY(t)
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte(fullScreen))
		conn.ReadMessage() // the typed exit
		conn.WriteMessage(websocket.BinaryMessage, []byte("logout\r\n"))
		finished(conn)
	})
	done := make(chan error, 1)
	go func() { done <- runShell(s.url(), "tok", &shellState{}) }()
	time.Sleep(50 * time.Millisecond)
	pty.type_("exit\r")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	pty.assertGivenBack()
}

// The second Ctrl+C while the first is still closing the connection ends the process at once. It used to panic
// (a terminal restore without a state), in raw mode: nothing was echoed any more and the stack trace was unreadable.
func TestShellGivesTheTerminalBackWhenCtrlCIsPressedAgainWhileClosing(t *testing.T) {
	fastShellTimes(t)
	pty := openPTY(t)
	exited := recordExit(t)
	release := make(chan struct{})
	s := newReconnectServer(t, func(conn *websocket.Conn) {
		conn.WriteMessage(websocket.BinaryMessage, []byte(fullScreen+"htop is running"))
		<-release // never answers the close
	})
	done := make(chan error, 1)
	go func() { done <- runShell(s.url(), "tok", &shellState{}) }()
	pty.waitFor("htop is running")
	pty.type_("\x03\x03") // the first pair starts closing
	time.Sleep(60 * time.Millisecond)
	pty.type_("\x03\x03") // the second does not wait
	deadline := time.Now().Add(3 * time.Second)
	for atomic.LoadInt32(exited) != 130 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := atomic.LoadInt32(exited); got != 130 {
		t.Fatalf("exit code = %d, want 130", got)
	}
	pty.assertGivenBack() // at the moment the process would end
	close(release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the session did not end once the connection was gone")
	}
}

// A kill (SIGTERM, SIGHUP when the terminal window is closed) cannot be caught by the remote shell: the terminal
// must be given back before the process ends.
func TestShellGivesTheTerminalBackWhenTheProcessIsKilled(t *testing.T) {
	for sig, want := range map[syscall.Signal]int32{syscall.SIGTERM: 143, syscall.SIGHUP: 129} {
		t.Run(sig.String(), func(t *testing.T) {
			fastShellTimes(t)
			pty := openPTY(t)
			exited := recordExit(t)
			release := make(chan struct{})
			s := newReconnectServer(t, func(conn *websocket.Conn) {
				conn.WriteMessage(websocket.BinaryMessage, []byte(fullScreen+"htop is running"))
				<-release
			})
			done := make(chan error, 1)
			go func() { done <- runShell(s.url(), "tok", &shellState{}) }()
			pty.waitFor("htop is running")
			time.Sleep(20 * time.Millisecond)
			syscall.Kill(syscall.Getpid(), sig)
			deadline := time.Now().Add(3 * time.Second)
			for atomic.LoadInt32(exited) != want && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if got := atomic.LoadInt32(exited); got != want {
				t.Fatalf("exit code = %d, want %d", got, want)
			}
			pty.assertGivenBack()
			close(release)
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("the session did not end")
			}
		})
	}
}

// exec prints what the command prints to the terminal as it is: a full-screen program must not leave the terminal in
// its screen mode, the cursor hidden or mouse reports on.
func TestExecGivesTheTerminalBackAfterAFullScreenProgram(t *testing.T) {
	for name, tc := range map[string]struct {
		serve   func(conn *websocket.Conn, sentinel string)
		timeout time.Duration
	}{
		"it finishes": {func(c *websocket.Conn, s string) {
			c.WriteMessage(websocket.TextMessage, []byte(fullScreen+"screen\r\n"+s+":0\r\n"))
		}, 0},
		"it is cut off by the timeout": {func(c *websocket.Conn, s string) {
			c.WriteMessage(websocket.TextMessage, []byte(fullScreen+"screen\r\n"))
			time.Sleep(time.Second)
		}, 100 * time.Millisecond},
		"the connection drops": {func(c *websocket.Conn, s string) {
			c.WriteMessage(websocket.TextMessage, []byte(fullScreen+"screen\r\n"))
			dropped(c)
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			pty := openPTY(t)
			server := newShellServer(t, func(conn *websocket.Conn) {
				_, payload, err := conn.ReadMessage()
				if err != nil {
					return
				}
				sentinel := string(payload[strings.Index(string(payload), "__FUTROU_EXIT_"):])
				tc.serve(conn, sentinel[:strings.Index(sentinel, ":")])
			})
			runExecTimeout(server.wsURL(), "tok", "htop", tc.timeout)
			pty.waitFor("\x1b[?1049l")
			pty.assertGivenBackModes()
		})
	}
}

// assertGivenBackModes is assertGivenBack for a command that never put the terminal in raw mode.
func (p *ptyTerminal) assertGivenBackModes() {
	p.t.Helper()
	time.Sleep(30 * time.Millisecond)
	shown := p.shown()
	for _, off := range []string{"\x1b[?1049l", "\x1b[?1000l", "\x1b[?1006l", "\x1b[?25h", "\x1b[?2004l"} {
		if !strings.Contains(shown, off) {
			p.t.Errorf("the terminal was not given %q: %q", off, shown)
		}
	}
	if !p.cooked() {
		p.t.Error("exec must leave the terminal in line mode")
	}
}
