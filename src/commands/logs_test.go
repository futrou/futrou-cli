package commands

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v2"
)

// logsWorkspace is the workspace the top-level logs command is given: it needs one to list in.
const logsWorkspace = "11111111-1111-1111-1111-111111111111"

// runLogs runs the top-level logs command in logsWorkspace.
func runLogs(t *testing.T, ts *testServer, args ...string) (string, error) {
	t.Helper()
	return runArgs(t, ts, append(args, "--workspace", logsWorkspace)...)
}

func TestLogsByName(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{
		map[string]interface{}{"id": "00000000-0000-4000-8000-100000000001", "name": "web"},
		map[string]interface{}{"id": "00000000-0000-4000-8000-100000000002", "name": "worker"},
	}))
	ts.on("GET", "/v2/serverlets/00000000-0000-4000-8000-100000000001/logs", respond(200, []interface{}{
		map[string]interface{}{"timestamp": "2026-01-01T00:00:00Z", "message": "boot-ok"},
	}))

	out, err := runLogs(t, ts, "logs", "--live=false", "web")
	assertNoError(t, err)
	assertContains(t, out, "2026-01-01T00:00:00Z boot-ok")
}

func TestLogsOtherTypeAndInstance(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/proxies", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-400000000001", "domain": "app.example.com"}}))
	ts.on("GET", "/v2/proxies/00000000-0000-4000-8000-400000000001/logs", respond(200, []interface{}{map[string]interface{}{"message": "proxy-line"}}))
	out, err := runLogs(t, ts, "logs", "--live=false", "--type", "proxy", "app.example.com")
	assertNoError(t, err)
	assertContains(t, out, "proxy-line")

	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-100000000001", "name": "web"}}))
	ts.on("GET", "/v2/serverlets/00000000-0000-4000-8000-100000000001/instances/i-1/logs", respond(200, []interface{}{map[string]interface{}{"message": "inst-line"}}))
	out, err = runLogs(t, ts, "logs", "--live=false", "--instance", "i-1", "web")
	assertNoError(t, err)
	assertContains(t, out, "inst-line")
}

func TestLogsErrors(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-100000000001", "name": "web"}}))
	_, err := runLogs(t, ts, "logs", "--live=false", "missing")
	assertError(t, err)
	_, err = runLogs(t, ts, "logs")
	assertError(t, err)
	_, err = runLogs(t, ts, "logs", "--type", "nope", "web")
	assertError(t, err)
}

func TestLogsLs(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-100000000001", "name": "web"}}))
	out, err := runLogs(t, ts, "logs", "--ls")
	assertNoError(t, err)
	assertContains(t, out, "web")
}

func TestLogsTailUsesTailEndpoint(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/proxies/00000000-0000-4000-8000-400000000001/logs/tail", respond(200, []interface{}{map[string]interface{}{"message": "recent-proxy"}}))
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000099/logs/tail", respond(200, []interface{}{map[string]interface{}{"message": "recent-dns"}}))
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/logs/tail", respond(200, []interface{}{map[string]interface{}{"message": "recent-storage"}}))

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"proxy", "logs", "--live=false", "--tail", "00000000-0000-4000-8000-400000000001"}, "recent-proxy"},
		{[]string{"proxy", "logs", "tail", "00000000-0000-4000-8000-400000000001"}, "recent-proxy"},
		{[]string{"dns", "logs", "--live=false", "--tail", "00000000-0000-4000-8000-300000000099"}, "recent-dns"},
		{[]string{"dns", "logs", "tail", "00000000-0000-4000-8000-300000000099"}, "recent-dns"},
		{[]string{"storage", "logs", "--live=false", "--tail", "00000000-0000-4000-8000-500000000001"}, "recent-storage"},
	} {
		out, err := runArgs(t, ts, c.args...)
		assertNoError(t, err)
		assertContains(t, out, c.want)
	}
}

func TestServerletLogsTailKeepsRecentEntries(t *testing.T) {
	ts := newTestServer(t)
	var entries []interface{}
	for i := 0; i < 150; i++ {
		entries = append(entries, map[string]interface{}{"message": fmt.Sprintf("line-%03d", i)})
	}
	ts.on("GET", "/v2/serverlets/00000000-0000-4000-8000-100000000001/logs", respond(200, entries))

	out, err := runArgs(t, ts, "serverlet", "logs", "--live=false", "--tail", "00000000-0000-4000-8000-100000000001")
	assertNoError(t, err)
	assertContains(t, out, "line-149")
	assertContains(t, out, "line-050")
	if strings.Contains(out, "line-049") {
		t.Fatalf("--tail should keep only the last %d entries", recentLogEntries)
	}
}

