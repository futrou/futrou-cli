package utils

import (
	"reflect"
	"testing"
)

func TestJoinCommandAndSplitCommandGiveBackTheArguments(t *testing.T) {
	lists := [][]string{
		{"bash", "-c", "bash /data/provoz/karto/bootstrap.sh && exec bash /data/provoz/karto/start.sh"},
		{"node", "server.js"},
		{"sh", "-c", `echo 'quoted' "double" $HOME \ back`},
		{"a b", "", "c\td", "e\nf", "it's", "--flag=value with space"},
		{""},
	}
	for _, list := range lists {
		got, err := SplitCommand(JoinCommand(list))
		if err != nil || !reflect.DeepEqual(got, list) {
			t.Errorf("%q -> %q -> %q (%v)", list, JoinCommand(list), got, err)
		}
	}
}

func TestSplitCommandHonoursQuotesAndEscapes(t *testing.T) {
	cases := map[string][]string{
		`bash -c "echo a b"`:   {"bash", "-c", "echo a b"},
		`bash -c 'echo "a b"'`: {"bash", "-c", `echo "a b"`},
		`a\ b c`:               {"a b", "c"},
		`  node   server.js `:  {"node", "server.js"},
		`x "" y`:               {"x", "", "y"},
		``:                     nil,
	}
	for line, want := range cases {
		got, err := SplitCommand(line)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("SplitCommand(%q) = %q (%v), want %q", line, got, err, want)
		}
	}
	for _, bad := range []string{`bash -c "unterminated`, `trailing\`} {
		if _, err := SplitCommand(bad); err == nil {
			t.Errorf("SplitCommand(%q) must fail", bad)
		}
	}
}
