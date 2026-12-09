package utils

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"futrou-cli/src/logger"

	"golang.org/x/term"
)

// IsTerminal reports whether w is an interactive terminal.
func IsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// HumanBytes writes a size as 1.5 MiB.
func HumanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

type transferFile struct {
	path       string
	size, sent int64
}

// TransferProgress shows a transfer. On an interactive terminal one line is
// redrawn with what is done so far: the files, the size, the percentage and the
// speed (the files go in archives, many at once, so a line for every file would
// only be noise). Otherwise a line is printed for every tenth of the files.
// With --debug every file is shown, with its own progress and a line when it is
// done. All methods are safe to call from several goroutines.
type TransferProgress struct {
	w           io.Writer
	interactive bool

	mu         sync.Mutex
	verbose    bool // --debug: every file is shown
	start      time.Time
	files      int
	done       int
	total      int64
	sent       int64
	active     []*transferFile
	drawnLines int
	lastDraw   time.Time
	frame      int // of the spinner of the live line
	step       int // the last tenth of the files reported on a terminal that is not interactive
}

// NewTransferProgress shows transfers on w; interactive draws the live batch.
func NewTransferProgress(w io.Writer, interactive bool) *TransferProgress {
	return &TransferProgress{w: w, interactive: interactive}
}

// spinnerFrames are the frames of the spinner of the live line of an upload.
var spinnerFrames = []string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}

const maxPathWidth = 56

func shorten(path string) string {
	if len(path) <= maxPathWidth {
		return path
	}
	return "…" + path[len(path)-maxPathWidth+1:]
}

func percent(sent, total int64) int {
	if total <= 0 {
		return 100
	}
	if sent > total {
		sent = total
	}
	return int(sent * 100 / total)
}

// speed is the average speed of the transfer so far, "33.9 Mbps", or "" when it is too early to tell.
func (d *TransferProgress) speed() string {
	elapsed := time.Since(d.start).Seconds()
	if d.start.IsZero() || elapsed < 0.3 || d.sent <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1f Mbps", float64(d.sent)*8/1e6/elapsed)
}

// summary is the line of the progress: "153/545 files · 8.2 MiB / 17.8 MiB · 46% · 33.9 Mbps".
func (d *TransferProgress) summary() string {
	pct := percent(d.sent, d.total)
	if d.total == 0 && d.files > 0 {
		pct = d.done * 100 / d.files
	}
	text := fmt.Sprintf("%d/%d files · %s / %s · %d%%", d.done, d.files, HumanBytes(d.sent), HumanBytes(d.total), pct)
	if speed := d.speed(); speed != "" {
		text += " · " + speed
	}
	return text
}

// finished is the line when the transfer is done: "Uploaded 545 files · 25.4 MiB in 4.2s · 46.8 Mbps".
func (d *TransferProgress) finished() string {
	text := fmt.Sprintf("Uploaded %s · %s", plural(d.done, "file"), HumanBytes(d.sent))
	if !d.start.IsZero() {
		if elapsed := time.Since(d.start); elapsed >= 100*time.Millisecond {
			text += " in " + HumanDuration(elapsed)
		}
	}
	if speed := d.speed(); speed != "" {
		text += " · " + speed
	}
	return text
}

// HumanDuration writes a duration rounded to what a person reads: 850ms, 4.2s,
// 42s, 1m 12s, 1h 5m.
func HumanDuration(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return "<1ms"
	case d < time.Second:
		ms := d.Milliseconds()
		if ms >= 100 {
			ms = (ms + 5) / 10 * 10 // 853ms is 850ms
		}
		return fmt.Sprintf("%dms", ms)
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()+0.5))
	case d < time.Hour:
		secs := int(d.Seconds() + 0.5)
		return fmt.Sprintf("%dm %ds", secs/60, secs%60)
	}
	mins := int(d.Minutes() + 0.5)
	return fmt.Sprintf("%dh %dm", mins/60, mins%60)
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// totalLine is the line below the files of a --debug transfer.
func (d *TransferProgress) totalLine() string { return "total " + d.summary() }

