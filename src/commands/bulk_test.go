package commands

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/urfave/cli/v2"
)

// bulkServer is a cloud with the workspace "acme", its project "demo" and two
// storages, two serverlets and a proxy.
func bulkServer(t *testing.T) (*testServer, *cloud) {
	t.Helper()
	ts, c := newCloudServer(t)
	c.add("/v2/projects", map[string]any{"id": "proj-2", "name": "other", "workspaceId": "ws-1"})
	c.add("/v2/storages", map[string]any{"id": "st-a", "name": "1", "size": 1.0, "projectId": "proj-1", "workspaceId": "ws-1"})
	c.add("/v2/storages", map[string]any{"id": "st-b", "name": "2", "size": 1.0, "projectId": "proj-1", "workspaceId": "ws-1"})
	c.add("/v2/storages", map[string]any{"id": "st-c", "name": "1", "size": 1.0, "projectId": "proj-2", "workspaceId": "ws-1"})
	c.add("/v2/serverlets", map[string]any{"id": "sl-a", "name": "web", "projectId": "proj-1", "workspaceId": "ws-1"})
	c.add("/v2/serverlets", map[string]any{"id": "sl-b", "name": "api", "projectId": "proj-1", "workspaceId": "ws-1"})
	c.add("/v2/proxies", map[string]any{"id": "px-a", "domain": "www.example.com", "projectId": "proj-1", "workspaceId": "ws-1"})
	return ts, c
}

func idsOf(c *cloud, path string) []string {
	var ids []string
	for _, item := range c.items[path] {
		ids = append(ids, item["id"].(string))
	}
	return ids
}

func TestBulkRmByNameDeletesEach(t *testing.T) {
	ts, c := bulkServer(t)
	out, err := runArgs(t, ts, "serverlet", "rm", "web", "api", "--workspace", "acme")
	assertNoError(t, err)
	assertContains(t, out, "✓ 2 serverlets deleted: web, api")
	if len(c.items["/v2/serverlets"]) != 0 {
		t.Errorf("serverlets = %v", c.items["/v2/serverlets"])
	}
}

func TestBulkRmOneKeepsTheSingleOutput(t *testing.T) {
	ts, c := bulkServer(t)
	out, err := runArgs(t, ts, "serverlet", "rm", "web", "--workspace", "acme")
	assertNoError(t, err)
	assertContains(t, out, "✓ Serverlet deleted")
	if got := idsOf(c, "/v2/serverlets"); len(got) != 1 || got[0] != "sl-b" {
		t.Errorf("serverlets = %v", got)
	}
}

func TestBulkRmUnknownNameChangesNothing(t *testing.T) {
	ts, c := bulkServer(t)
	_, err := runArgs(t, ts, "serverlet", "rm", "web", "ghost", "--workspace", "acme")
	assertError(t, err)
	assertContains(t, err.Error(), `no serverlet named "ghost"`)
	if len(c.items["/v2/serverlets"]) != 2 {
		t.Error("nothing may be deleted when a name is unknown")
	}
}

func TestBulkSameNameInTwoProjectsNeedsTheProject(t *testing.T) {
	ts, c := bulkServer(t)
	_, err := runArgs(t, ts, "storage", "rm", "1", "--workspace", "acme")
	assertError(t, err)
	assertContains(t, err.Error(), "more than one storage is named")
	assertContains(t, err.Error(), "st-a")
	assertContains(t, err.Error(), "st-c")
	if len(c.items["/v2/storages"]) != 3 {
		t.Error("nothing may be deleted")
	}
	_, err = runArgs(t, ts, "storage", "rm", "1", "2", "--workspace", "acme", "--project", "demo")
	assertNoError(t, err)
	if got := idsOf(c, "/v2/storages"); len(got) != 1 || got[0] != "st-c" {
		t.Errorf("storages = %v, only the one of the other project stays", got)
	}
}

