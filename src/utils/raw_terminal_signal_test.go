//go:build !windows

package utils

import (
	"bytes"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRawTerminalRestoreOnSignalsGivesTheTerminalBackAndExits(t *testing.T) {
	for sig, want := range map[syscall.Signal]int{syscall.SIGTERM: 128 + 15, syscall.SIGHUP: 128 + 1} {
		f := newFakeRaw()
		stop := f.RestoreOnSignals()
		if err := syscall.Kill(syscall.Getpid(), sig); err != nil {
			t.Fatal(err)
		}
		select {
		case code := <-f.exited:
			if code != want || f.restored.Load() != 1 {
				t.Fatalf("%v: exit code %d, restored %d times", sig, code, f.restored.Load())
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%v did not end the process", sig)
		}
		stop()
	}
}

func TestRawTerminalStopEndsTheSignalWatcher(t *testing.T) {
	f := newFakeRaw()
	stop := f.RestoreOnSignals()
	stop() // must not block or panic, and nothing happens without a signal
	time.Sleep(10 * time.Millisecond)
	if f.restored.Load() != 0 || len(f.exited) != 0 {
		t.Fatal("nothing happens until a signal arrives")
	}
}

func TestResetModesOnSignalsUndoesTheModesAndExits(t *testing.T) {
	var out bytes.Buffer
	var m TermModes
	m.Feed([]byte("\x1b[?1049h\x1b[?1000h"))
	exited := make(chan int, 1)
	stop := ResetModesOnSignals(&out, &m, func(code int) { exited <- code })
	defer stop()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-exited:
		if code != 128+15 || !strings.Contains(out.String(), "\x1b[?1049l") || !strings.Contains(out.String(), "\x1b[?1000l") {
			t.Fatalf("exit code %d, output %q", code, out.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the signal did not end the command")
	}
}
