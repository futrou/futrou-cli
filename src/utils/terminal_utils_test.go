package utils

import (
	"bytes"
	"fmt"
	"futrou-cli/src/logger"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// debugOn shows every file of a transfer, as --debug does.
func debugOn(t *testing.T) {
	t.Helper()
	logger.SetLogLevel("debug")
	t.Cleanup(func() { logger.SetLogLevel("info") })
}

func TestPlainProgressPrintsAFilePerLineWithTheTotal(t *testing.T) {
	debugOn(t)
	var out bytes.Buffer
	p := NewTransferProgress(&out, false)
	p.Message("Created version v1")
	p.Begin(2, 200)
	p.FileStart("a.txt", 100)
	p.FileBytes("a.txt", 100)
	p.FileDone("a.txt")
	p.FileStart("b.txt", 100)
	p.FileBytes("b.txt", 100)
	p.FileDone("b.txt")
	p.End()
	text := out.String()
	for _, want := range []string{
		"Created version v1", "Uploading 2 files, 200 B", "uploading a.txt", "uploaded a.txt: 1/2 files, 50%", "uploading b.txt", "uploaded b.txt: 2/2 files, 100%",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "\033[") {
		t.Errorf("a plain output must have no escape codes: %q", text)
	}
}

func TestInteractiveProgressDrawsBatchesWithPercentagesAndATotal(t *testing.T) {
	debugOn(t)
	var out bytes.Buffer
	p := NewTransferProgress(&out, true)
	p.Begin(2, 200)
	p.FileStart("a.txt", 100)
	p.FileStart("b.txt", 100)
	p.FileBytes("a.txt", 50)
	p.FileDone("a.txt")
	p.FileBytes("b.txt", 100)
	p.FileDone("b.txt")
	p.End()
	text := out.String()
	for _, want := range []string{"↑ a.txt", "↑ b.txt", "✓ a.txt", "✓ b.txt", "total", "2/2 files", "\033["} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%q", want, text)
		}
	}
	if !strings.Contains(text, "100%") {
		t.Errorf("the total must reach 100%%: %q", text)
	}
}

func TestProgressWithNothingToSendPrintsNoTotal(t *testing.T) {
	var out bytes.Buffer
	p := NewTransferProgress(&out, true)
	p.Begin(0, 0)
	p.End()
	if out.Len() != 0 {
		t.Fatalf("output = %q", out.String())
	}
	out.Reset()
	p = NewTransferProgress(&out, false)
	p.Begin(0, 0)
	p.End()
	if out.Len() != 0 {
		t.Fatalf("plain output = %q", out.String())
	}
}

func TestProgressIsSafeFromManyGoroutines(t *testing.T) {
	for _, interactive := range []bool{true, false} {
		var out bytes.Buffer
		p := NewTransferProgress(&out, interactive)
		p.Begin(40, 4000)
		var wg sync.WaitGroup
		for i := 0; i < 40; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				name := string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".txt"
				p.FileStart(name, 100)
				for j := 0; j < 10; j++ {
					p.FileBytes(name, 10)
				}
				p.FileDone(name)
			}(i)
		}
		wg.Wait()
		p.End()
		if !strings.Contains(out.String(), "Uploaded 40 files") {
			t.Errorf("interactive=%v: the total must reach 40 files: %q", interactive, out.String())
		}
	}
}

func TestProgressShortensLongPaths(t *testing.T) {
	debugOn(t)
	var out bytes.Buffer
	p := NewTransferProgress(&out, true)
	long := strings.Repeat("dir/", 40) + "file.txt"
	p.Begin(1, 10)
	p.FileStart(long, 10)
	p.End()
	if strings.Contains(out.String(), long) || !strings.Contains(out.String(), "file.txt") || !strings.Contains(out.String(), "…") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestProgressZeroByteFileCountsAsDone(t *testing.T) {
	var out bytes.Buffer
	p := NewTransferProgress(&out, false)
	p.Begin(1, 0)
	p.FileStart("empty.txt", 0)
	p.FileDone("empty.txt")
	if !strings.Contains(out.String(), "Uploaded 1 file · 0 B") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestIsTerminalAndHumanBytes(t *testing.T) {
	if IsTerminal(&bytes.Buffer{}) {
		t.Error("a buffer is not a terminal")
	}
	f, err := os.CreateTemp(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if IsTerminal(f) {
		t.Error("a file is not a terminal")
	}
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 1536: "1.5 KiB", 5 << 20: "5.0 MiB", 3 << 30: "3.0 GiB"} {
		if got := HumanBytes(n); got != want {
			t.Errorf("HumanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestProgressShowsASummaryNotEveryFileWithoutDebug(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		var out bytes.Buffer
		p := NewTransferProgress(&out, interactive)
		p.Begin(40, 4000)
		for i := 0; i < 40; i++ {
			name := fmt.Sprintf("dir/file%d.txt", i)
			p.FileStart(name, 100)
			p.FileBytes(name, 100)
			p.FileDone(name)
		}
		p.End()
		text := out.String()
		if strings.Contains(text, "file7.txt") || strings.Contains(text, "uploading dir/") {
			t.Errorf("interactive=%v: a file of the transfer is shown without --debug:\n%s", interactive, text)
		}
		for _, want := range []string{"Uploaded 40 files · 3.9 KiB"} {
			if !strings.Contains(text, want) {
				t.Errorf("interactive=%v: output lacks %q:\n%q", interactive, want, text)
			}
		}
	}
}

func TestProgressSpeedAppearsOnceThereIsSomethingToMeasure(t *testing.T) {
	p := NewTransferProgress(&bytes.Buffer{}, false)
	p.Begin(1, 10<<20)
	p.sent = 5 << 20
	if p.speed() != "" {
		t.Fatalf("too early: %q", p.speed())
	}
	p.start = p.start.Add(-2 * time.Second)
	if got := p.speed(); !strings.HasSuffix(got, " Mbps") {
		t.Fatalf("speed = %q", got)
	}
}

func TestHumanDurationIsRoundedToWhatAPersonReads(t *testing.T) {
	for d, want := range map[time.Duration]string{
		200 * time.Microsecond:                        "<1ms",
		42 * time.Millisecond:                         "42ms",
		853 * time.Millisecond:                        "850ms",
		4234 * time.Millisecond:                       "4.2s",
		42600 * time.Millisecond:                      "43s",
		72 * time.Second:                              "1m 12s",
		59*time.Minute + 40*time.Second:               "59m 40s",
		65*time.Minute + 20*time.Second:               "1h 5m",
		3*time.Hour + 59*time.Minute + 40*time.Second: "4h 0m",
	} {
		if got := HumanDuration(d); got != want {
			t.Errorf("HumanDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestWorkingShowsAStepOnATerminalOnly(t *testing.T) {
	var out bytes.Buffer
	NewTransferProgress(&out, false).Working("Deleting 3 files")
	if out.Len() != 0 {
		t.Fatalf("a log shows the message that follows the step, not the step: %q", out.String())
	}
	p := NewTransferProgress(&out, true)
	p.Working("Deleting 3 files")
	p.Working("")
	p.Message("✓ Deleted 3 files")
	if !strings.Contains(out.String(), "✓ Deleted 3 files") {
		t.Fatalf("output = %q", out.String())
	}
}