func TestBulkNamesAndIDsMix(t *testing.T) {
	ts, c := bulkServer(t)
	const id = "019b1334-dabc-7000-8000-000000000001"
	c.add("/v2/serverlets", map[string]any{"id": id, "name": "by-id", "projectId": "proj-1"})
	_, err := runArgs(t, ts, "serverlet", "rm", id, "web", id, "--workspace", "acme")
	assertNoError(t, err)
	if got := idsOf(c, "/v2/serverlets"); len(got) != 1 || got[0] != "sl-b" {
		t.Errorf("serverlets = %v (the same one twice is deleted once)", got)
	}
}

func TestBulkRmReportsFailuresAndKeepsGoing(t *testing.T) {
	ts, c := bulkServer(t)
	c.fail("DELETE", "/v2/serverlets/sl-a", 500)
	out, err := runArgs(t, ts, "serverlet", "rm", "web", "api", "--workspace", "acme")
	assertError(t, err)
	assertContains(t, err.Error(), "1 of 2 serverlets could not be deleted")
	assertContains(t, err.Error(), "web:")
	assertContains(t, out, "✓ 1 serverlet deleted: api")
	if got := idsOf(c, "/v2/serverlets"); len(got) != 1 || got[0] != "sl-a" {
		t.Errorf("serverlets = %v", got)
	}
}

func TestBulkUpdateAppliesTheSameFieldsToEach(t *testing.T) {
	ts, c := bulkServer(t)
	out, err := runArgs(t, ts, "serverlet", "update", "web", "api", "--cpu", "1", "--workspace", "acme")
	assertNoError(t, err)
	assertContains(t, out, "✓ 2 serverlets updated: web, api")
	for _, item := range c.items["/v2/serverlets"] {
		if item["cpu"] != 1.0 {
			t.Errorf("serverlet = %v", item)
		}
	}
}

func TestBulkUpdateStorageSizeWithUnits(t *testing.T) {
	ts, c := bulkServer(t)
	for size, want := range map[string]float64{"2": 2, "1GB": 1, "512M": 0.5, "1.5GiB": 1.5} {
		_, err := runArgs(t, ts, "storage", "update", "1", "2", "--size", size, "--workspace", "acme", "--project", "demo")
		assertNoError(t, err)
		for _, item := range c.items["/v2/storages"] {
			if item["projectId"] == "proj-1" && item["size"] != want {
				t.Errorf("--size %s: storage = %v, want %v", size, item, want)
			}
		}
	}
	_, err := runArgs(t, ts, "storage", "update", "1", "--size", "lots", "--workspace", "acme", "--project", "demo")
	assertError(t, err)
	assertContains(t, err.Error(), "--size")
}

func TestBulkUpdateRefusesANewNameForSeveral(t *testing.T) {
	ts, c := bulkServer(t)
	before := len(c.mutations())
	_, err := runArgs(t, ts, "serverlet", "update", "web", "api", "--name", "x", "--workspace", "acme")
	assertError(t, err)
	assertContains(t, err.Error(), "--name")
	if len(c.mutations()) != before {
		t.Error("nothing may change")
	}
	_, err = runArgs(t, ts, "serverlet", "update", "web", "--name", "web2", "--workspace", "acme")
	assertNoError(t, err)
}

func TestBulkUpdateNeedsAFieldAndATarget(t *testing.T) {
	ts, _ := bulkServer(t)
	_, err := runArgs(t, ts, "serverlet", "update", "web", "--workspace", "acme")
	assertError(t, err)
	assertContains(t, err.Error(), "no fields")
	_, err = runArgs(t, ts, "serverlet", "update", "--cpu", "1")
	assertError(t, err)
}

func TestBulkShowAndMetricsOfSeveral(t *testing.T) {
	ts, _ := bulkServer(t)
	ts.on("GET", "/v2/serverlets/sl-a/metrics", respond(200, map[string]any{"cpu": 1}))
	ts.on("GET", "/v2/serverlets/sl-b/metrics", respond(200, map[string]any{"cpu": 2}))
	out, err := runArgs(t, ts, "--log-format", "json", "serverlet", "metrics", "web", "api", "--workspace", "acme")
	assertNoError(t, err)
	var results []map[string]float64
	if err := json.Unmarshal([]byte(out), &results); err != nil || len(results) != 2 || results[0]["cpu"] != 1 || results[1]["cpu"] != 2 {
		t.Errorf("results = %v, %v", results, err)
	}
	out, err = runArgs(t, ts, "serverlet", "show", "web", "api", "--workspace", "acme")
	assertNoError(t, err)
	assertContains(t, out, "sl-a")
	assertContains(t, out, "sl-b")
}

