package utils

import "testing"

func typeAll(p *PendingInput, s string) {
	for _, b := range []byte(s) {
		p.Typed(b)
	}
}

func TestPendingInput(t *testing.T) {
	cases := map[string]struct{ output, typed, want string }{
		"an unsent line":               {"$ ", "git sta", "git sta"},
		"a submitted line is gone":     {"$ ", "ls\rpw", "pw"},
		"Ctrl+C drops the line":        {"$ ", "rm x\x03ls", "ls"},
		"editing keys are kept":        {"$ ", "ab\x7f\x1b[D\tc", "ab\x7f\x1b[D\tc"},
		"Alt+key":                      {"$ ", "a\x1bbz", "a\x1bbz"},
		"terminal answers are ignored": {"$ ", "a\x1b[12;40R\x1b[I\x1b[?1;2c\x1b[<0;3;4M\x1b]11;rgb:0/0/0\x07b", "ab"},
		"a password is never kept":     {"[sudo] password for me: ", "hunter2", ""},
		"a full-screen program":        {"\x1b[?1049h", "iabc", ""},
		"a paste in a plain shell":     {"$ ", "\x1b[200~a\rb\x1b[201~", "a b"},
	}
	for name, c := range cases {
		p := &PendingInput{}
		p.Output([]byte(c.output))
		typeAll(p, c.typed)
		if got := string(p.Replay()); got != c.want {
			t.Errorf("%s: kept %q, want %q", name, got, c.want)
		}
	}
}

func TestPendingInputIgnoresEnterWhileThereIsNoShell(t *testing.T) {
	p := &PendingInput{}
	typeAll(p, "make ")
	for _, b := range []byte("test\r") {
		p.Held(b)
	}
	p.NewShell()
	p.Output([]byte("\x1b[?2004h$ "))
	if got := string(p.Replay()); got != "make test" {
		t.Fatalf("kept %q", got)
	}
}
