package utils

import (
	"bytes"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/term"
)

// fakeRaw is a RawTerminal whose terminal settings and exit are recorded.
type fakeRaw struct {
	*RawTerminal
	out      *bytes.Buffer
	restored atomic.Int32
	exited   chan int
}

func newFakeRaw() *fakeRaw {
	f := &fakeRaw{out: &bytes.Buffer{}, exited: make(chan int, 1)}
	f.RawTerminal = newRawTerminal(7, f.out, &TermModes{}, &term.State{})
	f.restore = func(fd int, state *term.State) error {
		if fd != 7 || state == nil {
			panic("the terminal is restored with the state it had")
		}
		f.restored.Add(1)
		return nil
	}
	f.exit = func(code int) { f.exited <- code }
	return f
}

func TestRawTerminalRestoreGivesTheTerminalBackOnce(t *testing.T) {
	f := newFakeRaw()
	f.Restore()
	f.Restore()
	if f.restored.Load() != 1 {
		t.Fatalf("the settings were restored %d times, want once", f.restored.Load())
	}
}

func TestRawTerminalRestoreUndoesWhatTheRemoteSwitchedOn(t *testing.T) {
	f := newFakeRaw()
	f.modes.Feed([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h\x1b[?25l\x1b[?2004h htop screen\r\n"))
	f.Restore()
	got := f.out.String()
	for _, want := range []string{"\x1b[?1049l", "\x1b[?1000l", "\x1b[?1006l", "\x1b[?25h", "\x1b[?2004l", "\x1b[0m"} {
		if !strings.Contains(got, want) {
			t.Errorf("the terminal was not given %q: %q", want, got)
		}
	}
	f.out.Reset()
	f.Restore()
	if f.out.Len() != 0 {
		t.Fatalf("a second Restore writes nothing: %q", f.out.String())
	}
}

func TestRawTerminalRestoreChangesNothingTheRemoteLeftAlone(t *testing.T) {
	f := newFakeRaw()
	f.modes.Feed([]byte("plain output\r\n"))
	f.Restore()
	if f.out.String() != "\x1b[0m" {
		t.Fatalf("only the attributes are reset when no mode was touched, got %q", f.out.String())
	}
}

func TestRawTerminalRestoreStartsAFreshLine(t *testing.T) {
	for name, tc := range map[string]struct {
		output string
		want   bool // a line break is written
	}{
		"nothing was written":        {"", false},
		"a line ended":               {"done\r\n", false},
		"a prompt is on the line":    {"user@host:~$ ", true},
		"cut in the middle of text":  {"Reconnecting (3/3)... giving up", true},
		"the last byte is a newline": {"a\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRaw()
			f.modes.Feed([]byte(tc.output))
			f.Restore()
			if got := strings.HasSuffix(f.out.String(), "\r\n"); got != tc.want {
				t.Fatalf("line break written = %v, want %v (%q)", got, tc.want, f.out.String())
			}
		})
	}
}

// A panic prints its stack trace; in raw mode that is unreadable, so the terminal comes back first.
func TestRawTerminalRecoverRestoresBeforeThePanicGoesOn(t *testing.T) {
	f := newFakeRaw()
	var recovered interface{}
	func() {
		defer func() { recovered = recover() }()
		defer f.Recover()
		panic("boom")
	}()
	if recovered != "boom" || f.restored.Load() != 1 {
		t.Fatalf("panic = %v, restored %d times", recovered, f.restored.Load())
	}
	// no panic, nothing to do
	g := newFakeRaw()
	func() { defer g.Recover() }()
	if g.restored.Load() != 0 {
		t.Fatal("a command that returns normally restores the terminal itself")
	}
}

func TestRawTerminalExitNowRestoresThenExits(t *testing.T) {
	f := newFakeRaw()
	f.ExitNow(130)
	if code := <-f.exited; code != 130 || f.restored.Load() != 1 {
		t.Fatalf("exit code %d, restored %d times", code, f.restored.Load())
	}
}

func TestEnterRawTerminalFailsOnSomethingThatIsNoTerminal(t *testing.T) {
	var out bytes.Buffer
	if _, err := EnterRawTerminal(-1, &out, nil); err == nil {
		t.Fatal("a file descriptor that is no terminal cannot be put in raw mode")
	}
}