func TestBulkProxyByDomain(t *testing.T) {
	ts, c := bulkServer(t)
	_, err := runArgs(t, ts, "proxy", "update", "WWW.example.com", "--target", "web:8080", "--workspace", "acme")
	assertNoError(t, err)
	if c.items["/v2/proxies"][0]["target"] != "web:8080" {
		t.Errorf("proxy = %v", c.items["/v2/proxies"][0])
	}
}

// Without --project the project is left out: Cloud uses the workspace's "default" project and
// creates it when it does not exist, so the CLI neither looks it up nor creates it.
func TestBulkCreateLeavesTheDefaultProjectToCloud(t *testing.T) {
	ts, c := bulkServer(t)
	ts.on("GET", "/v2/projects", func(w http.ResponseWriter, r *http.Request) { t.Error("the project must not be looked up") })
	ts.on("POST", "/v2/projects", func(w http.ResponseWriter, r *http.Request) { t.Error("the project must not be created") })
	out, err := runArgs(t, ts, "storage", "create", "a", "b", "--size", "1GB", "--workspace", "acme")
	assertNoError(t, err)
	assertContains(t, out, "✓ 2 storages created: a, b")
	created := 0
	for _, s := range c.items["/v2/storages"] {
		if s["name"] == "a" || s["name"] == "b" {
			created++
			if _, sent := s["projectId"]; sent || s["workspaceId"] == nil || s["size"] != 1.0 {
				t.Errorf("storage = %v", s)
			}
		}
	}
	if created != 2 {
		t.Errorf("created %d", created)
	}
}

func TestBulkCreateWithoutAWorkspaceSendsOnlyTheCreate(t *testing.T) {
	ts := newTestServer(t)
	var requests []string
	var body map[string]any
	ts.fallback = func(w http.ResponseWriter, r *http.Request) bool {
		requests = append(requests, r.Method+" "+r.URL.Path)
		decodeBody(r, &body)
		respond(201, map[string]any{"id": "s1", "name": "a"})(w, r)
		return true
	}
	writeCLIConfig(t, ts.URL, "")
	withWorkingDirectory(t, t.TempDir())
	_, err := runArgs(t, ts, "storage", "create", "a")
	assertNoError(t, err)
	if len(requests) != 1 || requests[0] != "POST /v2/storages" {
		t.Errorf("requests = %v", requests)
	}
	if body["workspaceId"] != nil || body["projectId"] != nil {
		t.Errorf("body = %v", body)
	}
}

func TestBulkCreateInTheNamedProject(t *testing.T) {
	ts, c := bulkServer(t)
	_, err := runArgs(t, ts, "serverlet", "create", "x", "--project", "other", "--workspace", "acme")
	assertNoError(t, err)
	last := c.items["/v2/serverlets"][len(c.items["/v2/serverlets"])-1]
	if last["name"] != "x" || last["projectId"] != "proj-2" {
		t.Errorf("serverlet = %v", last)
	}
	_, err = runArgs(t, ts, "serverlet", "create", "y", "--project", "brand-new", "--workspace", "acme")
	assertNoError(t, err)
	var created string
	for _, p := range c.items["/v2/projects"] {
		if p["name"] == "brand-new" {
			created, _ = p["id"].(string)
		}
	}
	last = c.items["/v2/serverlets"][len(c.items["/v2/serverlets"])-1]
	if created == "" || last["projectId"] != created {
		t.Errorf("a project that does not exist is created and used: %v", last)
	}
}

