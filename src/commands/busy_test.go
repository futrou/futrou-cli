package commands

import (
	"strings"
	"testing"

	"github.com/urfave/cli/v2"
)

func TestBusyMessages(t *testing.T) {
	for path, want := range map[string]string{
		"limits":                "Fetching limits...",
		"config":                "Loading the configuration...",
		"config pull":           "Pulling...",
		"serverlet ls":          "Listing serverlets...",
		"proxy ls":              "Listing proxies...",
		"dns ls":                "Listing DNS zones...",
		"dns record ls":         "Listing DNS records...",
		"dns record create":     "Creating DNS record...",
		"serverlet start":       "Starting serverlet...",
		"serverlet restart":     "Restarting serverlet...",
		"serverlet metrics":     "Loading metrics of serverlet...",
		"serverlet env set":     "Updating variable...",
		"serverlet env ls":      "Listing variables...",
		"serverlet instance ls": "Listing instances...",
		"storage file ls":       "Listing files...",
		"storage file mkdir":    "Creating file...",
		"statico version ls":    "Listing versions...",
		"statico rm":            "Deleting statico website...",
		"project create":        "Creating project...",
		"server show":           "Loading server...",
		"proxy purge":           "Purging proxy...",
		"serverlet frobnicate":  "Working...",
	} {
		got, ok := busyMessage(strings.Fields(path))
		if !ok || got != want {
			t.Errorf("busyMessage(%q) = %q, %v; want %q", path, got, ok, want)
		}
	}
	for _, path := range []string{"", "logs", "serverlet logs", "proxy logs tail", "serverlet shell", "serverlet exec", "deploy", "up", "down", "login", "logout", "upgrade", "init mcp", "storage file upload", "storage file download", "storage sync", "statico deploy", "switch", "whoami", "license", "schema"} {
		if got, ok := busyMessage(strings.Fields(path)); ok {
			t.Errorf("busyMessage(%q) = %q; a spinner would be in the way", path, got)
		}
	}
}

func TestEveryCommandThatFetchesShowsASpinnerOnATerminal(t *testing.T) {
	enableLoader(t, true)
	ts, _ := bulkServer(t)
	ts.on("GET", "/v2/workspaces/ws-1/limits", respond(200, map[string]any{"serverlets": 3}))
	ts.on("GET", "/v2/serverlets/sl-a/instances", respond(200, []any{}))
	ts.on("POST", "/v2/serverlets/sl-a/start", respondEmpty)
	ts.on("GET", "/v2/projects", respond(200, []any{map[string]any{"id": "proj-1", "name": "demo"}}))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"limits", "-w", "acme"}, "Fetching limits..."},
		{[]string{"project", "ls", "-w", "acme"}, "Listing projects..."},
		{[]string{"network", "ls", "-w", "acme"}, "Listing networks..."},
		{[]string{"serverlet", "env", "ls", "web"}, "Listing variables..."},
		{[]string{"serverlet", "start", "web"}, "Starting serverlet..."},
		{[]string{"serverlet", "instance", "ls", "web"}, "Listing instances..."},
	} {
		out, err := runArgs(t, ts, tc.args...)
		assertNoError(t, err)
		if !strings.Contains(out, tc.want) {
			t.Errorf("%v: want %q in\n%s", tc.args, tc.want, out)
		}
	}
	// JSON mode shows none
	old := loaderEnabled
	loaderEnabled = func(c *cli.Context) bool { return !isJSON(c) }
	t.Cleanup(func() { loaderEnabled = old })
	out, err := runArgs(t, ts, "--log-format", "json", "limits", "-w", "acme")
	assertNoError(t, err)
	if strings.Contains(out, "Fetching") {
		t.Errorf("JSON is only JSON: %s", out)
	}
}

func TestTheClientSpinnerStaysAwayWhileACommandShowsItsOwn(t *testing.T) {
	enableLoader(t, true)
	ts, _ := bulkServer(t)
	out, err := runArgs(t, ts, "serverlet", "rm", "web", "-w", "acme")
	assertNoError(t, err)
	if strings.Count(out, "Deleting serverlet web...") != 1 || strings.Contains(out, "Listing serverlets...") {
		t.Errorf("the command's own message is the only one:\n%s", out)
	}
}
