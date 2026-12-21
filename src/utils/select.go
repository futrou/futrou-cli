package utils

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// ErrSelectCancelled is returned by Select when the user leaves the list
// without choosing (q, Esc, Ctrl-C, Ctrl-D or the end of the input).
var ErrSelectCancelled = errors.New("selection cancelled")

// SelectList is a list to choose one item from with the keyboard.
type SelectList struct {
	Title string
	Items []string
	Start int // the item under the cursor at first
	// Width and Height are the size of the terminal, 0 when unknown: lines are
	// cut to the width, and a list taller than the terminal scrolls.
	Width, Height int
}

type selectKey int

const (
	keyNone selectKey = iota
	keyUp
	keyDown
	keyHome
	keyEnd
	keyEnter
	keyCancel
)

// selectKeys reads key presses from the bytes a raw terminal delivers.
type selectKeys struct {
	state int // 0 text, 1 after ESC, 2 inside an escape sequence
}

func (k *selectKeys) feed(b byte) selectKey {
	switch k.state {
	case 1:
		if b == '[' || b == 'O' {
			k.state = 2
			return keyNone
		}
		k.state = 0 // not a sequence: b is a key of its own
	case 2:
		if b < 0x40 || b > 0x7e {
			return keyNone // parameters of the sequence
		}
		k.state = 0
		switch b {
		case 'A':
			return keyUp
		case 'B':
			return keyDown
		case 'H':
			return keyHome
		case 'F':
			return keyEnd
		}
		return keyNone
	}
	switch b {
	case 0x1b:
		k.state = 1
	case '\r', '\n':
		return keyEnter
	case 'q', 0x03, 0x04:
		return keyCancel
	case 'k', 0x10: // Ctrl-P
		return keyUp
	case 'j', 0x0e: // Ctrl-N
		return keyDown
	}
	return keyNone
}

// Select draws list on out, lets the user move with the arrow keys (or j and k)
// and returns the index of the item chosen with Enter. in must deliver keys as
// they are pressed (a terminal in raw mode). The list is removed again before
// Select returns.
func Select(in io.Reader, out io.Writer, list SelectList) (int, error) {
	count := len(list.Items)
	if count == 0 {
		return 0, errors.New("nothing to select from")
	}
	cursor := list.Start
	if cursor < 0 || cursor >= count {
		cursor = 0
	}
	rows := count
	if list.Height > 0 {
		rows = max(1, min(count, list.Height-2)) // the title, and the line below the list
	}

	top, drawn := 0, 0
	clear := func() {
		if drawn > 0 {
			fmt.Fprintf(out, "\x1b[%dA\r\x1b[J", drawn)
			drawn = 0
		}
	}
	draw := func() {
		clear()
		top = min(max(top, cursor-rows+1), cursor)
		title := list.Title
		if rows < count {
			title = fmt.Sprintf("%s (%d/%d)", title, cursor+1, count)
		}
		var frame strings.Builder
		frame.WriteString(fitLine(title, list.Width) + "\r\n")
		for i := top; i < top+rows; i++ {
			mark := "  "
			if i == cursor {
				mark = "> "
			}
			frame.WriteString(fitLine(mark+list.Items[i], list.Width) + "\r\n")
		}
		io.WriteString(out, frame.String())
		drawn = rows + 1
	}

	io.WriteString(out, "\x1b[?25l") // no cursor while choosing
	defer func() {
		clear()
		io.WriteString(out, "\x1b[?25h")
	}()
	draw()

	var keys selectKeys
	buffer := make([]byte, 64)
	for {
		n, err := in.Read(buffer)
		// an escape sequence arrives with its ESC; an ESC read alone is the key
		if n == 1 && buffer[0] == 0x1b && keys.state == 0 {
			return 0, ErrSelectCancelled
		}
		for _, b := range buffer[:n] {
			previous := cursor
			switch keys.feed(b) {
			case keyUp:
				cursor = (cursor + count - 1) % count
			case keyDown:
				cursor = (cursor + 1) % count
			case keyHome:
				cursor = 0
			case keyEnd:
				cursor = count - 1
			case keyEnter:
				return cursor, nil
			case keyCancel:
				return 0, ErrSelectCancelled
			}
			if cursor != previous {
				draw()
			}
		}
		switch {
		case errors.Is(err, io.EOF):
			return 0, ErrSelectCancelled
		case err != nil:
			return 0, err
		}
	}
}

// fitLine makes text safe to draw as one terminal line: control characters are
// removed, and it is cut to fit in width columns (0: no limit), leaving the last
// column free so the terminal never wraps it.
func fitLine(text string, width int) string {
	runes := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text))
	if width > 1 && len(runes) > width-1 {
		return string(runes[:width-2]) + "…"
	}
	return string(runes)
}