// clear erases the live block drawn last.
func (d *TransferProgress) clear() {
	if d.drawnLines > 0 {
		fmt.Fprintf(d.w, "\033[%dA\r\033[J", d.drawnLines)
		d.drawnLines = 0
	}
}

func (d *TransferProgress) draw() {
	d.clear()
	if d.files == 0 {
		return
	}
	d.lastDraw = time.Now()
	if !d.verbose {
		d.frame++
		fmt.Fprintf(d.w, "  %s Uploading %s\n", spinnerFrames[d.frame%len(spinnerFrames)], d.summary())
		d.drawnLines = 1
		return
	}
	for _, f := range d.active {
		fmt.Fprintf(d.w, "  ↑ %-*s %3d%%\n", maxPathWidth, shorten(f.path), percent(f.sent, f.size))
	}
	fmt.Fprintf(d.w, "  %s\n", d.totalLine())
	d.drawnLines = len(d.active) + 1
}

// Working shows a step that is running ("Deleting 46 files…") with a spinner on
// a terminal, until the next message or step; an empty text ends it. Elsewhere
// the message that follows the step is all there is.
func (d *TransferProgress) Working(text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.interactive {
		return
	}
	if text == "" {
		logger.StopLoader()
		return
	}
	logger.StartLoader(text + "…")
}

// Message prints a line that is not a file.
func (d *TransferProgress) Message(text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.interactive {
		logger.StopLoader()
		drawn := d.drawnLines > 0
		d.clear()
		fmt.Fprintln(d.w, text)
		if drawn {
			d.draw()
		}
		return
	}
	fmt.Fprintln(d.w, text)
}

// Begin says how many files and bytes will be sent.
func (d *TransferProgress) Begin(files int, bytes int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.files, d.total, d.done, d.sent, d.active, d.step = files, bytes, 0, 0, nil, 0
	d.verbose, d.start = logger.DebugEnabled(), time.Now()
	if d.interactive {
		logger.StopLoader() // a step that was running is over
	}
	if files > 0 && !d.interactive {
		fmt.Fprintf(d.w, "Uploading %s, %s\n", plural(files, "file"), HumanBytes(bytes))
	}
}

// FileStart is called when a file begins to be sent.
func (d *TransferProgress) FileStart(path string, size int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.interactive {
		if d.verbose {
			fmt.Fprintf(d.w, "uploading %s\n", path)
		}
		return
	}
	d.active = append(d.active, &transferFile{path: path, size: size})
	d.draw()
}

// FileBytes reports bytes of a file just sent.
func (d *TransferProgress) FileBytes(path string, n int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sent += n
	for _, f := range d.active {
		if f.path == path {
			f.sent += n
		}
	}
	if d.interactive && time.Since(d.lastDraw) > 100*time.Millisecond {
		d.draw()
	}
}

// FileDone is called when a file was sent.
func (d *TransferProgress) FileDone(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.done++
	if !d.interactive {
		if d.verbose {
			fmt.Fprintf(d.w, "uploaded %s: %d/%d files, %d%% (%s / %s)\n", path, d.done, d.files, percent(d.sent, d.total), HumanBytes(d.sent), HumanBytes(d.total))
		} else if tenth := d.done * 10 / d.files; tenth > d.step || d.done == d.files {
			d.step = tenth
			if d.done == d.files {
				fmt.Fprintf(d.w, "%s\n", d.finished())
			} else {
				fmt.Fprintf(d.w, "Uploading %s\n", d.summary())
			}
		}
		return
	}
	for i, f := range d.active {
		if f.path == path {
			d.sent += f.size - f.sent // a file that sent less than its size still counts as whole
			d.active = append(d.active[:i], d.active[i+1:]...)
			break
		}
	}
	d.clear()
	if d.verbose {
		fmt.Fprintf(d.w, "  ✓ %s\n", shorten(path))
	}
	d.draw()
}

// End is called when all files were sent, or the transfer stopped.
func (d *TransferProgress) End() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.interactive {
		d.clear()
		if d.files > 0 {
			if d.verbose {
				fmt.Fprintf(d.w, "  %s\n", d.totalLine())
			} else {
				fmt.Fprintf(d.w, "  ✓ %s\n", d.finished())
			}
		}
	}
	d.active = nil
}
