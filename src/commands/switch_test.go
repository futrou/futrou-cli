package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"futrou-cli/src/cliconfig"

	"github.com/urfave/cli/v2"
)

// switchServer answers the workspace list, with "ws-1" stored as the default.
func switchServer(t *testing.T, workspaces ...map[string]any) *testServer {
	t.Helper()
	if workspaces == nil {
		workspaces = []map[string]any{{"id": "ws-2", "name": "beta"}, {"id": "ws-1", "name": "acme"}}
	}
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces", respond(200, workspaces))
	t.Setenv("CI", "")
	t.Setenv("FUTROU_API_TOKEN", "")
	loggedInConfig(t, ts.URL, "ws-1")
	return ts
}

func defaultWorkspace(t *testing.T, apiURL string) string {
	t.Helper()
	cfg, err := cliconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg.DefaultWorkspaceFor(apiURL)
}

// fakePicker stands in for the terminal: it types keys into the list and keeps
// what was drawn and whether the terminal was restored.
type fakePicker struct {
	out      bytes.Buffer
	opened   int
	restored int
}

func usePicker(t *testing.T, keys string) *fakePicker {
	t.Helper()
	picker := &fakePicker{}
	old := openPickerTerminal
	openPickerTerminal = func() (*pickerTerminal, error) {
		picker.opened++
		return &pickerTerminal{in: strings.NewReader(keys), out: &picker.out, restore: func() { picker.restored++ }}, nil
	}
	t.Cleanup(func() { openPickerTerminal = old })
	return picker
}

func noTerminal(t *testing.T) {
	t.Helper()
	old := openPickerTerminal
	openPickerTerminal = func() (*pickerTerminal, error) { return nil, nil }
	t.Cleanup(func() { openPickerTerminal = old })
}

func runSwitch(ts *testServer, args ...string) (string, error) {
	return captureRun(append([]string{"futrou", "--api-url", ts.URL, "switch"}, args...))
}

func TestSwitchByName(t *testing.T) {
	ts := switchServer(t)
	picker := usePicker(t, "")
	out, err := runSwitch(ts, "beta")
	assertNoError(t, err)
	assertContains(t, out, "✓ Default workspace set to beta")
	if got := defaultWorkspace(t, ts.URL); got != "ws-2" {
		t.Fatalf("default = %q, want ws-2", got)
	}
	if picker.opened != 0 {
		t.Error("a named workspace must not open the list")
	}
	// the login stays
	cfg, err := cliconfig.Load()
	assertNoError(t, err)
	if cfg.TokenFor(ts.URL) != "stored-token" {
		t.Error("switching must keep the stored token")
	}
}

func TestSwitchByID(t *testing.T) {
	ts := switchServer(t)
	out, err := runSwitch(ts, "ws-2")
	assertNoError(t, err)
	assertContains(t, out, "✓ Default workspace set to beta")
	if got := defaultWorkspace(t, ts.URL); got != "ws-2" {
		t.Fatalf("default = %q, want ws-2", got)
	}
}

func TestSwitchByAnIDThatIsNotInTheList(t *testing.T) {
	const id = "019b1334-dabc-7000-8000-000000000001"
	ts := switchServer(t)
	ts.on("GET", "/v2/workspaces/"+id, respond(200, map[string]any{"id": id, "name": "hidden"}))
	out, err := runSwitch(ts, id)
	assertNoError(t, err)
	assertContains(t, out, "✓ Default workspace set to hidden")
	if got := defaultWorkspace(t, ts.URL); got != id {
		t.Fatalf("default = %q", got)
	}
}

func TestSwitchToAnIDWithoutAccessKeepsTheDefault(t *testing.T) {
	const id = "019b1334-dabc-7000-8000-000000000002"
	ts := switchServer(t)
	ts.on("GET", "/v2/workspaces/"+id, respond(403, map[string]any{"message": "Forbidden"}))
	_, err := runSwitch(ts, id)
	assertError(t, err)
	assertContains(t, err.Error(), id)
	if got := defaultWorkspace(t, ts.URL); got != "ws-1" {
		t.Fatalf("default = %q, want ws-1", got)
	}
}

func TestSwitchToAnUnknownNameListsTheWorkspaces(t *testing.T) {
	ts := switchServer(t)
	_, err := runSwitch(ts, "gamma")
	assertError(t, err)
	assertContains(t, err.Error(), `no workspace named "gamma"`)
	assertContains(t, err.Error(), "acme, beta")
	if got := defaultWorkspace(t, ts.URL); got != "ws-1" {
		t.Fatalf("default = %q, want ws-1", got)
	}
}

func TestSwitchToANameTwoWorkspacesShare(t *testing.T) {
	ts := switchServer(t, map[string]any{"id": "ws-1", "name": "same"}, map[string]any{"id": "ws-2", "name": "same"})
	_, err := runSwitch(ts, "same")
	assertError(t, err)
	assertContains(t, err.Error(), "ws-1")
	assertContains(t, err.Error(), "ws-2")
	if got := defaultWorkspace(t, ts.URL); got != "ws-1" {
		t.Fatalf("default = %q, want ws-1", got)
	}
}