func TestLogsFollowPrintsOnlyNewEntries(t *testing.T) {
	old := logsPollInterval
	logsPollInterval = time.Millisecond
	defer func() { logsPollInterval = old }()

	ts := newTestServer(t)
	calls := 0
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/logs", func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls > 2 {
			// stop the follow loop once both polls have been observed
			respond(500, fixtureAPIError("stop"))(w, r)
			return
		}
		entries := []interface{}{map[string]interface{}{"message": "first"}}
		if calls == 2 {
			entries = append(entries, map[string]interface{}{"message": "second"})
		}
		respond(200, entries)(w, r)
	})

	out, err := runArgs(t, ts, "server", "logs", "--live", "00000000-0000-4000-8000-600000000001")
	assertError(t, err)
	if strings.Count(out, "first") != 1 || strings.Count(out, "second") != 1 {
		t.Fatalf("expected each entry once, got:\n%s", out)
	}
}

func TestLogsStorageTailOmitsUnsupportedParams(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/logs/tail", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("offset") || q.Has("limit") {
			t.Errorf("storage /logs/tail does not accept offset or limit, got %q", r.URL.RawQuery)
		}
		if q.Get("search") != "err" {
			t.Errorf("expected search=err, got %q", r.URL.RawQuery)
		}
		respond(200, []any{map[string]any{"message": "ok-line"}})(w, r)
	})
	out, err := runArgs(t, ts, "storage", "logs", "--live=false", "--tail", "--offset", "5", "--limit", "5", "--search", "err", "00000000-0000-4000-8000-500000000001")
	assertNoError(t, err)
	assertContains(t, out, "ok-line")
}

func TestLogsAmbiguousNameRequiresID(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{
		map[string]interface{}{"id": "00000000-0000-4000-8000-100000000001", "name": "web"},
		map[string]interface{}{"id": "00000000-0000-4000-8000-100000000002", "name": "web"},
	}))
	ts.on("GET", "/v2/serverlets/00000000-0000-4000-8000-100000000002/logs", respond(200, []interface{}{map[string]interface{}{"message": "by-id"}}))

	_, err := runLogs(t, ts, "logs", "--live=false", "web")
	assertError(t, err)
	assertContains(t, err.Error(), "00000000-0000-4000-8000-100000000001, 00000000-0000-4000-8000-100000000002")
	out, err := runLogs(t, ts, "logs", "--live=false", "00000000-0000-4000-8000-100000000002")
	assertNoError(t, err)
	assertContains(t, out, "by-id")
}

func TestLogsJSONFormatPrintsOneEntryPerLine(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-100000000001", "name": "web"}}))
	ts.on("GET", "/v2/serverlets/00000000-0000-4000-8000-100000000001/logs", respond(200, []interface{}{
		map[string]interface{}{"message": "one"}, map[string]interface{}{"message": "two"},
	}))
	out, err := runLogs(t, ts, "--log-format", "json", "logs", "--live=false", "web")
	assertNoError(t, err)
	assertContains(t, out, `{"message":"one"}`)
	assertContains(t, out, `{"message":"two"}`)
}

