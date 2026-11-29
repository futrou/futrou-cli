package utils

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

// chunks gives each string to one Read, as a terminal delivers key presses.
type chunks struct {
	parts []string
	err   error // returned after the last part; io.EOF when nil
}

func (c *chunks) Read(p []byte) (int, error) {
	if len(c.parts) == 0 {
		if c.err != nil {
			return 0, c.err
		}
		return 0, io.EOF
	}
	n := copy(p, c.parts[0])
	c.parts = c.parts[1:]
	return n, nil
}

func choose(items []string, start int, keys ...string) (int, string, error) {
	var out bytes.Buffer
	index, err := Select(&chunks{parts: keys}, &out, SelectList{Title: "Pick", Items: items, Start: start})
	return index, out.String(), err
}

func TestSelectMovesWithTheKeysAndChoosesWithEnter(t *testing.T) {
	items := []string{"a", "b", "c"}
	const up, down = "\x1b[A", "\x1b[B"
	for name, tc := range map[string]struct {
		start int
		keys  []string
		want  int
	}{
		"enter takes the start":     {1, []string{"\r"}, 1},
		"newline is enter too":      {0, []string{"\n"}, 0},
		"down":                      {0, []string{down, "\r"}, 1},
		"up":                        {2, []string{up, "\r"}, 1},
		"down wraps to the top":     {2, []string{down, "\r"}, 0},
		"up wraps to the bottom":    {0, []string{up, "\r"}, 2},
		"application cursor keys":   {0, []string{"\x1bOB", "\x1bOB", "\x1bOA", "\r"}, 1},
		"j and k":                   {0, []string{"j", "j", "k", "\r"}, 1},
		"ctrl-n and ctrl-p":         {0, []string{"\x0e", "\x0e", "\x10", "\r"}, 1},
		"end and home":              {1, []string{"\x1b[F", "\r"}, 2},
		"home":                      {1, []string{"\x1b[H", "\r"}, 0},
		"keys in one read":          {0, []string{down + down + "\r"}, 2},
		"sequence split in two":     {0, []string{"\x1b[", "B", "\r"}, 1},
		"other keys are ignored":    {0, []string{"x", "\x1b[C", "\x1b[3~", " ", down, "\r"}, 1},
		"start below the list":      {-1, []string{"\r"}, 0},
		"start beyond the list":     {9, []string{"\r"}, 0},
		"keys after enter are left": {0, []string{"\r" + down}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			index, _, err := choose(items, tc.start, tc.keys...)
			if err != nil || index != tc.want {
				t.Fatalf("index = %d, %v; want %d", index, err, tc.want)
			}
		})
	}
}

func TestSelectCancels(t *testing.T) {
	for name, keys := range map[string][]string{
		"q":               {"q"},
		"escape":          {"\x1b"},
		"ctrl-c":          {"\x03"},
		"ctrl-d":          {"\x04"},
		"input ends":      {},
		"after moving":    {"\x1b[B", "q"},
		"escape after up": {"\x1b[A", "\x1b"},
	} {
		t.Run(name, func(t *testing.T) {
			_, out, err := choose([]string{"a", "b"}, 0, keys...)
			if !errors.Is(err, ErrSelectCancelled) {
				t.Fatalf("err = %v, want ErrSelectCancelled", err)
			}
			if !strings.HasSuffix(out, "\x1b[?25h") {
				t.Errorf("the cursor must be shown again: %q", out)
			}
		})
	}
}

func TestSelectReportsAReadError(t *testing.T) {
	broken := errors.New("terminal gone")
	var out bytes.Buffer
	_, err := Select(&chunks{err: broken}, &out, SelectList{Items: []string{"a"}})
	if !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasSuffix(out.String(), "\x1b[?25h") {
		t.Errorf("the cursor must be shown again: %q", out.String())
	}
}

func TestSelectNeedsItems(t *testing.T) {
	var out bytes.Buffer
	if _, err := Select(strings.NewReader("\r"), &out, SelectList{}); err == nil {
		t.Fatal("an empty list cannot be chosen from")
	}
	if out.Len() != 0 {
		t.Errorf("nothing should be drawn: %q", out.String())
	}
}

func TestSelectDrawsMarksTheCursorAndClearsAfterwards(t *testing.T) {
	_, out, err := choose([]string{"acme (default)", "beta"}, 0, "\x1b[B", "\r")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"\x1b[?25l", // hidden while choosing
		"Pick\r\n",
		"> acme (default)", "  beta\r\n", // first frame
		"  acme (default)\r\n", "> beta", // after moving down
		"\x1b[3A\r\x1b[J", // redrawn in place: title and two items
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%q", want, out)
		}
	}
	if !strings.HasSuffix(out, "\x1b[3A\r\x1b[J\x1b[?25h") {
		t.Errorf("the list must be removed and the cursor shown at the end: %q", out)
	}
	if strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Errorf("a raw terminal needs \\r\\n line ends: %q", out)
	}
}

func TestSelectScrollsAListThatIsTallerThanTheTerminal(t *testing.T) {
	items := []string{"w1", "w2", "w3", "w4", "w5"}
	var out bytes.Buffer
	down := "\x1b[B"
	index, err := Select(&chunks{parts: []string{down, down, down, "\r"}}, &out, SelectList{Title: "Pick", Items: items, Height: 4})
	if err != nil || index != 3 {
		t.Fatalf("index = %d, %v", index, err)
	}
	frames := strings.Split(out.String(), "\x1b[J")
	first, last := frames[0], frames[len(frames)-2]
	if !strings.Contains(first, "w1") || !strings.Contains(first, "w2") || strings.Contains(first, "w3") {
		t.Errorf("first frame should show the first two items: %q", first)
	}
	if !strings.Contains(first, "Pick (1/5)") {
		t.Errorf("a scrolled list should say where it is: %q", first)
	}
	if !strings.Contains(last, "> w4") || !strings.Contains(last, "w3") || strings.Contains(last, "w2") {
		t.Errorf("last frame should have scrolled to the cursor: %q", last)
	}
}

func TestSelectCutsLinesToTheWidthAndRemovesControlCharacters(t *testing.T) {
	var out bytes.Buffer
	_, err := Select(strings.NewReader("\r"), &out, SelectList{Title: "A very long title indeed", Items: []string{"evil\x1b[2J\nname-that-is-far-too-long"}, Width: 12})
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, "\x1b[2J") || strings.Contains(text, "evil\n") {
		t.Errorf("control characters of an item must not reach the terminal: %q", text)
	}
	for _, line := range []string{"A very lon…", "> evil[2Jn…"} {
		if !strings.Contains(text, line) {
			t.Errorf("want %q in %q", line, text)
		}
	}
}
