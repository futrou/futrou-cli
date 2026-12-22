package utils

import (
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"golang.org/x/term"
)

// RawTerminal is a terminal in raw mode that is always given back: Restore puts the terminal settings back and undoes
// what the remote program left switched on in it (see TermModes), whichever way the command ends. A command that
// ends normally calls Restore; one that panics (Recover), is killed (RestoreOnSignals) or has to exit at once
// (Restore, then exit) leaves the terminal as it found it, which `reset` would otherwise be needed for.
type RawTerminal struct {
	fd    int
	out   io.Writer
	modes *TermModes

	vt        bool   // the terminal understands escape sequences: without it only plain text may be written
	restoreVT func() // puts the console mode back (Windows)

	mu    sync.Mutex
	saved *term.State // nil once restored

	restore func(fd int, state *term.State) error // replaced by tests
	exit    func(code int)                        // replaced by tests
}

// EnterRawTerminal puts the terminal fd in raw mode. out is where the terminal sequences go, and modes follows what the
// remote switches on in it (nil: nothing to undo).
func EnterRawTerminal(fd int, out io.Writer, modes *TermModes) (*RawTerminal, error) {
	saved, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	r := newRawTerminal(fd, out, modes, saved)
	if f, ok := out.(*os.File); ok {
		// cmd.exe and PowerShell in the classic console print escape sequences as text until asked to understand them
		r.vt, r.restoreVT = EnableVirtualTerminal(f)
	}
	return r, nil
}

func newRawTerminal(fd int, out io.Writer, modes *TermModes, saved *term.State) *RawTerminal {
	if modes == nil {
		modes = &TermModes{}
	}
	return &RawTerminal{fd: fd, out: out, modes: modes, saved: saved, vt: true, restoreVT: func() {}, restore: term.Restore, exit: os.Exit}
}

// SetExit sets how the process ends when a signal or ExitNow asks for it (os.Exit by default).
func (r *RawTerminal) SetExit(exit func(code int)) { r.exit = exit }

// Restore gives the terminal back: the settings it had, what the remote switched on undone and the cursor on a fresh
// line, so that what is printed next (an error, the shell prompt) does not land in the middle of the remote's last line.
// It does it once; calling it again, from a signal or after a panic, does nothing.
func (r *RawTerminal) Restore() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saved == nil {
		return
	}
	saved := r.saved
	r.saved = nil
	reset := r.modes.Reset()
	if r.vt {
		_, _ = r.out.Write(reset)
	}
	_ = r.restore(r.fd, saved)
	if !r.modes.AtLineStart() {
		_, _ = r.out.Write([]byte("\r\n"))
	}
	r.restoreVT()
}

// Recover is deferred by the command: when it panics, the terminal is given back before the stack trace is printed
// (in raw mode it would be unreadable), and the panic goes on.
func (r *RawTerminal) Recover() {
	if v := recover(); v != nil {
		r.Restore()
		panic(v)
	}
}

// RestoreOnSignals gives the terminal back and exits when the process is asked to end (SIGTERM, SIGHUP, SIGQUIT), which
// would otherwise leave it in raw mode. Ctrl+C is no signal in raw mode: it is a key the remote shell gets. stop undoes
// the handler.
func (r *RawTerminal) RestoreOnSignals() (stop func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-ch:
			r.Restore()
			code := 128
			if s, ok := sig.(syscall.Signal); ok {
				code += int(s)
			}
			r.exit(code)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}

// ResetModesOnSignals undoes what the remote switched on in the terminal and exits when the process is stopped (Ctrl+C,
// SIGTERM, SIGHUP, SIGQUIT), for a command that prints a remote program's output to a terminal that is not in raw mode,
// like exec. stop undoes the handler.
func ResetModesOnSignals(out io.Writer, modes *TermModes, exit func(code int)) (stop func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-ch:
			_, _ = out.Write(modes.Reset())
			code := 128
			if s, ok := sig.(syscall.Signal); ok {
				code += int(s)
			}
			exit(code)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}

// ExitNow gives the terminal back and ends the process with code, for the places that cannot wait for the command to
// return (a second Ctrl+C while the first is still closing the connection).
func (r *RawTerminal) ExitNow(code int) {
	r.Restore()
	r.exit(code)
}
