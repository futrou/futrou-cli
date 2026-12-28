package commands

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMetricsAction(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000099/metrics", respond(200, map[string]any{"queries": "dns-metric"}))
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/metrics", respond(200, map[string]any{"bytes": "storage-metric"}))
	ts.on("GET", "/v2/proxies/00000000-0000-4000-8000-400000000001/metrics", respond(200, map[string]any{"requests": "proxy-metric"}))

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"dns", "metrics", "00000000-0000-4000-8000-300000000099"}, "dns-metric"},
		{[]string{"storage", "metrics", "00000000-0000-4000-8000-500000000001"}, "storage-metric"},
		{[]string{"proxy", "metrics", "00000000-0000-4000-8000-400000000001"}, "proxy-metric"},
	} {
		out, err := runArgs(t, ts, c.args...)
		assertNoError(t, err)
		assertContains(t, out, c.want)
	}
	for _, resource := range []string{"dns", "storage"} {
		_, err := runArgs(t, ts, resource, "metrics")
		assertError(t, err)
	}
}

func TestLogQuery_allParams(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/proxies/00000000-0000-4000-8000-400000000001/logs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		want := map[string]string{"offset": "10", "limit": "50", "search": "error", "startAt": "2026-01-01", "endAt": "2026-01-02"}
		for k, v := range want {
			if q.Get(k) != v {
				t.Errorf("expected %s=%s, got %q", k, v, q.Get(k))
			}
		}
		respond(200, []any{})(w, r)
	})
	_, err := runArgs(t, ts, "proxy", "logs", "--live=false", "--offset", "10", "--limit", "50", "--search", "error",
		"--start-at", "2026-01-01", "--end-at", "2026-01-02", "00000000-0000-4000-8000-400000000001")
	assertNoError(t, err)
}

func TestMetricsAction_apiError(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000099/metrics", respond(500, fixtureAPIError("boom")))
	_, err := runArgs(t, ts, "dns", "metrics", "00000000-0000-4000-8000-300000000099")
	assertError(t, err)
}

func TestLogFlagsDefaultsAndQuery(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("no log flags set, expected no query, got %q", r.URL.RawQuery)
		}
		respond(200, []any{})(w, r)
	})
	_, err := runArgs(t, ts, "storage", "logs", "--live=false", "00000000-0000-4000-8000-500000000001")
	assertNoError(t, err)
}

func TestWriteJSONError(t *testing.T) {
	var buf bytes.Buffer
	writeJSONError(&buf, 422, map[string]string{"message": "bad"})
	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil || decoded["status"] != float64(422) || decoded["error"].(map[string]any)["message"] != "bad" {
		t.Fatalf("output = %s (%v)", buf.String(), err)
	}
	buf.Reset()
	writeJSONError(&buf, 500, make(chan int)) // cannot be marshaled: still prints something
	if strings.TrimSpace(buf.String()) == "" {
		t.Fatal("an unmarshalable body must still be reported")
	}
}

func TestPrintJSONAndIsJSON(t *testing.T) {
	if isJSON(nil) {
		t.Fatal("a nil context is never JSON")
	}
	if err := printJSON(make(chan int)); err == nil {
		t.Fatal("an unmarshalable value must be an error")
	}
	var err error
	out := captureStdout(t, func() { err = printJSON(map[string]any{"a": 1}) })
	if err != nil || out != "{\n  \"a\": 1\n}\n" {
		t.Fatalf("printJSON wrote %q, %v", out, err)
	}
}

