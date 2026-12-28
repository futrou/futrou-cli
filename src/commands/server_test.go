package commands

import (
	"github.com/gorilla/websocket"
	"net/http"
	"strings"
	"testing"
)

func TestServerLs(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/servers", respond(200, []interface{}{map[string]interface{}{"id": "00000000-0000-4000-8000-600000000001", "name": "edge-1"}}))
	for _, args := range [][]string{{"server", "ls", "--workspace", "11111111-1111-1111-1111-111111111111"}, {"servers", "list", "--workspace", "11111111-1111-1111-1111-111111111111"}} {
		out, err := runArgs(t, ts, args...)
		assertNoError(t, err)
		assertContains(t, out, "00000000-0000-4000-8000-600000000001")
	}
}

func TestServerCreate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/servers", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, map[string]interface{}{"id": "00000000-0000-4000-8000-600000000001"})(w, r)
	})
	out, err := runArgs(t, ts, "server", "create", "--name", "edge-1", "--region", "reg-1")
	assertNoError(t, err)
	assertContains(t, out, "created")
	if received["name"] != "edge-1" || received["regionId"] != "reg-1" {
		t.Fatalf("unexpected body: %v", received)
	}
}

func TestServerUpdate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("PATCH", "/v2/servers/00000000-0000-4000-8000-600000000001", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(200, map[string]interface{}{"id": "00000000-0000-4000-8000-600000000001"})(w, r)
	})
	_, err := runArgs(t, ts, "server", "update", "--ipv4", "192.0.2.1", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	if received["ipv4"] != "192.0.2.1" {
		t.Fatalf("unexpected body: %v", received)
	}
	_, err = runArgs(t, ts, "server", "update", "00000000-0000-4000-8000-600000000001")
	assertError(t, err)
}

func TestServerRm(t *testing.T) {
	ts := newTestServer(t)
	ts.on("DELETE", "/v2/servers/00000000-0000-4000-8000-600000000001", respondEmpty)
	_, err := runArgs(t, ts, "server", "rm", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	_, err = runArgs(t, ts, "server", "rm")
	assertError(t, err)
}

func TestServerLogsAndMetrics(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "5" {
			t.Errorf("expected limit=5, got %q", r.URL.RawQuery)
		}
		respond(200, []interface{}{map[string]interface{}{"message": "hello-log"}})(w, r)
	})
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/metrics", respond(200, map[string]interface{}{"cpu": "metric-value"}))

	out, err := runArgs(t, ts, "server", "logs", "--live=false", "--limit", "5", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	assertContains(t, out, "hello-log")

	out, err = runArgs(t, ts, "server", "metrics", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	assertContains(t, out, "metric-value")
}

func TestServerLogsTypeIDAndInstanceParams(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/logs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("type") != "serverlet" || q.Get("id") != "00000000-0000-4000-8000-100000000001" || q.Get("instanceId") != "i-1" {
			t.Errorf("unexpected query: %q", r.URL.RawQuery)
		}
		respond(200, []any{map[string]any{"message": "srv-line"}})(w, r)
	})
	out, err := runArgs(t, ts, "server", "logs", "--live=false", "--type", "serverlet", "--id", "00000000-0000-4000-8000-100000000001", "--instance-id", "i-1", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	assertContains(t, out, "srv-line")
}

func TestServerLogsInstanceFlagAndItsOlderName(t *testing.T) {
	for _, flag := range []string{"--instance", "--instance-id"} {
		ts := newTestServer(t)
		ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/logs", func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("instanceId"); got != "i-7" {
				t.Errorf("%s: instanceId = %q, query %q", flag, got, r.URL.RawQuery)
			}
			respond(200, []any{map[string]any{"message": "srv-line"}})(w, r)
		})
		out, err := runArgs(t, ts, "server", "logs", "--live=false", flag, "i-7", "00000000-0000-4000-8000-600000000001")
		assertNoError(t, err)
		assertContains(t, out, "srv-line")
	}
	help, _ := runArgs(t, newTestServer(t), "server", "logs", "--help")
	if strings.Contains(help, "--instance-id") || !strings.Contains(help, "--instance") {
		t.Errorf("the help shows the old name:\n%s", help)
	}
}