func TestLogsNonListResponseIsPrintedOnce(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/logs", respond(200, map[string]interface{}{"lines": "raw-body"}))
	out, err := runArgs(t, ts, "server", "logs", "--live=false", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	assertContains(t, out, "raw-body")
}

func TestLogsAPIErrorsAndTypeRestrictions(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(500, fixtureAPIError("boom")))
	_, err := runLogs(t, ts, "logs", "web")
	assertError(t, err)

	ts.on("GET", "/v2/proxies", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-400000000001", "domain": "a.example.com"}}))
	_, err = runLogs(t, ts, "logs", "--type", "proxy", "--instance", "i-1", "a.example.com")
	assertError(t, err)

	ts.on("GET", "/v2/proxies/00000000-0000-4000-8000-400000000001/logs", respond(404, fixtureAPIError("gone")))
	_, err = runArgs(t, ts, "proxy", "logs", "--live=false", "00000000-0000-4000-8000-400000000001")
	assertError(t, err)
	_, err = runLogs(t, ts, "logs", "--ls", "--type", "nope")
	assertError(t, err)
}

func TestLogsLsJSONAndOtherTypes(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/crons", respond(200, []interface{}{map[string]interface{}{"id": "c-1", "name": "nightly"}}))
	out, err := runLogs(t, ts, "--log-format", "json", "logs", "--ls", "--type", "cron")
	assertNoError(t, err)
	assertContains(t, out, "nightly")
	ts.on("GET", "/v2/crons/c-1/logs/tail", respond(200, []interface{}{map[string]interface{}{"message": "cron-line"}}))
	out, err = runLogs(t, ts, "logs", "--live=false", "--tail", "--type", "cron", "nightly")
	assertNoError(t, err)
	assertContains(t, out, "cron-line")
}

// The API refuses a list that names no workspace, so logs looks the resource up in one,
// whatever its type.
func TestLogsListsInTheWorkspaceForEveryType(t *testing.T) {
	for _, tc := range []struct{ typ, path, name string }{
		{"serverlet", "/v2/serverlets", "web"}, {"proxy", "/v2/proxies", "app.example.com"}, {"waf", "/v2/proxies", "app.example.com"},
		{"dns", "/v2/dns", "example.com"}, {"storage", "/v2/storages", "data"}, {"cron", "/v2/crons", "nightly"}, {"server", "/v2/servers", "rumble"},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			ts := newTestServer(t)
			var query url.Values
			ts.on("GET", tc.path, func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.Query()
				respond(200, []interface{}{map[string]interface{}{"id": "r-1", "name": tc.name, "domain": tc.name}})(w, r)
			})
			_, err := runLogs(t, ts, "logs", "--ls", "--type", tc.typ, "--workspace", logsWorkspace)
			assertNoError(t, err)
			if query.Get("workspaceId") != logsWorkspace {
				t.Fatalf("the list of %s must name the workspace, got %v", tc.typ, query)
			}
		})
	}
}

// The WAF of a proxy has its own logs below the proxy; its recent-logs endpoint takes no offset or limit.
func TestLogsOfTheWAFOfAProxy(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/proxies", respond(200, []interface{}{map[string]interface{}{"id": "p-1", "domain": "app.example.com"}}))
	ts.on("GET", "/v2/proxies/p-1/waf/logs", respond(200, []interface{}{map[string]interface{}{"message": "waf-line"}}))
	var tailQuery url.Values
	ts.on("GET", "/v2/proxies/p-1/waf/logs/tail", func(w http.ResponseWriter, r *http.Request) {
		tailQuery = r.URL.Query()
		respond(200, []interface{}{map[string]interface{}{"message": "waf-tail-line"}})(w, r)
	})
	for _, args := range [][]string{
		{"logs", "--live=false", "--type", "waf", "app.example.com"},
		{"proxy", "logs", "--waf", "app.example.com"},
	} {
		out, err := runLogs(t, ts, args...)
		assertNoError(t, err)
		assertContains(t, out, "waf-line")
	}
	for _, args := range [][]string{
		{"logs", "--live=false", "--tail", "--type", "waf", "--limit", "5", "--offset", "1", "app.example.com"},
		{"proxy", "logs", "tail", "--waf", "--limit", "5", "--offset", "1", "app.example.com"},
	} {
		tailQuery = nil
		out, err := runLogs(t, ts, args...)
		assertNoError(t, err)
		assertContains(t, out, "waf-tail-line")
		if tailQuery.Has("limit") || tailQuery.Has("offset") {
			t.Fatalf("the WAF tail endpoint takes no offset or limit: %v", tailQuery)
		}
	}
}

// monitors have no API, so they are not a log type any more
func TestLogsHasNoMonitorType(t *testing.T) {
	_, err := runArgs(t, newTestServer(t), "logs", "--ls", "--type", "monitor")
	assertError(t, err)
	if _, ok := logKinds["monitor"]; ok {
		t.Fatal("monitor is not a log type")
	}
}