func TestPrintTableShapes(t *testing.T) {
	cols := []string{"id", "name"}
	for name, tc := range map[string]struct {
		data any
		want string
	}{
		"rows":            {[]any{map[string]any{"id": "1", "name": "web"}}, "web"},
		"wrapped in data": {map[string]any{"data": []any{map[string]any{"id": "2", "name": "api"}}}, "api"},
		"empty list":      {[]any{}, "No results."},
		"empty wrapper":   {map[string]any{"data": []any{}}, "data"},
		"not a table":     {"plain text", "plain text"},
		"missing column":  {[]any{map[string]any{"id": "3"}}, "3"},
		"unmarshalable":   {make(chan int), "0x"},
	} {
		t.Run(name, func(t *testing.T) {
			out := captureStdout(t, func() { printTable(tc.data, cols) })
			if !strings.Contains(out, tc.want) {
				t.Fatalf("output = %q, want it to contain %q", out, tc.want)
			}
		})
	}
	out := captureStdout(t, func() {
		printTable([]any{map[string]any{"id": "1", "name": "a"}, map[string]any{"id": "22222", "name": "b"}}, cols)
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 3 || !strings.HasSuffix(lines[0], "ID") {
		t.Fatalf("table = %q", out)
	}
}

func TestUpperFirst(t *testing.T) {
	for in, want := range map[string]string{"": "", "network": "Network", "DNS zone": "DNS zone", "élan": "Élan"} {
		if got := upperFirst(in); got != want {
			t.Errorf("upperFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintTableSeparatorMatchesColumnWidth(t *testing.T) {
	out := captureStdout(t, func() {
		printTable([]any{map[string]any{"id": "1", "name": "abcd"}}, []string{"id", "name"})
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 3 || lines[1] != "----  --" {
		t.Fatalf("separator = %q in %q", lines[1], out)
	}
}

func TestTableHeaders(t *testing.T) {
	for in, want := range map[string]string{"id": "ID", "name": "NAME", "createdAt": "CREATED AT", "regionId": "REGION ID", "projectId": "PROJECT ID", "displayName": "DISPLAY NAME", "ipv4": "IPV4", "modifiedAt": "MODIFIED AT"} {
		if got := tableHeader(in); got != want {
			t.Errorf("tableHeader(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTableCells(t *testing.T) {
	long := strings.Repeat("x", 80)
	for name, tc := range map[string]struct {
		col  string
		row  map[string]any
		want string
	}{
		"missing":              {"a", map[string]any{}, "-"},
		"null":                 {"a", map[string]any{"a": nil}, "-"},
		"empty":                {"a", map[string]any{"a": ""}, "-"},
		"true":                 {"a", map[string]any{"a": true}, "yes"},
		"false":                {"a", map[string]any{"a": false}, "no"},
		"whole number":         {"cpu", map[string]any{"cpu": 8.0}, "8"},
		"decimal":              {"cpu", map[string]any{"cpu": 0.5}, "0.5"},
		"ram in GB":            {"ram", map[string]any{"ram": 20480.0}, "20 GiB"},
		"ram fraction":         {"ram", map[string]any{"ram": 1536.0}, "1.5 GiB"},
		"ram in MB":            {"ram", map[string]any{"ram": 512.0}, "512 MiB"},
		"storage size":         {"size", map[string]any{"size": 10.0}, "10 GiB"},
		"file size":            {"size", map[string]any{"size": 2048.0, "path": "/a"}, "2.0 KiB"},
		"version size":         {"size", map[string]any{"size": 0.0, "number": 1.0}, "0 B"},
		"text":                 {"name", map[string]any{"name": "web"}, "web"},
		"long text is cut":     {"target", map[string]any{"target": long}, strings.Repeat("x", maxCell-1) + "…"},
		"image is cut shorter": {"image", map[string]any{"image": long}, strings.Repeat("x", 31) + "…"},
		"image digest":         {"image", map[string]any{"image": "node:22-trixie@sha256:f92a4668ece057eff6b83ed531b5f6277892b5c8fa8c1df4ea4ef470bf92b91e"}, "node:22-trixie@f92a466"},
		"short image":          {"image", map[string]any{"image": "nginx:latest"}, "nginx:latest"},
		"list":                 {"a", map[string]any{"a": []any{"x"}}, `["x"]`},
		"not a time":           {"createdAt", map[string]any{"createdAt": "yesterday"}, "yesterday"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := tableCell(tc.col, tc.row); got != tc.want {
				t.Errorf("tableCell = %q, want %q", got, tc.want)
			}
		})
	}
	stamp := "2026-11-28T12:11:09.239+01:00"
	parsed, _ := time.Parse(time.RFC3339, stamp)
	if got, want := tableCell("createdAt", map[string]any{"createdAt": stamp}), parsed.Local().Format("2006-01-02 15:04"); got != want {
		t.Errorf("time = %q, want %q", got, want)
	}
}

func TestPrintTableIsAlignedAndHasNoTrailingSpaces(t *testing.T) {
	rows := []any{
		map[string]any{"id": "01a221da-1143-7547-98d5-257f8c8bc28e", "name": "karto-runner", "image": "node:22-trixie", "status": "pending", "cpu": 8.0, "ram": 20480.0, "createdAt": "2026-11-28T12:11:09.239+01:00"},
		map[string]any{"id": "01a217bc-ed33-769d-adf3-e2547bd38a54", "name": "karto", "image": "node:22-trixie@sha256:f92a4668ece057eff6b83ed531b5f6277892b5c8fa8c1df4ea4ef470bf92b91e", "status": "pending", "cpu": 8.0, "ram": 20480.0, "createdAt": "2026-11-26T13:03:07.330+01:00"},
	}
	out := captureStdout(t, func() {
		printTable(rows, []string{"id", "name", "image", "status", "cpu", "ram", "createdAt"})
	})
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("table = %q", out)
	}
	if !strings.Contains(lines[0], "CREATED AT") || strings.Contains(lines[0], "CREATEDAT") {
		t.Errorf("header = %q", lines[0])
	}
	for _, line := range lines {
		if line != strings.TrimRight(line, " ") {
			t.Errorf("trailing spaces in %q", line)
		}
	}
	column := len([]rune(lines[0][:strings.Index(lines[0], "STATUS")]))
	for _, line := range lines[2:] {
		if !strings.HasPrefix(string([]rune(line)[column:]), "pending") {
			t.Errorf("columns are not aligned: %q", line)
		}
	}
	if !strings.Contains(lines[3], "20 GiB") || !strings.Contains(lines[3], "node:22-trixie@f92a466") || len([]rune(lines[3])) > 36+2+12+2+maxCell+2+7+2+3+2+5+2+16 {
		t.Errorf("row = %q", lines[3])
	}
}

func TestDetailsTextIsReadable(t *testing.T) {
	got := detailsText(map[string]any{
		"id": "01a2", "name": "karto", "image": "node:22", "status": "pending", "cpu": 8.0, "ram": 20480.0,
		"createdAt": "2026-11-26T13:03:07.330+01:00", "createdAtUnix": 1795694587.0, "cwd": nil, "healthcheck": nil,
		"needs": []any{}, "networks": []any{"backend", "db"}, "regionId": "r-1", "internal": false,
		"mounts":  map[string]any{"st-1": "/data"},
		"scaling": map[string]any{"cpuPercent": 75.0, "upCooldown": 10.0},
		"empty":   map[string]any{},
	})
	for _, absent := range []string{"cwd", "Cwd", "Healthcheck", "Unix", "Needs", "Empty", "null", "{", "\""} {
		if strings.Contains(got, absent) {
			t.Errorf("%q must not show:\n%s", absent, got)
		}
	}
	collapsed := got
	for strings.Contains(collapsed, "  ") {
		collapsed = strings.ReplaceAll(collapsed, "  ", " ")
	}
	for _, want := range []string{"Name: karto", "ID: 01a2", "Image: node:22", "Status: pending", "CPU: 8", "RAM: 20 GiB", "Networks: backend, db", "Region ID: r-1", "Internal: no", "Mounts:\n st-1: /data", "Scaling:\n cpuPercent: 75"} {
		if !strings.Contains(collapsed, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "Name:") || strings.Index(got, "ID:") > strings.Index(got, "Image:") {
		t.Errorf("name, id and image come first:\n%s", got)
	}
	if !strings.Contains(got, "Created at:") {
		t.Errorf("times are labelled:\n%s", got)
	}
	column := strings.Index(got, "karto")
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "ID:") && strings.Index(line, "01a2") != column {
			t.Errorf("values are aligned: %q", line)
		}
	}
}

func TestShowPrintsDetailsAndJSONOnlyOnRequest(t *testing.T) {
	ts := newTestServer(t)
	const id = "00000000-0000-4000-8000-100000000001"
	ts.on("GET", "/v2/serverlets/"+id, respond(200, map[string]any{"id": id, "name": "karto", "cpu": 8, "ram": 20480, "cwd": nil}))
	out, err := runArgs(t, ts, "serverlet", "show", id)
	assertNoError(t, err)
	assertContains(t, out, "Name:")
	assertContains(t, out, "RAM:")
	if strings.Contains(out, `"name"`) || strings.Contains(out, "{") || strings.Contains(out, "INFO") {
		t.Errorf("text mode prints no JSON: %s", out)
	}
	out, err = runArgs(t, ts, "--log-format", "json", "serverlet", "show", id)
	assertNoError(t, err)
	assertContains(t, out, `"name": "karto"`)
}

func TestServerletListShowsMinMaxInstances(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []any{
		map[string]any{"id": "a", "name": "web", "image": "nginx", "minInstances": 1, "maxInstances": 3},
		map[string]any{"id": "b", "name": "job", "image": "nginx"},
	}))
	for _, id := range []string{"a", "b"} {
		ts.on("GET", "/v2/serverlets/"+id+"/instances", respond(200, []any{}))
	}
	out, err := runArgs(t, ts, "serverlet", "ls", "-w", "11111111-1111-1111-1111-111111111111")
	assertNoError(t, err)
	assertContains(t, out, "INSTA")
	assertContains(t, out, "1/3")
	out, err = runArgs(t, ts, "--log-format", "json", "serverlet", "ls", "-w", "11111111-1111-1111-1111-111111111111")
	assertNoError(t, err)
	assertContains(t, out, `"minInstances": 1`)
	if strings.Contains(out, "minMaxInstances") {
		t.Errorf("JSON is the API's own answer: %s", out)
	}
}

func TestTableEndsWithTheID(t *testing.T) {
	if got := idLast([]string{"id", "name", "createdAt"}); strings.Join(got, ",") != "name,createdAt,id" {
		t.Errorf("idLast = %v", got)
	}
	if got := idLast([]string{"name", "path"}); strings.Join(got, ",") != "name,path" {
		t.Errorf("no id, no change: %v", got)
	}
	out := captureStdout(t, func() {
		printTable([]any{map[string]any{"id": "01a2", "name": "web", "status": "ready"}}, []string{"id", "name", "status"})
	})
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if strings.Fields(lines[0])[2] != "ID" || strings.Fields(lines[2])[2] != "01a2" || strings.Fields(lines[2])[0] != "web" {
		t.Errorf("the ID is the last column:\n%s", out)
	}
}

func TestServerletListShowsMountsAndNetworksByName(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []any{
		map[string]any{"id": "a", "name": "web", "mounts": map[string]any{"st-1": "/data", "st-2": "/logs", "st-9": "/lost"}, "networks": []any{"net-2", "net-1", "net-9"}},
		map[string]any{"id": "b", "name": "job", "mounts": map[string]any{}, "networks": []any{}},
	}))
	ts.on("GET", "/v2/storages", respond(200, []any{map[string]any{"id": "st-1", "name": "data"}, map[string]any{"id": "st-2", "name": "logs"}}))
	ts.on("GET", "/v2/networks", respond(200, []any{map[string]any{"id": "net-1", "name": "backend"}, map[string]any{"id": "net-2", "name": "db"}}))
	for _, id := range []string{"a", "b"} {
		ts.on("GET", "/v2/serverlets/"+id+"/instances", respond(200, []any{}))
	}
	out, err := runArgs(t, ts, "serverlet", "ls", "-w", "11111111-1111-1111-1111-111111111111")
	assertNoError(t, err)
	for _, want := range []string{"MOUNTS", "NETWORKS", "data:/data, logs:/logs, st-9:/lost", "backend, db, net-9"} {
		assertContains(t, out, want)
	}
	if strings.Contains(out, "MIN/MAX") {
		t.Errorf("the instances column is called INSTA: %s", out)
	}
	out, err = runArgs(t, ts, "--log-format", "json", "serverlet", "ls", "-w", "11111111-1111-1111-1111-111111111111")
	assertNoError(t, err)
	if strings.Contains(out, "mountList") || strings.Contains(out, "networkList") {
		t.Errorf("JSON is the API's own answer: %s", out)
	}
}

// Proxies, serverlets and crons also have the metrics of their logs, and a proxy those of its WAF.
func TestMetricsFlagsPickTheOtherMetricsEndpoints(t *testing.T) {
	const (
		proxy     = "00000000-0000-4000-8000-400000000001"
		serverlet = "00000000-0000-4000-8000-100000000001"
		cron      = "00000000-0000-4000-8000-700000000001"
	)
	ts := newTestServer(t)
	for path, key := range map[string]string{
		"/v2/proxies/" + proxy + "/metrics":             "proxy-plain",
		"/v2/proxies/" + proxy + "/logs/metrics":        "proxy-logs",
		"/v2/proxies/" + proxy + "/waf/metrics":         "proxy-waf",
		"/v2/serverlets/" + serverlet + "/metrics":      "serverlet-plain",
		"/v2/serverlets/" + serverlet + "/logs/metrics": "serverlet-logs",
		"/v2/crons/" + cron + "/metrics":                "cron-plain",
		"/v2/crons/" + cron + "/logs/metrics":           "cron-logs",
	} {
		ts.on("GET", path, respond(200, map[string]any{"which": key}))
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"proxy", "metrics", proxy}, "proxy-plain"},
		{[]string{"proxy", "metrics", "--logs", proxy}, "proxy-logs"},
		{[]string{"proxy", "metrics", "--waf", proxy}, "proxy-waf"},
		{[]string{"serverlet", "metrics", serverlet}, "serverlet-plain"},
		{[]string{"serverlet", "metrics", "--logs", serverlet}, "serverlet-logs"},
		{[]string{"cron", "metrics", cron}, "cron-plain"},
		{[]string{"cron", "metrics", "--logs", cron}, "cron-logs"},
	} {
		out, err := runArgs(t, ts, tc.args...)
		assertNoError(t, err)
		assertContains(t, out, tc.want)
	}
	// only a proxy has a WAF
	_, err := runArgs(t, ts, "serverlet", "metrics", "--waf", serverlet)
	assertError(t, err)
}

// Data is printed as data: no time stamp or level in front of JSON, in either format.
func TestJSONOutputIsPlainJSON(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []map[string]any{{"id": "s1", "name": "web"}}))
	writeCLIConfig(t, ts.URL, "00000000-0000-4000-8000-0000000000aa")
	withWorkingDirectory(t, t.TempDir())
	out, err := runArgs(t, ts, "--log-format", "json", "serverlet", "ls")
	assertNoError(t, err)
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 || rows[0]["name"] != "web" {
		t.Fatalf("output = %q: %v", out, err)
	}
}