func TestServerShowAndRemovedSubcommands(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001", respond(200, map[string]any{"id": "00000000-0000-4000-8000-600000000001", "name": "edge-detail"}))
	out, err := runArgs(t, ts, "server", "show", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	assertContains(t, out, "edge-detail")
	help, _ := runArgs(t, ts, "server", "--help")
	for _, removed := range []string{"reset-join", "leave"} {
		if strings.Contains(help, removed) {
			t.Errorf("server %s was removed but is still listed:\n%s", removed, help)
		}
	}
	for _, sub := range []string{"show", "metrics", "logs", "update", "rm"} {
		_, err := runArgs(t, ts, "server", sub)
		assertError(t, err)
	}
}

func TestServerLsRegionFilterAndErrors(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/servers", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("regionId") != "reg-1" {
			t.Errorf("expected regionId=reg-1, got %q", r.URL.RawQuery)
		}
		respond(200, []any{map[string]any{"id": "00000000-0000-4000-8000-600000000001"}})(w, r)
	})
	_, err := runArgs(t, ts, "server", "ls", "--workspace", "11111111-1111-1111-1111-111111111111", "--region", "reg-1")
	assertNoError(t, err)

	failing := newTestServer(t)
	failing.on("GET", "/v2/servers", respond(500, fixtureAPIError("boom")))
	failing.on("POST", "/v2/servers", respond(422, fixtureAPIError("invalid")))
	failing.on("PATCH", "/v2/servers/00000000-0000-4000-8000-600000000001", respond(404, fixtureAPIError("nope")))
	failing.on("DELETE", "/v2/servers/00000000-0000-4000-8000-600000000001", respond(404, fixtureAPIError("nope")))
	for _, args := range [][]string{{"server", "ls", "--workspace", "11111111-1111-1111-1111-111111111111"}, {"server", "create", "--name", "x"}, {"server", "update", "--name", "x", "00000000-0000-4000-8000-600000000001"}, {"server", "rm", "00000000-0000-4000-8000-600000000001"}} {
		_, err := runArgs(t, failing, args...)
		assertError(t, err)
	}
}

func TestServerCreateWithWorkspaceAndJSON(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/servers", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, map[string]interface{}{"id": "00000000-0000-4000-8000-600000000001"})(w, r)
	})
	out, err := runArgs(t, ts, "--log-format", "json", "server", "create", "--name", "edge", "--workspace", "11111111-1111-1111-1111-111111111111")
	assertNoError(t, err)
	assertContains(t, out, "00000000-0000-4000-8000-600000000001")
	if received["workspaceId"] != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("unexpected body: %v", received)
	}
}

func TestServerCommandsRequireAnID(t *testing.T) {
	ts := newTestServer(t)
	for _, args := range [][]string{{"server", "show"}, {"server", "rm"}, {"server", "metrics"}, {"server", "update", "--name", "x"}, {"server", "logs"}} {
		_, err := runArgs(t, ts, args...)
		assertError(t, err)
	}
}

func TestServerCommandsReportAPIFailures(t *testing.T) {
	ts := newTestServer(t)
	for _, route := range []struct{ method, path string }{
		{"GET", "/v2/servers"}, {"GET", "/v2/servers/00000000-0000-4000-8000-600000000001"}, {"POST", "/v2/servers"},
		{"PATCH", "/v2/servers/00000000-0000-4000-8000-600000000001"}, {"DELETE", "/v2/servers/00000000-0000-4000-8000-600000000001"}, {"GET", "/v2/servers/00000000-0000-4000-8000-600000000001/metrics"},
	} {
		ts.on(route.method, route.path, respond(500, map[string]string{"message": "boom"}))
	}
	for _, args := range [][]string{
		{"server", "ls", "--workspace", "11111111-1111-1111-1111-111111111111"}, {"server", "show", "00000000-0000-4000-8000-600000000001"}, {"server", "create", "--name", "x"},
		{"server", "update", "--name", "y", "00000000-0000-4000-8000-600000000001"}, {"server", "rm", "00000000-0000-4000-8000-600000000001"}, {"server", "metrics", "00000000-0000-4000-8000-600000000001"},
	} {
		_, err := runArgs(t, ts, args...)
		if err == nil {
			t.Errorf("%v must fail when the API answers 500", args)
		}
	}
}

func TestServerShowAndMetricsPrintTheResponse(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001", respond(200, map[string]any{"id": "00000000-0000-4000-8000-600000000001", "name": "edge-1"}))
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/metrics", respond(200, map[string]any{"cpu": 12}))
	out, err := runArgs(t, ts, "server", "show", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	assertContains(t, out, "edge-1")
	out, err = runArgs(t, ts, "server", "metrics", "00000000-0000-4000-8000-600000000001")
	assertNoError(t, err)
	assertContains(t, out, "CPU:")
}

func TestServerLsFiltersByRegion(t *testing.T) {
	ts := newTestServer(t)
	var query string
	ts.on("GET", "/v2/servers", func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		respond(200, []any{})(w, r)
	})
	_, err := runArgs(t, ts, "server", "ls", "--workspace", "11111111-1111-1111-1111-111111111111", "--region", "reg-eu")
	assertNoError(t, err)
	if !strings.Contains(query, "reg-eu") {
		t.Fatalf("the region filter must reach the API: %q", query)
	}
}