func TestSwitchToTheDefaultSaysSo(t *testing.T) {
	ts := switchServer(t)
	out, err := runSwitch(ts, "acme")
	assertNoError(t, err)
	assertContains(t, out, "acme is already the default workspace")
}

func TestSwitchTakesOnlyOneWorkspace(t *testing.T) {
	ts := newTestServer(t) // any request would fail the test
	loggedInConfig(t, ts.URL, "ws-1")
	_, err := runSwitch(ts, "acme", "beta")
	assertError(t, err)
	assertContains(t, err.Error(), "one workspace")
}

func TestSwitchChoosesFromTheList(t *testing.T) {
	ts := switchServer(t)
	picker := usePicker(t, "\x1b[B\r")
	out, err := runSwitch(ts)
	assertNoError(t, err)
	assertContains(t, out, "✓ Default workspace set to beta")
	if got := defaultWorkspace(t, ts.URL); got != "ws-2" {
		t.Fatalf("default = %q, want ws-2", got)
	}
	drawn := picker.out.String()
	// sorted by name, the default marked and under the cursor at the start
	assertContains(t, drawn, "> acme (default)\r\n  beta\r\n")
	if strings.Contains(drawn, "beta (default)") {
		t.Errorf("only the default is marked: %q", drawn)
	}
	if picker.restored != 1 {
		t.Errorf("the terminal was restored %d times", picker.restored)
	}
}

func TestSwitchListStartsOnTheDefault(t *testing.T) {
	ts := switchServer(t, map[string]any{"id": "ws-3", "name": "alpha"}, map[string]any{"id": "ws-1", "name": "Zed"}, map[string]any{"id": "ws-2", "name": "beta"})
	picker := usePicker(t, "\r")
	out, err := runSwitch(ts)
	assertNoError(t, err)
	assertContains(t, out, "Zed is already the default workspace")
	assertContains(t, picker.out.String(), "  alpha\r\n  beta\r\n> Zed (default)\r\n")
}

func TestSwitchListShowsTheIDOfAWorkspaceWithoutAName(t *testing.T) {
	ts := switchServer(t, map[string]any{"id": "ws-1", "name": ""})
	picker := usePicker(t, "q")
	_, err := runSwitch(ts)
	assertNoError(t, err)
	assertContains(t, picker.out.String(), "> ws-1 (default)")
}

func TestSwitchCancelledKeepsTheDefault(t *testing.T) {
	ts := switchServer(t)
	picker := usePicker(t, "\x1b[Bq")
	out, err := runSwitch(ts)
	assertNoError(t, err)
	assertContains(t, out, "Cancelled")
	if got := defaultWorkspace(t, ts.URL); got != "ws-1" {
		t.Fatalf("default = %q, want ws-1", got)
	}
	if picker.restored != 1 {
		t.Errorf("the terminal was restored %d times", picker.restored)
	}
}

func TestSwitchWithoutATerminalAsksForTheName(t *testing.T) {
	ts := switchServer(t)
	noTerminal(t)
	_, err := runSwitch(ts)
	assertError(t, err)
	assertContains(t, err.Error(), "futrou switch <workspace>")
	assertContains(t, err.Error(), "acme (default), beta")
}

func TestSwitchNeverAsksInCIOrJSONMode(t *testing.T) {
	for name, tc := range map[string]struct {
		ci   string
		args []string
	}{
		"CI":   {"true", nil},
		"json": {"", []string{"--log-format", "json"}},
	} {
		t.Run(name, func(t *testing.T) {
			ts := switchServer(t)
			t.Setenv("CI", tc.ci)
			picker := usePicker(t, "\x1b[B\r")
			// in JSON mode the app's error handler exits the process
			app := newApp()
			app.ExitErrHandler = func(*cli.Context, error) {}
			err := runApp(app, append([]string{"futrou", "--api-url", ts.URL, "switch"}, tc.args...))
			assertError(t, err)
			assertContains(t, err.Error(), "futrou switch <workspace>")
			if picker.opened != 0 {
				t.Error("the list must not be opened")
			}
		})
	}
}

func TestSwitchReportsATerminalThatCannotBeOpened(t *testing.T) {
	ts := switchServer(t)
	old := openPickerTerminal
	openPickerTerminal = func() (*pickerTerminal, error) { return nil, errors.New("no raw mode") }
	t.Cleanup(func() { openPickerTerminal = old })
	_, err := runSwitch(ts)
	assertError(t, err)
	assertContains(t, err.Error(), "no raw mode")
}