func TestCreatesAndShowsPrintNoRawJSON(t *testing.T) {
	ts := newTestServer(t)
	const zone, id = "00000000-0000-4000-8000-300000000001", "00000000-0000-4000-8000-100000000001"
	record := map[string]any{"id": "r1", "name": "www", "type": "A", "value": "192.0.2.1"}
	ts.on("POST", "/v2/projects", respond(201, map[string]any{"id": "p1", "name": "demo"}))
	ts.on("POST", "/v2/servers", respond(201, map[string]any{"id": "s1", "name": "node-1"}))
	ts.on("POST", "/v2/dns/"+zone+"/records", respond(201, record))
	ts.on("GET", "/v2/dns/"+zone+"/records/r1", respond(200, record))
	ts.on("GET", "/v2/serverlets/"+id+"/instances/i1/metrics", respond(200, map[string]any{"1h": map[string]any{"avgCpu": 0.5, "dataPoints": []any{map[string]any{"a": 1}, map[string]any{"a": 2}}}}))
	writeCLIConfig(t, ts.URL, "00000000-0000-4000-8000-0000000000aa")
	withWorkingDirectory(t, t.TempDir())
	for _, args := range [][]string{
		{"project", "create", "--name", "demo"},
		{"server", "create", "--name", "node-1"},
		{"dns", "record", "create", zone, "--name", "www", "--type", "A", "--value", "192.0.2.1"},
		{"dns", "record", "show", zone, "r1"},
		{"serverlet", "instance", "metrics", id, "i1"},
	} {
		out, err := runArgs(t, ts, args...)
		assertNoError(t, err)
		if strings.Contains(out, "INFO:") || strings.Contains(out, "{") {
			t.Errorf("%v printed raw JSON: %s", args, out)
		}
		if args[len(args)-1] == "i1" && !strings.Contains(out, "2 points") {
			t.Errorf("data points are not summed up: %s", out)
		}
	}
}

func TestActionsSayWhatWasDone(t *testing.T) {
	ts := newTestServer(t)
	const id = "00000000-0000-4000-8000-100000000001"
	for _, action := range []string{"start", "stop", "restart", "wake"} {
		ts.on("POST", "/v2/serverlets/"+id+"/"+action, respond(204, nil))
	}
	ts.on("PATCH", "/v2/crons/"+id, respond(200, map[string]any{"id": id}))
	for want, args := range map[string][]string{
		"✓ Serverlet started": {"serverlet", "start", id}, "✓ Serverlet stopped": {"serverlet", "stop", id},
		"✓ Serverlet restarted": {"serverlet", "restart", id}, "✓ Serverlet woken": {"serverlet", "wake", id},
		"✓ Cron paused": {"cron", "pause", id}, "✓ Cron resumed": {"cron", "resume", id},
	} {
		out, err := runArgs(t, ts, args...)
		assertNoError(t, err)
		assertContains(t, out, want)
	}
}