func TestServerShellAndExecValidateTheirArguments(t *testing.T) {
	ts := newTestServer(t)
	for args, want := range map[string]string{
		"server shell": "missing the server to act on",
		"server exec":  "missing the server to act on",
		"server exec 00000000-0000-4000-8000-600000000001":    "command required",
		"server exec 00000000-0000-4000-8000-600000000001 --": "command required",
	} {
		_, err := runArgs(t, ts, strings.Fields(args)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error = %v, want %q", args, err, want)
		}
	}
}

func TestServerShellURLTargetsTheServer(t *testing.T) {
	got, err := serverShellURL("https://api.futrou.com", "00000000-0000-4000-8000-600000000001")
	if err != nil || got != "wss://api.futrou.com/v2/servers/00000000-0000-4000-8000-600000000001/shell" {
		t.Fatalf("url = %s, %v", got, err)
	}
}

const namedServerID = "00000000-0000-4000-8000-600000000001"

func namedServers(t *testing.T) (*testServer, *[]string) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, logsWorkspace) // the login default: a name is looked up in a workspace
	queries := &[]string{}
	ts.on("GET", "/v2/servers", func(w http.ResponseWriter, r *http.Request) {
		*queries = append(*queries, r.URL.RawQuery)
		respond(200, []any{
			map[string]any{"id": namedServerID, "name": "atmero"},
			map[string]any{"id": "00000000-0000-4000-8000-600000000002", "name": "twin"},
			map[string]any{"id": "00000000-0000-4000-8000-600000000003", "name": "twin"},
		})(w, r)
	})
	return ts, queries
}

func TestServerShellTakesANameOrAnID(t *testing.T) {
	for _, ref := range []string{"atmero", namedServerID} {
		ts, queries := namedServers(t)
		ts.on("GET", "/v2/servers/"+namedServerID+"/shell", func(w http.ResponseWriter, r *http.Request) {
			conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			announce(conn, testSession, "new", 0, 0)
			conn.WriteMessage(websocket.BinaryMessage, []byte("$ "))
			readUntil(conn, "x")
		})
		out, err := runArgs(t, ts, "server", "shell", ref, "--detached", "--workspace", "11111111-1111-1111-1111-111111111111")
		assertNoError(t, err)
		assertContains(t, out, namedServerID+"."+testSession)
		if ref == namedServerID && len(*queries) != 0 {
			t.Errorf("an ID must not be looked up: %q", *queries)
		}
		if ref == "atmero" && (len(*queries) != 1 || !strings.Contains((*queries)[0], "workspaceId=11111111")) {
			t.Errorf("the name must be looked up in the workspace: %q", *queries)
		}
	}
}

func TestServerExecAndShowTakeAName(t *testing.T) {
	fastShellTimes(t) // the refused dial is retried without the real delays
	ts, _ := namedServers(t)
	dialed := false
	ts.on("GET", "/v2/servers/"+namedServerID+"/shell", func(w http.ResponseWriter, r *http.Request) {
		dialed = true
		respond(403, map[string]any{"message": "refused"})(w, r)
	})
	if _, err := runArgs(t, ts, "server", "exec", "atmero", "--", "ls"); err == nil || !dialed {
		t.Fatalf("exec must dial the server the name stands for: dialed %v, err %v", dialed, err)
	}
	ts.on("GET", "/v2/servers/"+namedServerID, respond(200, map[string]any{"id": namedServerID, "hostname": "atmero.example"}))
	out, err := runArgs(t, ts, "server", "show", "atmero")
	assertNoError(t, err)
	assertContains(t, out, "atmero.example")
}

func TestServerNamesThatMatchNoneOrSeveralAreErrors(t *testing.T) {
	ts, _ := namedServers(t)
	for args, want := range map[string]string{
		"server shell nope":      `no server named "nope"`,
		"server exec twin -- ls": `more than one server is named "twin"`,
		"server show nope":       `no server named "nope"`,
	} {
		_, err := runArgs(t, ts, strings.Fields(args)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error = %v, want %q", args, err, want)
		}
	}
}

