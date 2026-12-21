package commands

import (
	"os"
	"sync"
	"time"
)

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
