package utils

import (
	"bytes"
	"regexp"
	"strings"
)

// PendingInput remembers what the user has typed into a remote shell and not yet submitted, so it
// is not lost with the connection: it is typed into the next shell, without the Enter. The keys are
// kept as they were typed (editing keys and Tab included), which the new shell applies again.
//
// Nothing is kept of what is typed at a password prompt or into a full-screen program, and what the
// terminal itself answers (cursor position, focus and mouse reports) is not typing.
type PendingInput struct {
	line      []byte
	seq       []byte // an escape sequence that is not complete yet
	paste     bool   // inside a bracketed paste, where a newline does not submit
	secret    bool   // this line answers a password prompt
	alt       bool   // a full-screen program is shown
	bracketed bool   // the current shell asked for bracketed paste
	tail      []byte // the end of the output, to recognise a password prompt
}

const (
	maxPendingInput = 64 * 1024
	outputTail      = 256
	pasteStart      = "\x1b[200~"
	pasteEnd        = "\x1b[201~"
)

var (
	secretPrompt = regexp.MustCompile(`(?i)(password|passphrase|passwd|secret|token|verification code|\bpin\b)[^\r\n]{0,80}[:?]\s*$`)
	ansiSequence = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)?)`)
	modeChange   = regexp.MustCompile(`\x1b\[\?(1049|1047|47|2004)([hl])`)
)

// Output follows what the remote shell writes.
func (p *PendingInput) Output(data []byte) {
	joined := append(append([]byte{}, p.tail...), data...)
	for _, m := range modeChange.FindAllSubmatchIndex(joined, -1) {
		if m[1] <= len(p.tail) {
			continue // seen with the earlier output
		}
		on := joined[m[4]] == 'h'
		if string(joined[m[2]:m[3]]) == "2004" {
			p.bracketed = on
			continue
		}
		p.alt = on
		if on {
			p.Clear()
		}
	}
	p.tail = joined[max(0, len(joined)-outputTail):]
}

// NewShell forgets what is known about the previous shell's screen; the typed line stays.
func (p *PendingInput) NewShell() {
	p.tail, p.alt, p.bracketed = nil, false, false
}

// Clear forgets the typed line.
func (p *PendingInput) Clear() {
	p.line, p.seq, p.paste, p.secret = nil, nil, false, false
}

// Typed records a key that is sent to the shell: Enter submits the line, which is then forgotten.
func (p *PendingInput) Typed(b byte) { p.key(b, true) }

// Held records a key typed while there is no shell to send it to. Enter is ignored: nothing the
// user has not seen in the new shell is run for them.
func (p *PendingInput) Held(b byte) { p.key(b, false) }

func (p *PendingInput) key(b byte, live bool) {
	if len(p.seq) > 0 || b == 0x1b {
		p.sequence(b, live)
		return
	}
	switch {
	case (b == '\r' || b == '\n') && !p.paste:
		if live {
			p.Clear()
		}
	case (b == 3 || b == 15) && !p.paste: // Ctrl+C drops the line, Ctrl+O runs it
		p.Clear()
	default:
		p.add([]byte{b})
	}
}

// sequence collects an escape sequence and keeps it unless it is an answer of the terminal.
func (p *PendingInput) sequence(b byte, live bool) {
	if b == 0x1b && len(p.seq) > 0 && p.seq[len(p.seq)-1] != 0x1b && !isStringSequence(p.seq) {
		p.add(p.seq) // an unfinished one followed by another
		p.seq = nil
	}
	p.seq = append(p.seq, b)
	n := len(p.seq)
	if n == 1 {
		return
	}
	done := false
	switch p.seq[1] {
	case '[':
		if n >= 3 && p.seq[2] == 'M' { // X10 mouse report: three more bytes
			done = n >= 6
		} else {
			done = n >= 3 && b >= 0x40 && b <= 0x7e
		}
	case 'O':
		done = n >= 3
	case ']', 'P':
		done = b == 0x07 || (b == '\\' && p.seq[n-2] == 0x1b)
	default:
		// Alt+key (or Escape followed by a key): the key counts as typed after the Escape
		p.seq = nil
		p.add([]byte{0x1b})
		p.key(b, live)
		return
	}
	if !done && n < 4096 {
		return
	}
	seq := p.seq
	p.seq = nil
	if isTerminalReply(seq) {
		return
	}
	switch string(seq) {
	case pasteStart:
		p.add(seq)
		p.paste = true
	case pasteEnd:
		p.add(seq)
		p.paste = false
	default:
		p.add(seq)
	}
}

func isStringSequence(seq []byte) bool {
	return len(seq) > 1 && (seq[1] == ']' || seq[1] == 'P')
}

func isTerminalReply(seq []byte) bool {
	if isStringSequence(seq) {
		return true
	}
	if len(seq) < 3 || seq[1] != '[' {
		return false
	}
	params, final := string(seq[2:len(seq)-1]), seq[len(seq)-1]
	switch {
	case seq[2] == 'M', strings.HasPrefix(params, "<"): // mouse reports
		return true
	case final == 'I' || final == 'O': // focus reports
		return params == ""
	case final == 'R': // cursor position
		return strings.Contains(params, ";")
	case final == 'c', final == 'n', final == 't', final == 'y':
		return true
	}
	return false
}

func (p *PendingInput) add(data []byte) {
	if p.alt || p.secret {
		return
	}
	if len(p.line) == 0 && p.atSecretPrompt() {
		p.secret = true
		return
	}
	if len(p.line)+len(data) <= maxPendingInput {
		p.line = append(p.line, data...)
	}
}

func (p *PendingInput) atSecretPrompt() bool {
	return secretPrompt.Match(ansiSequence.ReplaceAll(p.tail, nil))
}

// Replay is what to type into the new shell. A paste goes in as one only when that shell asked for
// bracketed paste; otherwise its newlines would run it, so they become spaces.
func (p *PendingInput) Replay() []byte {
	line := append([]byte{}, p.line...)
	if p.paste {
		line = append(line, pasteEnd...)
	}
	if p.bracketed || !bytes.Contains(line, []byte(pasteStart)) {
		return line
	}
	line = bytes.ReplaceAll(line, []byte(pasteStart), nil)
	line = bytes.ReplaceAll(line, []byte(pasteEnd), nil)
	line = bytes.ReplaceAll(line, []byte("\r"), []byte(" "))
	return bytes.ReplaceAll(line, []byte("\n"), []byte(" "))
}

// StripAnsi removes terminal escape sequences from s.
func StripAnsi(s string) string { return ansiSequence.ReplaceAllString(s, "") }
