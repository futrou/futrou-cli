package commands

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

const argsTestID = "11111111-1111-1111-1111-111111111111"

func TestReorderArgs(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"flag after value":             {"serverlet update ID --cpu 1", "serverlet update --cpu 1 ID"},
		"flag before value":            {"serverlet update --cpu 1 ID", "serverlet update --cpu 1 ID"},
		"flags on both sides":          {"serverlet update --cpu 1 ID --ram 2G", "serverlet update --cpu 1 --ram 2G ID"},
		"flag=value":                   {"serverlet update ID --cpu=1", "serverlet update --cpu=1 ID"},
		"single dash":                  {"serverlet update ID -cpu 1", "serverlet update -cpu 1 ID"},
		"bool flag takes no value":     {"storage file rm ID --recursive path", "storage file rm --recursive ID path"},
		"bool flag set to false":       {"statico upload docs --activate=false", "statico upload --activate=false docs"},
		"short flag":                   {"statico upload docs -i ./dist", "statico upload -i ./dist docs"},
		"repeated flags keep order":    {"statico upload -i a docs -i b -e c", "statico upload -i a -i b -e c docs"},
		"value starting with a dash":   {"dns record update Z R --value -x", "dns record update --value -x Z R"},
		"two values":                   {"dns record update Z R --ttl 60", "dns record update --ttl 60 Z R"},
		"command with subcommands":     {"proxy logs ID --limit 5", "proxy logs --limit 5 ID"},
		"its subcommand":               {"proxy logs tail ID --limit 5", "proxy logs tail --limit 5 ID"},
		"flag before a subcommand":     {"config -f x.json pull --force", "config -f x.json pull --force"},
		"hidden legacy names":          {"serverlets update ID --cpu 1", "serverlets update --cpu 1 ID"},
		"command alias":                {"statico upload docs --activate=false", "statico upload --activate=false docs"},
		"global flag after value":      {"serverlet show ID --api-url host", "serverlet show --api-url host ID"},
		"global flag before command":   {"--api-url host serverlet show ID", "--api-url host serverlet show ID"},
		"help after value":             {"serverlet show ID --help", "serverlet show --help ID"},
		"unknown flag is not a value":  {"serverlet show ID --bogus", "serverlet show --bogus ID"},
		"lone dash is a value":         {"logs - --limit 5", "logs --limit 5 -"},
		"after -- everything is value": {"storage file rm ID -- --recursive", "storage file rm -- ID --recursive"},
		"flag lacking its value":       {"serverlet update ID --cpu", "serverlet update --cpu"},
		"exec flag before --":          {"serverlet exec ID --instance i -- ls --instance x", "serverlet exec --instance i ID -- ls --instance x"},
		"exec command keeps its flags": {"serverlet exec ID -- ls -la --api-url x", "serverlet exec ID -- ls -la --api-url x"},
		"exec without --":              {"serverlet exec ID ls --instance x", "serverlet exec ID ls --instance x"},
		"exec flag, no --":             {"serverlet exec ID --instance i ls -la", "serverlet exec --instance i ID ls -la"},
		"server exec":                  {"server exec ID -- ls -la", "server exec ID -- ls -la"},
		"unknown command":              {"nonsense ID --limit 5", "nonsense --limit 5 ID"},
		"shell completion untouched":   {"serverlet update ID --generate-bash-completion", "serverlet update ID --generate-bash-completion"},
		"no arguments":                 {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			in := append([]string{"futrou"}, strings.Fields(tc.in)...)
			want := append([]string{"futrou"}, strings.Fields(tc.want)...)
			original := slices.Clone(in)
			if name == "unknown command" {
				want = original // nothing is known about it, so nothing moves
			}
			if got := reorderArgs(buildApp(), in); !slices.Equal(got, want) {
				t.Errorf("reorderArgs(%q)\n got %q\nwant %q", tc.in, got, want)
			}
			if !slices.Equal(in, original) {
				t.Errorf("input was modified: %q", in)
			}
		})
	}
}

func TestReorderArgsWithoutAProgramName(t *testing.T) {
	if got := reorderArgs(buildApp(), nil); len(got) != 0 {
		t.Errorf("got %q", got)
	}
}

func TestFlagAfterTheValueIsSent(t *testing.T) {
	ts := newTestServer(t)
	var body map[string]any
	ts.on("PATCH", "/v2/serverlets/"+argsTestID, func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &body)
		writeJSON(w, map[string]any{"id": argsTestID})
	})
	if out, err := runArgs(t, ts, "serverlet", "update", argsTestID, "--cpu", "1"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if body["cpu"] != float64(1) {
		t.Errorf("body = %v", body)
	}
}

func TestLogFlagsAfterTheValueReachTheAPI(t *testing.T) {
	for path, command := range map[string][]string{
		"/v2/serverlets/" + argsTestID + "/logs": {"serverlet", "logs"},
		"/v2/proxies/" + argsTestID + "/logs":    {"proxy", "logs"},
	} {
		ts := newTestServer(t)
		var query string
		ts.on("GET", path, func(w http.ResponseWriter, r *http.Request) {
			query = r.URL.RawQuery
			writeJSON(w, []any{})
		})
		args := append(command, argsTestID, "--limit", "5")
		if out, err := runArgs(t, ts, args...); err != nil {
			t.Fatalf("%v: %v\n%s", command, err, out)
		}
		if !strings.Contains(query, "limit=5") {
			t.Errorf("%v: query = %q", command, query)
		}
	}
}

func TestFlagWithoutItsValueAfterTheValueIsAnError(t *testing.T) {
	ts := newTestServer(t) // any request fails the test
	_, err := runArgs(t, ts, "serverlet", "update", argsTestID, "--cpu")
	if err == nil || !strings.Contains(err.Error(), "--cpu needs a value") {
		t.Errorf("err = %v", err)
	}
}

func TestUnknownFlagAfterTheValueIsAnError(t *testing.T) {
	ts := newTestServer(t) // any request fails the test
	_, err := runArgs(t, ts, "serverlet", "rm", argsTestID, "--bogus")
	if err == nil || !strings.Contains(err.Error(), "unknown option --bogus") {
		t.Errorf("err = %v", err)
	}
}

// A flag written after the command of exec belongs to that command, so the
// reference must show the flags of exec in front of it.
func TestReferenceShowsExecFlagsBeforeTheCommand(t *testing.T) {
	reference := ReferenceMarkdown()
	want := "futrou serverlet exec [--instance <string>] [--timeout <duration>] [--workspace|-w <string>] [--project|-p <string>] <name|id> -- <command>"
	if !strings.Contains(reference, want) {
		t.Errorf("reference lacks %q", want)
	}
}