func TestFormatLogEntry(t *testing.T) {
	for name, tc := range map[string]struct {
		entry interface{}
		want  string
	}{
		"timestamp and message": {map[string]interface{}{"timestamp": "T", "message": "m"}, "T m"},
		"line key":              {map[string]interface{}{"line": "only-line"}, "only-line"},
		"time key":              {map[string]interface{}{"time": "T2", "text": "t"}, "T2 t"},
		"no message":            {map[string]interface{}{"level": "info"}, `{"level":"info"}`},
		"plain string":          {"just text", "just text"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := formatLogEntry(tc.entry); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Logs print once unless --live asks to follow them; the help must say so.
func TestLogsHelpDescribesTheRealDefaults(t *testing.T) {
	if strings.Contains(logsCommand.Description, "--live=false") {
		t.Error("the help tells to turn off --live, which is off by default")
	}
	for _, want := range []string{"once", "--live", "--tail"} {
		if !strings.Contains(logsCommand.Description, want) {
			t.Errorf("the help does not mention %q: %s", want, logsCommand.Description)
		}
	}
	for _, flag := range logsCommand.Flags {
		if bf, ok := flag.(*cli.BoolFlag); ok && (bf.Name == "live" || bf.Name == "tail") && bf.Value {
			t.Errorf("--%s must be off by default", bf.Name)
		}
	}
}

// The real API answers the logs of serverlets and proxies with plain text lines, not JSON.
func TestLogsPrintPlainTextLines(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-100000000001", "name": "web"}}))
	ts.on("GET", "/v2/serverlets/00000000-0000-4000-8000-100000000001/logs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, "[SYSTEM] 2026-01-01T00:00:00Z INFO: created serverlet web\n[SYSTEM] 2026-01-01T00:00:01Z INFO: starting\n")
	})
	out, err := runLogs(t, ts, "logs", "--live=false", "web")
	assertNoError(t, err)
	assertContains(t, out, "INFO: created serverlet web")
	assertContains(t, out, "INFO: starting")

	ts.on("GET", "/v2/proxies/00000000-0000-4000-8000-400000000001/logs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "app.example.com 1.2.3.4 - GET / 200\n")
	})
	out, err = runArgs(t, ts, "proxy", "logs", "00000000-0000-4000-8000-400000000001")
	assertNoError(t, err)
	assertContains(t, out, "app.example.com 1.2.3.4 - GET / 200")
}

func TestLogsKeepAnErrorOfTheAPI(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/proxies/00000000-0000-4000-8000-400000000001/logs", respond(400, map[string]interface{}{"message": "Bad Request"}))
	_, err := runArgs(t, ts, "proxy", "logs", "00000000-0000-4000-8000-400000000001")
	if err == nil || !strings.Contains(err.Error(), "Bad Request") {
		t.Fatalf("want the API's error, got %v", err)
	}
}

// Every resource's logs send exactly the query parameters its endpoint accepts (the API's OpenAPI document is the source):
// all five filters on /logs, and on /logs/tail only the ones the endpoint takes.
func TestLogsSendTheQueryParametersEachEndpointAccepts(t *testing.T) {
	all := []string{"endAt", "limit", "offset", "search", "startAt"}
	noPaging := []string{"endAt", "search", "startAt"}
	filters := []string{"--offset", "2", "--limit", "5", "--search", "err", "--start-at", "2026-01-01T00:00:00Z", "--end-at", "2026-01-02T00:00:00Z"}
	for _, tc := range []struct {
		name       string
		collection string
		ref        string
		logsPath   string   // below the resource
		tailPath   string   // "" when there is no /logs/tail endpoint
		tailParams []string // what the tail endpoint takes
		topType    string
		own        []string // the resource's own logs command, before the name
		extra      []string // flags the resource's own command needs
	}{
		{"serverlet", "/v2/serverlets", "web", "/logs", "", nil, "serverlet", []string{"serverlet", "logs"}, nil},
		{"proxy", "/v2/proxies", "app.example.com", "/logs", "/logs/tail", all, "proxy", []string{"proxy", "logs"}, nil},
		{"waf", "/v2/proxies", "app.example.com", "/waf/logs", "/waf/logs/tail", noPaging, "waf", []string{"proxy", "logs"}, []string{"--waf"}},
		{"dns", "/v2/dns", "example.com", "/logs", "/logs/tail", all, "dns", []string{"dns", "logs"}, nil},
		{"storage", "/v2/storages", "data", "/logs", "/logs/tail", noPaging, "storage", []string{"storage", "logs"}, nil},
		{"cron", "/v2/crons", "nightly", "/logs", "/logs/tail", noPaging, "cron", []string{"cron", "logs"}, nil},
	} {
		for _, via := range []string{"logs --type", "own command", "own tail command"} {
			if via == "own tail command" && (tc.name == "serverlet" || tc.name == "storage") {
				continue // they have no `logs tail`
			}
			for _, tail := range []bool{false, true} {
				if via == "own tail command" && !tail {
					continue
				}
				name := tc.name + " / " + via
				if tail {
					name += " / --tail"
				}
				t.Run(name, func(t *testing.T) {
					ts := newTestServer(t)
					id := "00000000-0000-4000-8000-" + "00000000abcd"
					item := map[string]any{"id": id, "name": tc.ref, "domain": tc.ref}
					ts.on("GET", tc.collection, respond(200, []any{item}))
					got := map[string]url.Values{}
					for _, suffix := range []string{tc.logsPath, tc.tailPath} {
						if suffix == "" {
							continue
						}
						ts.on("GET", tc.collection+"/"+id+suffix, func(w http.ResponseWriter, r *http.Request) {
							got[r.URL.Path] = r.URL.Query()
							respond(200, []any{map[string]any{"message": "line"}})(w, r)
						})
					}
					var args []string
					if via == "logs --type" {
						args = append([]string{"logs", "--type", tc.topType, tc.ref, "--workspace", logsWorkspace}, filters...)
					} else if via == "own tail command" {
						args = append(append(append(append([]string{}, tc.own...), "tail", tc.ref, "--workspace", logsWorkspace), tc.extra...), filters...)
					} else {
						args = append(append(append([]string{}, tc.own...), tc.ref, "--workspace", logsWorkspace), tc.extra...)
						args = append(args, filters...)
					}
					if tail && via != "own tail command" {
						args = append(args, "--tail")
					}
					args = append(args, "--live=false")
					out, err := runArgs(t, ts, args...)
					assertNoError(t, err)
					assertContains(t, out, "line")
					wantPath, wantParams := tc.collection+"/"+id+tc.logsPath, all
					if tail && tc.tailPath != "" {
						wantPath, wantParams = tc.collection+"/"+id+tc.tailPath, tc.tailParams
					}
					query, ok := got[wantPath]
					if !ok {
						t.Fatalf("%s was not read, got %v", wantPath, got)
					}
					var sent []string
					for key := range query {
						if key != "workspaceId" {
							sent = append(sent, key)
						}
					}
					sort.Strings(sent)
					if strings.Join(sent, ",") != strings.Join(wantParams, ",") {
						t.Fatalf("%s got %v, the endpoint takes %v", wantPath, sent, wantParams)
					}
					if query.Get("search") != "err" || query.Get("startAt") == "" {
						t.Fatalf("the filters must carry their values: %v", query)
					}
				})
			}
		}
	}
}

// A server's logs also name which logs: the node's own output unless --type, --id or --instance say otherwise.
func TestServerLogsSendTheirOwnParameters(t *testing.T) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, logsWorkspace)
	id := "00000000-0000-4000-8000-600000000001"
	ts.on("GET", "/v2/servers", respond(200, []any{map[string]any{"id": id, "name": "node-1"}}))
	var query url.Values
	ts.on("GET", "/v2/servers/"+id+"/logs", func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		respond(200, []any{map[string]any{"message": "line"}})(w, r)
	})
	_, err := runArgs(t, ts, "server", "logs", "node-1", "--type", "proxy", "--id", "p-1", "--instance", "i-1", "--limit", "3", "--search", "x", "--live=false")
	assertNoError(t, err)
	for key, want := range map[string]string{"type": "proxy", "id": "p-1", "instanceId": "i-1", "limit": "3", "search": "x"} {
		if query.Get(key) != want {
			t.Errorf("%s = %q, want %q (query %v)", key, query.Get(key), want, query)
		}
	}
	_, err = runArgs(t, ts, "server", "logs", "node-1", "--live=false")
	assertNoError(t, err)
	if query.Get("type") != "stdout" {
		t.Errorf("without --type a server's logs are its own output: %v", query)
	}
}