func TestSwitchJSON(t *testing.T) {
	ts := switchServer(t)
	for _, want := range []string{"switched", "unchanged"} {
		out, err := runSwitch(ts, "beta", "--log-format", "json")
		assertNoError(t, err)
		var result struct {
			Status    string            `json:"status"`
			Workspace map[string]string `json:"workspace"`
			ApiUrl    string            `json:"apiUrl"`
		}
		// JSON mode writes the result as the message of a log line
		var line struct {
			Msg string `json:"msg"`
		}
		if err := json.Unmarshal([]byte(out), &line); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		if err := json.Unmarshal([]byte(line.Msg), &result); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		if result.Status != want || result.Workspace["id"] != "ws-2" || result.Workspace["name"] != "beta" || result.ApiUrl != ts.URL {
			t.Errorf("result = %+v, want status %s, output:\n%s", result, want, out)
		}
	}
}

func TestSwitchReadsEveryPageOfWorkspaces(t *testing.T) {
	ts := switchServer(t)
	var pages []string
	ts.on("GET", "/v2/workspaces", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page+"/"+r.URL.Query().Get("limit"))
		var list []map[string]any
		if page == "1" {
			for i := range workspacePageSize {
				list = append(list, map[string]any{"id": "id-" + strconv.Itoa(i), "name": "n" + strconv.Itoa(i)})
			}
		} else {
			list = []map[string]any{{"id": "ws-last", "name": "last"}}
		}
		respond(200, list)(w, r)
	})
	_, err := runSwitch(ts, "last")
	assertNoError(t, err)
	if got := defaultWorkspace(t, ts.URL); got != "ws-last" {
		t.Fatalf("default = %q, want ws-last", got)
	}
	if strings.Join(pages, " ") != "1/500 2/500" {
		t.Errorf("pages = %v", pages)
	}
}

// A server that ignores ?page must not be asked for ever.
func TestSwitchStopsWhenAPageBringsNothingNew(t *testing.T) {
	full := make([]map[string]any, workspacePageSize)
	for i := range full {
		full[i] = map[string]any{"id": "id-" + strconv.Itoa(i), "name": "n" + strconv.Itoa(i)}
	}
	ts := switchServer(t, full...)
	_, err := runSwitch(ts, "n7")
	assertNoError(t, err)
}

func TestSwitchWithNoWorkspaces(t *testing.T) {
	ts := switchServer(t, []map[string]any{}...)
	ts.on("GET", "/v2/workspaces", respond(200, []map[string]any{}))
	picker := usePicker(t, "\r")
	_, err := runSwitch(ts)
	assertError(t, err)
	assertContains(t, err.Error(), "no workspaces")
	if picker.opened != 0 {
		t.Error("an empty list must not be opened")
	}
}

func TestSwitchWithAnAPITokenKeepsItOutOfTheConfig(t *testing.T) {
	for name, viaEnv := range map[string]bool{"flag": false, "environment": true} {
		t.Run(name, func(t *testing.T) {
			ts := switchServer(t)
			t.Setenv("HOME", t.TempDir())
			args := []string{"beta"}
			if viaEnv {
				t.Setenv("FUTROU_API_TOKEN", "secret-key")
			} else {
				args = append(args, "--api-token", "secret-key")
			}
			var authorization string
			ts.on("GET", "/v2/workspaces", func(w http.ResponseWriter, r *http.Request) {
				authorization = r.Header.Get("Authorization")
				respond(200, []map[string]any{{"id": "ws-2", "name": "beta"}})(w, r)
			})
			_, err := runSwitch(ts, args...)
			assertNoError(t, err)
			assertContains(t, authorization, "secret-key")
			t.Setenv("FUTROU_API_TOKEN", "")
			cfg, err := cliconfig.Load()
			assertNoError(t, err)
			if cfg.DefaultWorkspaceFor(ts.URL) != "ws-2" {
				t.Errorf("default = %q", cfg.DefaultWorkspaceFor(ts.URL))
			}
			if token := cfg.TokenFor(ts.URL); token != "" {
				t.Errorf("an API token given for one run must not be stored, got %q", token)
			}
		})
	}
}

func TestSwitchWhenNotLoggedInInCI(t *testing.T) {
	ts := newTestServer(t)
	t.Setenv("HOME", t.TempDir())
	_, err := runArgsNoAuth(t, ts, "switch", "beta")
	if !errors.Is(err, cliconfig.ErrCIRequiresToken) {
		t.Fatalf("err = %v", err)
	}
}

func TestSwitchReportsAnAPIFailure(t *testing.T) {
	ts := switchServer(t)
	ts.on("GET", "/v2/workspaces", respond(500, map[string]any{"message": "boom"}))
	_, err := runSwitch(ts, "beta")
	assertError(t, err)
	assertContains(t, err.Error(), "workspaces")
}

func TestWhoamiAndSwitchDescriptions(t *testing.T) {
	if want := "Show the logged in user/API token and the current workspace"; whoamiCommand.Usage != want {
		t.Errorf("whoami usage = %q, want %q", whoamiCommand.Usage, want)
	}
	if switchCommand.ArgsUsage != "[workspace]" {
		t.Errorf("switch args = %q", switchCommand.ArgsUsage)
	}
}