func TestBulkCreateIgnoresTheProjectOfFutrouJSON(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"workspace":"acme","project":"demo"}`), 0644); err != nil {
		t.Fatal(err)
	}
	ts, c := bulkServer(t)
	_, err := runArgs(t, ts, "network", "create", "net")
	assertNoError(t, err)
	last := c.items["/v2/networks"][len(c.items["/v2/networks"])-1]
	if last["projectId"] == "proj-1" {
		t.Errorf("a new resource goes to the project default, not the one of futrou.json: %v", last)
	}
}

func TestBulkCreateReportsPartialFailure(t *testing.T) {
	ts, _ := bulkServer(t)
	ts.routes["POST /v2/dns"] = func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		decodeBody(r, &body)
		if body["domain"] == "bad.example.com" {
			respond(400, map[string]string{"message": "invalid"})(w, r)
			return
		}
		respond(201, map[string]any{"id": "dz-" + body["domain"].(string), "domain": body["domain"]})(w, r)
	}
	_, err := runArgs(t, ts, "dns", "create", "ok.example.com", "bad.example.com", "--workspace", "acme")
	assertError(t, err)
	assertContains(t, err.Error(), "1 of 2 DNS zones could not be created")
	assertContains(t, err.Error(), "bad.example.com")
}

func TestShortWorkspaceAndProjectFlags(t *testing.T) {
	ts, c := bulkServer(t)
	out, err := runArgs(t, ts, "storage", "ls", "-w", "acme", "-p", "other")
	assertNoError(t, err)
	assertContains(t, out, "st-c")
	if strings.Contains(out, "st-a") {
		t.Errorf("-p narrows the list to the project: %s", out)
	}
	_, err = runArgs(t, ts, "storage", "create", "short", "-w", "acme", "-p", "other")
	assertNoError(t, err)
	last := c.items["/v2/storages"][len(c.items["/v2/storages"])-1]
	if last["name"] != "short" || last["projectId"] != "proj-2" {
		t.Errorf("storage = %v", last)
	}
	_, err = runArgs(t, ts, "storage", "rm", "short", "-w", "acme", "-p", "other")
	assertNoError(t, err)
}

func TestListsShowTheProjectNameAfterTheName(t *testing.T) {
	ts, _ := bulkServer(t)
	for _, args := range [][]string{{"serverlet", "ls"}, {"storage", "ls"}, {"proxy", "ls"}} {
		out, err := runArgs(t, ts, append(args, "-w", "acme")...)
		assertNoError(t, err)
		header := strings.Fields(strings.SplitN(out, "\n", 2)[0])
		pos := map[string]int{}
		for i, h := range header {
			pos[h] = i
		}
		after := "NAME"
		if args[0] == "proxy" {
			after = "DOMAIN"
		}
		if pos["PROJECT"] != pos[after]+1 || pos["PROJECT"] == 0 {
			t.Errorf("%v: PROJECT comes right after %s: %v", args, after, header)
		}
		if !strings.Contains(out, "demo") || strings.Contains(out, "proj-1") || strings.Contains(out, "PROJECT ID") {
			t.Errorf("%v: rows show the project name, not its ID:\n%s", args, out)
		}
	}
	out, err := runArgs(t, ts, "--log-format", "json", "serverlet", "ls", "-w", "acme")
	assertNoError(t, err)
	assertContains(t, out, `"projectId": "proj-1"`)
	if strings.Contains(out, `"project":`) {
		t.Errorf("JSON is the API's own answer: %s", out)
	}
}

func TestInteractiveTerminalShowsWhatIsBeingDone(t *testing.T) {
	enableLoader(t, true)
	ts, _ := bulkServer(t)
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"serverlet", "ls", "-w", "acme"}, []string{"Listing serverlets..."}},
		{[]string{"storage", "ls", "-w", "acme"}, []string{"Listing storages..."}},
		{[]string{"proxy", "ls", "-w", "acme"}, []string{"Listing proxies..."}},
		{[]string{"serverlet", "update", "web", "--cpu", "1", "-w", "acme"}, []string{"Updating serverlet web...", "✓ Serverlet updated: web"}},
		{[]string{"serverlet", "update", "web", "api", "--cpu", "2", "-w", "acme"}, []string{"Updating 2 serverlets (1/2)...", "Updating 2 serverlets (2/2)...", "✓ 2 serverlets updated"}},
		{[]string{"serverlet", "show", "web", "-w", "acme"}, []string{"Loading serverlet web..."}},
		{[]string{"storage", "create", "x", "y", "-w", "acme", "-p", "demo"}, []string{"Creating 2 storages (1/2)...", "Creating 2 storages (2/2)...", "✓ 2 storages created"}},
		{[]string{"serverlet", "rm", "web", "-w", "acme"}, []string{"Deleting serverlet web...", "✓ Serverlet deleted: web"}},
	} {
		out, err := runArgs(t, ts, tc.args...)
		assertNoError(t, err)
		last := -1
		for _, want := range tc.want {
			at := strings.Index(out, want)
			if at < 0 || at < last {
				t.Errorf("%v: want %q (in this order) in\n%s", tc.args, want, out)
			}
			last = at
		}
	}
}

func TestNothingIsShownAsProgressInAPipeOrInJSON(t *testing.T) {
	enableLoader(t, false)
	ts, _ := bulkServer(t)
	for _, args := range [][]string{{"serverlet", "ls", "-w", "acme"}, {"serverlet", "update", "web", "--cpu", "1", "-w", "acme"}, {"serverlet", "rm", "api", "-w", "acme"}} {
		out, err := runArgs(t, ts, args...)
		assertNoError(t, err)
		for _, word := range []string{"Listing", "Updating", "Deleting", "Loading", "Creating"} {
			if strings.Contains(out, word) {
				t.Errorf("%v: no progress outside a terminal: %s", args, out)
			}
		}
	}
	// the real check of a terminal is never true under test, and JSON mode turns it off
	old := loaderEnabled
	loaderEnabled = func(c *cli.Context) bool { return !isJSON(c) }
	t.Cleanup(func() { loaderEnabled = old })
	out, err := runArgs(t, ts, "--log-format", "json", "serverlet", "ls", "-w", "acme")
	assertNoError(t, err)
	if strings.Contains(out, "Listing") {
		t.Errorf("JSON output is only JSON: %s", out)
	}
}

// Every command that acts on a resource takes its name: it is looked up among the
// resources of that type, and the request goes to the ID.
func TestCommandsTakeAResourceByName(t *testing.T) {
	const id = "00000000-0000-4000-8000-700000000001"
	dir := t.TempDir()
	for command, c := range map[string]struct{ collection, nameKey, method, path string }{
		"network devices web":    {"/v2/networks", "name", "GET", "/devices"},
		"proxy purge web":        {"/v2/proxies", "domain", "POST", "/purge"},
		"proxy logs web":         {"/v2/proxies", "domain", "GET", "/logs"},
		"proxy logs tail web":    {"/v2/proxies", "domain", "GET", "/logs/tail"},
		"dns record ls web":      {"/v2/dns", "domain", "GET", "/records"},
		"dns record show web r1": {"/v2/dns", "domain", "GET", "/records/r1"},
		"dns record create web --name a --type A --value v": {"/v2/dns", "domain", "POST", "/records"},
		"dns record update web r1 --value v":                {"/v2/dns", "domain", "PATCH", "/records/r1"},
		"dns record rm web r1":                              {"/v2/dns", "domain", "DELETE", "/records/r1"},
		"storage instance web":                              {"/v2/storages", "name", "GET", "/instances"},
		"storage instance ls web":                           {"/v2/storages", "name", "GET", "/instances"},
		"storage logs web":                                  {"/v2/storages", "name", "GET", "/logs"},
		"storage file ls web":                               {"/v2/storages", "name", "GET", "files"},
		"storage file info web a.txt":                       {"/v2/storages", "name", "GET", "files"},
		"storage file download web a.txt " + dir + "/a":     {"/v2/storages", "name", "GET", "files"},
		"storage file upload web bulk_test.go a.go":         {"/v2/storages", "name", "", "files"},
		"storage file mkdir web d":                          {"/v2/storages", "name", "POST", "files"},
		"storage file move web a b":                         {"/v2/storages", "name", "POST", "files"},
		"storage file rm web a":                             {"/v2/storages", "name", "DELETE", "files"},
		"storage sync web remote " + dir:                    {"/v2/storages", "name", "GET", "files"},
		"project update web --name other":                   {"/v2/projects", "name", "PATCH", ""},
		"network show web":                                  {"/v2/networks", "name", "GET", ""},
		"network update web --name b":                       {"/v2/networks", "name", "PATCH", ""},
		"network rm web":                                    {"/v2/networks", "name", "DELETE", ""},
		"network metrics web":                               {"/v2/networks", "name", "GET", "/metrics"},
		"proxy update web --port 81":                        {"/v2/proxies", "domain", "PATCH", ""},
		"dns update web --name b.example":                   {"/v2/dns", "domain", "PATCH", ""},
		"storage update web --size 2":                       {"/v2/storages", "name", "PATCH", ""},
	} {
		t.Run(command, func(t *testing.T) {
			ts := newTestServer(t)
			ts.on("GET", c.collection, respond(200, []any{map[string]any{"id": id, c.nameKey: "web"}}))
			ts.fallback = func(w http.ResponseWriter, r *http.Request) bool {
				respond(403, map[string]any{"message": "not mocked"})(w, r)
				return true
			}
			var seen []string
			ts.Config.Handler = recordRequests(ts.Config.Handler, &seen)
			args := append(strings.Fields(command), "--workspace", "11111111-1111-1111-1111-111111111111")
			_, err := runArgs(t, ts, args...) // the requests below are not mocked: only where they go counts
			for _, request := range seen {
				method, path, _ := strings.Cut(request, " ")
				if (c.method == "" || method == c.method) && strings.Contains(path, id) && strings.Contains(path, strings.TrimPrefix(c.path, "/")) {
					return
				}
			}
			t.Errorf("no %s request for %s%s: %q (error %v)", c.method, id, c.path, seen, err)
		})
	}
}

func TestSharedNamesRequireTheID(t *testing.T) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, logsWorkspace) // the login default: a name is looked up in a workspace
	twins := []any{map[string]any{"id": "id-one", "name": "twin"}, map[string]any{"id": "id-two", "name": "twin"}}
	ts.on("GET", "/v2/servers", respond(200, twins))
	ts.on("GET", "/v2/storages", respond(200, twins))
	for command, want := range map[string]string{
		"server show twin":          `more than one server is named "twin" (pass the ID): id-one, id-two`,
		"storage file mkdir twin d": `more than one storage is named "twin" (pass the ID or --project): id-one, id-two`,
	} {
		_, err := runArgs(t, ts, strings.Fields(command)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error = %v, want %q", command, err, want)
		}
	}
}

// recordRequests notes "METHOD path" of every request before answering it.
func recordRequests(next http.Handler, seen *[]string) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*seen = append(*seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

func TestCommandsSayWhatIsMissing(t *testing.T) {
	ts := newTestServer(t)
	for command, want := range map[string]string{
		"network devices": "missing the network",
		"proxy purge":     "missing the proxy",
		"project update":  "missing the project",
		"dns record ls":   "missing the DNS zone",
		"dns record create --name a --type A --value v": "missing the DNS zone",
		"dns record show web":                           "zone name or ID and record ID required",
		"dns record rm":                                 "zone name or ID and record ID required",
		"storage instance":                              "missing the storage",
		"storage instance ls":                           "missing the storage",
		"storage sync":                                  "missing the storage",
		"storage file ls":                               "missing the storage",
		"storage file info web":                         "storage name or ID and path required",
		"storage file mkdir":                            "storage name or ID and path required",
	} {
		_, err := runArgs(t, ts, strings.Fields(command)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error = %v, want %q", command, err, want)
		}
	}
}

func TestStorageSyncOfAnUnknownNameTouchesNothing(t *testing.T) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, logsWorkspace) // the login default: a name is looked up in a workspace
	ts.on("GET", "/v2/storages", respond(200, []any{}))
	local := filepath.Join(t.TempDir(), "new")
	_, err := runArgs(t, ts, "storage", "sync", "nope", "remote", local)
	if err == nil || !strings.Contains(err.Error(), `no storage named "nope"`) {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatalf("the local folder must not be created: %v", err)
	}
}