// The API refuses a server's logs without a type: both ways to ask for them send the node's own output by default.
func TestServerLogsAskForTheNodesOwnOutputWhenNoTypeIsGiven(t *testing.T) {
	for _, args := range [][]string{
		{"server", "logs", "--live=false", "00000000-0000-4000-8000-600000000001"},
		{"logs", "--live=false", "--type", "server", "00000000-0000-4000-8000-600000000001", "--workspace", logsWorkspace},
	} {
		ts := newTestServer(t)
		ts.on("GET", "/v2/servers", respond(200, []any{map[string]any{"id": "00000000-0000-4000-8000-600000000001", "name": "node-1"}}))
		ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001/logs", func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("type"); got != "stdout" {
				t.Errorf("%v: type = %q, query %q", args, got, r.URL.RawQuery)
			}
			respond(200, []any{map[string]any{"message": "node-line"}})(w, r)
		})
		out, err := runArgs(t, ts, args...)
		assertNoError(t, err)
		assertContains(t, out, "node-line")
	}
}

func TestServerRestart(t *testing.T) {
	ts := newTestServer(t)
	const id = "00000000-0000-4000-8000-100000000001"
	calls := 0
	ts.on("POST", "/v2/servers/"+id+"/restart", func(w http.ResponseWriter, r *http.Request) {
		calls++
		respond(202, map[string]any{"restarting": true})(w, r)
	})
	out, err := runArgs(t, ts, "server", "restart", id)
	assertNoError(t, err)
	assertContains(t, out, "✓ Server restart")
	out, err = runArgs(t, ts, "--log-format", "json", "server", "restart", id)
	assertNoError(t, err)
	assertContains(t, out, "restart")
	if strings.Contains(out, "✓") {
		t.Errorf("JSON output has no confirmation line: %s", out)
	}
	if calls != 2 {
		t.Errorf("calls = %d", calls)
	}
	_, err = runArgs(t, ts, "server", "restart")
	assertError(t, err)
	ts.on("POST", "/v2/servers/"+id+"/restart", respond(403, fixtureAPIError("not allowed")))
	_, err = runArgs(t, ts, "server", "restart", id)
	assertError(t, err)
}

func TestServerListByStatus(t *testing.T) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, "")
	withWorkingDirectory(t, t.TempDir())
	var got []string
	ts.on("GET", "/v2/servers", func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()["status"]
		respond(200, []map[string]any{{"id": "s1", "name": "node-1", "status": "offline"}})(w, r)
	})
	out, err := runArgs(t, ts, "server", "ls", "--status", "offline", "--status", "Degraded")
	assertNoError(t, err)
	assertContains(t, out, "offline") // shown in the table
	if len(got) != 2 || got[0] != "offline" || got[1] != "degraded" {
		t.Errorf("status = %v", got)
	}
	_, err = runArgs(t, ts, "server", "ls", "--status", "broken")
	assertError(t, err)
	assertContains(t, err.Error(), "online, degraded, offline, pending")
}

// Cloud no longer takes the port of a node (the node sends it when it joins), so the old flag says
// so instead of being silently ignored.
func TestServerUpdateNoLongerTakesAnAPIPort(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "server", "update", "00000000-0000-4000-8000-100000000001", "--api-port", "9000")
	assertError(t, err)
	assertContains(t, err.Error(), "--api-port")
	assertContains(t, err.Error(), "joins")
}

func TestServerCreateInTheWorkspaceChosenAtLogin(t *testing.T) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, "00000000-0000-4000-8000-0000000000aa")
	withWorkingDirectory(t, t.TempDir())
	var body map[string]any
	ts.on("POST", "/v2/servers", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &body)
		respond(201, map[string]any{"id": "s1", "name": "node-1"})(w, r)
	})
	_, err := runArgs(t, ts, "server", "create", "--name", "node-1")
	assertNoError(t, err)
	if body["workspaceId"] != "00000000-0000-4000-8000-0000000000aa" {
		t.Errorf("body = %v", body)
	}
}

// An API that does not know the status filter yet returns every server: only the asked ones are shown.
func TestServerListByStatusOnAnAPIThatIgnoresTheFilter(t *testing.T) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, "")
	withWorkingDirectory(t, t.TempDir())
	ts.on("GET", "/v2/servers", respond(200, []map[string]any{
		{"id": "s1", "name": "node-up", "status": "online"},
		{"id": "s2", "name": "node-down", "status": "offline"},
	}))
	for _, format := range [][]string{nil, {"--log-format", "json"}} {
		out, err := runArgs(t, ts, append(append([]string{}, format...), "server", "ls", "--status", "offline")...)
		assertNoError(t, err)
		assertContains(t, out, "node-down")
		if strings.Contains(out, "node-up") {
			t.Errorf("an online server is listed: %s", out)
		}
	}
}
