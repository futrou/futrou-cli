package deployer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"futrou-cli/src/api"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
)

func TestBuildPlanServerletCreateUpdateDeleteAndNoop(t *testing.T) {
	cfg := &config.Config{Serverlets: []config.ServerletConfig{{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx:latest"}}}}
	for name, remote := range map[string][]map[string]interface{}{
		"create": {},
		"update": {{"id": "sl-1", "name": "web", "image": "nginx:old", "cpu": 0.5}},
		"noop":   {{"id": "sl-1", "name": "web", "image": "nginx:latest", "cpu": 0.5}},
	} {
		t.Run(name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/v2/serverlets" {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(remote); err != nil {
					t.Fatal(err)
				}
			}))
			defer ts.Close()
			plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
			if err != nil {
				t.Fatal(err)
			}
			switch name {
			case "create":
				if len(plan.Actions) != 1 || plan.Actions[0].Type != Create {
					t.Fatalf("unexpected plan: %#v", plan.Actions)
				}
			case "update":
				if len(plan.Actions) != 1 || plan.Actions[0].Type != Update || plan.Actions[0].Changes["image"] != "nginx:latest" {
					t.Fatalf("unexpected plan: %#v", plan.Actions)
				}
			case "noop":
				if len(plan.Actions) != 0 {
					t.Fatalf("expected no actions, got %#v", plan.Actions)
				}
			}
		})
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"sl-1","name":"web"}]`))
	}))
	defer ts.Close()
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Delete || plan.Actions[0].ID != "sl-1" {
		t.Fatalf("unexpected destroy plan: %#v", plan.Actions)
	}
}

type recordedCall struct{ method, path string }

func recordingServer(t *testing.T, failPath string, calls *[]recordedCall) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, recordedCall{r.Method, r.URL.Path})
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == failPath {
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"message": "in use"})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"id": "new-1"})
	}))
}

func TestBuildPlanCreatesNetworksBeforeServerlets(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]map[string]interface{}{})
	}))
	defer ts.Close()

	internal := true
	cfg := &config.Config{
		Networks:   []config.NetworkConfig{{Name: "backend", Ipv4: "10.0.0.0/24", Internal: &internal}},
		Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx", Networks: []string{"backend"}}}},
	}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 2 || plan.Actions[0].Resource != "network" || plan.Actions[1].Resource != "serverlet" {
		t.Fatalf("networks must be created first: %#v", plan.Actions)
	}
	if plan.Actions[0].Payload["internal"] != true || plan.Actions[0].Payload["ipv4"] != "10.0.0.0/24" {
		t.Fatalf("unexpected network payload: %#v", plan.Actions[0].Payload)
	}
	nets, _ := plan.Actions[1].Payload["networks"].([]interface{})
	if len(nets) != 1 || nets[0] != "backend" {
		t.Fatalf("unexpected serverlet networks: %#v", plan.Actions[1].Payload["networks"])
	}

	destroy, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, true)
	if err != nil || len(destroy.Actions) != 0 {
		t.Fatalf("nothing exists remotely, so destroy has nothing to do: %#v, %v", destroy, err)
	}
}

func TestSortedActionsDoesNotChangeApplyOrder(t *testing.T) {
	plan := &Plan{Actions: []Action{{Resource: "serverlet", Name: "b"}, {Resource: "network", Name: "a"}}}
	sorted := SortedActions(plan)
	if sorted[0].Resource != "network" || plan.Actions[0].Resource != "serverlet" {
		t.Fatalf("sorted = %v, plan = %v", sorted, plan.Actions)
	}
}

func TestLockGroup(t *testing.T) {
	for resource, want := range map[string]string{
		"network": "networks", "serverlet": "serverlets", "dns zone": "dns", "proxy": "proxies",
		"storage": "storages", "cron": "crons", "project": "",
	} {
		if got := lockGroup(resource); got != want {
			t.Errorf("lockGroup(%q) = %q, want %q", resource, got, want)
		}
	}
}

// routedServer answers GET requests from a path-to-response table and fails
// the test for anything else.
func routedServer(t *testing.T, routes map[string]interface{}) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, ok := routes[r.URL.Path]
		if r.Method != "GET" || !ok {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
}

func TestBuildPlanMatchesRenamedResourceThroughLocks(t *testing.T) {
	remoteLocks := config.LockHash("sl-1")
	ts := routedServer(t, map[string]interface{}{
		"/v2/workspaces":      []map[string]interface{}{{"id": "ws-1", "name": "acme"}},
		"/v2/projects":        []map[string]interface{}{{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}},
		"/v2/workspaces/ws-1": map[string]interface{}{"id": "ws-1", "name": "acme"},
		"/v2/networks":        []map[string]interface{}{},
		"/v2/serverlets":      []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx:1"}},
		"/v2/dns":             []map[string]interface{}{},
		"/v2/proxies":         []map[string]interface{}{},
		"/v2/storages":        []map[string]interface{}{},
		"/v2/crons":           []map[string]interface{}{},
		"/v2/staticos":        []map[string]interface{}{},
	})
	defer ts.Close()

	cfg := &config.Config{
		Workspace: "acme", Project: "demo",
		Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web-renamed", Image: "nginx:1"}}},
		Locks:      map[string]string{"serverlets.web-renamed": remoteLocks},
	}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Update || plan.Actions[0].RemoteName != "web" || plan.Actions[0].Changes["name"] != "web-renamed" {
		t.Fatalf("a locked resource must be renamed, not recreated: %#v", plan.Actions)
	}
}

func TestBuildPlanDestroyDeletesOnlyDeclaredResources(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{
		"/v2/serverlets": []map[string]interface{}{{"id": "sl-1", "name": "web"}, {"id": "sl-2", "name": "unrelated"}},
	})
	defer ts.Close()

	cfg := &config.Config{Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web"}}}}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Delete || plan.Actions[0].ID != "sl-1" {
		t.Fatalf("only the declared serverlet may be deleted: %#v", plan.Actions)
	}
}

func regionsServer(t *testing.T) *httptest.Server {
	return routedServer(t, map[string]interface{}{
		"/v2/regions": []map[string]interface{}{
			{"id": "reg-eu", "name": "europe", "displayName": "Europe (Frankfurt)"},
			{"id": "reg-us", "name": "us-east", "displayName": "US East"},
		},
		"/v2/networks": []map[string]interface{}{}, "/v2/serverlets": []map[string]interface{}{},
		"/v2/proxies": []map[string]interface{}{}, "/v2/storages": []map[string]interface{}{},
		"/v2/crons":    []map[string]interface{}{},
		"/v2/staticos": []map[string]interface{}{}, "/v2/dns": []map[string]interface{}{},
	})
}

func TestBuildPlanFallsBackToUnscopedListing(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{
		"/v2/workspaces":      []map[string]interface{}{{"id": "ws-1", "name": "acme"}},
		"/v2/projects":        []map[string]interface{}{{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}},
		"/v2/workspaces/ws-1": map[string]interface{}{"id": "ws-1", "name": "acme"},
		"/v2/networks":        []map[string]interface{}{},
		// The project-scoped call and the unscoped fallback hit the same path;
		// the endpoint ignores projectId, so the existing serverlet shows up.
		"/v2/serverlets": []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx"}, {"id": "sl-2", "name": "other", "image": "x"}},
		"/v2/dns":        []map[string]interface{}{}, "/v2/proxies": []map[string]interface{}{},
		"/v2/storages": []map[string]interface{}{}, "/v2/crons": []map[string]interface{}{}, "/v2/staticos": []map[string]interface{}{},
	})
	defer ts.Close()
	cfg := &config.Config{Workspace: "acme", Project: "demo", Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range plan.Actions {
		if action.Type == Create && action.Resource == "serverlet" {
			t.Fatalf("an existing serverlet must not be recreated: %#v", plan.Actions)
		}
	}
}

func names(items []map[string]interface{}) string {
	var out []string
	for _, item := range items {
		out = append(out, item["name"].(string))
	}
	return strings.Join(out, ",")
}

func TestBuildPlanDestroyDeletesDependentsFirst(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{"/v2/serverlets": []map[string]interface{}{
		{"id": "sl-db", "name": "db"}, {"id": "sl-web", "name": "web", "needs": []string{"db"}},
	}})
	defer ts.Close()
	cfg := &config.Config{Serverlets: []config.ServerletConfig{
		{Serverlet: api.Serverlet{Name: "db"}},
		{Serverlet: api.Serverlet{Name: "web", Needs: []string{"db"}}},
	}}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 2 || plan.Actions[0].Name != "web" || plan.Actions[1].Name != "db" {
		t.Fatalf("web must be deleted before db: %#v", plan.Actions)
	}
}

// fakeAPI is a small stateful stand-in for the Futrou API: every collection
// supports list (filtered by projectId when given), create, patch and delete,
// so a plan can be applied and planned again like against the real service.
type fakeAPI struct {
	mu          sync.Mutex
	t           *testing.T
	collections map[string][]map[string]interface{}
	records     map[string][]map[string]interface{} // zone ID -> records
	calls       []string
	failOn      map[string]int // "METHOD /path" -> status
	nextID      int
	*httptest.Server
}

var fakeCollections = []string{"/v2/networks", "/v2/serverlets", "/v2/dns", "/v2/proxies", "/v2/storages", "/v2/crons", "/v2/staticos", "/v2/regions", "/v2/workspaces", "/v2/projects", "/v2/variables"}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{t: t, collections: map[string][]map[string]interface{}{}, records: map[string][]map[string]interface{}{}, failOn: map[string]int{}}
	for _, path := range fakeCollections {
		f.collections[path] = []map[string]interface{}{}
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Server.Close)
	return f
}

func (f *fakeAPI) client() *apiclient.ApiClient {
	return apiclient.NewApiClientWithToken(f.URL, "token")
}

// seed stores an item, assigning an ID when it has none.
func (f *fakeAPI) seed(path string, item map[string]interface{}) map[string]interface{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if item["id"] == nil {
		f.nextID++
		item["id"] = fmt.Sprintf("id-%d", f.nextID)
	}
	f.collections[path] = append(f.collections[path], item)
	return item
}

func (f *fakeAPI) seedRecord(zoneID string, item map[string]interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if item["id"] == nil {
		f.nextID++
		item["id"] = fmt.Sprintf("rec-%d", f.nextID)
	}
	f.records[zoneID] = append(f.records[zoneID], item)
}

func (f *fakeAPI) fail(method, path string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failOn[method+" "+path] = status
}

func (f *fakeAPI) mutations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "GET ") {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeAPI) reply(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if status, ok := f.failOn[r.Method+" "+r.URL.Path]; ok {
		f.reply(w, status, map[string]string{"message": "forced failure"})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // v2, <collection>[, id[, records[, id]]]
	if len(parts) < 2 {
		f.reply(w, 404, map[string]string{"message": "not found"})
		return
	}
	base := "/" + parts[0] + "/" + parts[1]
	if _, ok := f.collections[base]; !ok {
		f.reply(w, 404, map[string]string{"message": "not found"})
		return
	}
	if base == "/v2/dns" && len(parts) >= 4 && parts[3] == "records" {
		f.serveRecords(w, r, parts)
		return
	}
	switch {
	case len(parts) == 2 && r.Method == "GET" && base == "/v2/dns" && r.URL.Query().Get("workspaceId") == "" && r.URL.Query().Get("projectId") == "":
		// Like the real API: a list that names neither a workspace nor a project is refused.
		f.reply(w, 400, map[string]interface{}{"message": "No workspaceId provided"})
	case len(parts) == 2 && r.Method == "GET":
		items := []map[string]interface{}{}
		for _, item := range f.collections[base] {
			if want := r.URL.Query().Get("projectId"); want != "" {
				if got, ok := item["projectId"].(string); ok && got != want {
					continue
				}
			}
			if want := r.URL.Query().Get("serverletId"); want != "" {
				if got, ok := item["serverletId"].(string); ok && got != want {
					continue
				}
			}
			if want := r.URL.Query().Get("workspaceId"); want != "" {
				if got, ok := item["workspaceId"].(string); ok && got != want {
					continue
				}
			}
			items = append(items, item)
		}
		f.reply(w, 200, items)
	case len(parts) == 2 && r.Method == "POST":
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)
		f.nextID++
		body["id"] = fmt.Sprintf("id-%d", f.nextID)
		maskVariable(base, body)
		f.collections[base] = append(f.collections[base], body)
		f.reply(w, 201, body)
	case len(parts) == 3 && r.Method == "GET":
		for _, item := range f.collections[base] {
			if item["id"] == parts[2] {
				f.reply(w, 200, item)
				return
			}
		}
		f.reply(w, 404, map[string]string{"message": "not found"})
	case len(parts) == 3 && r.Method == "PATCH":
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)
		for _, item := range f.collections[base] {
			if item["id"] == parts[2] {
				for k, v := range body {
					item[k] = v
				}
				maskVariable(base, item)
				f.reply(w, 200, item)
				return
			}
		}
		f.reply(w, 404, map[string]string{"message": "not found"})
	case len(parts) == 3 && r.Method == "DELETE":
		items := f.collections[base]
		for i, item := range items {
			if item["id"] == parts[2] {
				f.collections[base] = append(items[:i:i], items[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		f.reply(w, 404, map[string]string{"message": "not found"})
	default:
		f.reply(w, 405, map[string]string{"message": "method not allowed"})
	}
}

func (f *fakeAPI) serveRecords(w http.ResponseWriter, r *http.Request, parts []string) {
	zoneID := parts[2]
	switch {
	case len(parts) == 4 && r.Method == "GET":
		out := f.records[zoneID]
		if out == nil {
			out = []map[string]interface{}{}
		}
		f.reply(w, 200, out)
	case len(parts) == 4 && r.Method == "POST":
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)
		f.nextID++
		body["id"] = fmt.Sprintf("rec-%d", f.nextID)
		f.records[zoneID] = append(f.records[zoneID], body)
		f.reply(w, 201, body)
	case len(parts) == 5 && r.Method == "PATCH":
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)
		for _, item := range f.records[zoneID] {
			if item["id"] == parts[4] {
				for k, v := range body {
					item[k] = v
				}
				f.reply(w, 200, item)
				return
			}
		}
		f.reply(w, 404, map[string]string{"message": "not found"})
	case len(parts) == 5 && r.Method == "DELETE":
		items := f.records[zoneID]
		for i, item := range items {
			if item["id"] == parts[4] {
				f.records[zoneID] = append(items[:i:i], items[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		f.reply(w, 404, map[string]string{"message": "not found"})
	default:
		f.reply(w, 405, map[string]string{"message": "method not allowed"})
	}
}

func actionKinds(plan *Plan) []string {
	var out []string
	for _, a := range plan.Actions {
		out = append(out, string(a.Type)+" "+a.Resource+" "+a.Name)
	}
	return out
}

func projectFake(t *testing.T) *fakeAPI {
	f := newFakeAPI(t)
	f.seed("/v2/workspaces", map[string]interface{}{"id": "ws-1", "name": "acme"})
	f.seed("/v2/projects", map[string]interface{}{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"})
	f.seed("/v2/regions", map[string]interface{}{"id": "reg-eu", "name": "europe"})
	return f
}

func fullConfig() *config.Config {
	return &config.Config{
		Workspace: "acme", Project: "demo", Region: "europe",
		Networks:   []config.NetworkConfig{{Name: "backend"}},
		Storages:   []config.StorageConfig{{Name: "data"}},
		Serverlets: []config.ServerletConfig{{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx:1"}, Env: map[string]string{"A": "1"}}},
		Proxies:    []config.ProxyConfig{{Domain: "app.example.com", Target: "web", Port: 8080}},
		Crons:      []config.CronConfig{{Name: "nightly"}},
		DNS: []config.DNSConfig{{Domain: "example.com", Name: "example.com", TTL: 300, Records: []config.DNSRecordConfig{
			{Name: "www", Type: "A", Value: "192.0.2.1", TTL: 300},
			{Name: "@", Type: "MX", Value: "mail.example.com", TTL: 300, Priority: 10},
		}}},
	}
}

func TestBuildPlanCreatesEveryResourceTypeInOrder(t *testing.T) {
	f := projectFake(t)
	cfg := fullConfig()
	cfg.DNS = nil // zone records need the zone first; covered separately
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"create network backend", "create serverlet web", "create proxy app.example.com", "create storage data", "create cron nightly"}
	got := actionKinds(plan)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("plan = %v, want %v", got, want)
	}
	for _, action := range plan.Actions {
		if action.Payload["regionId"] != "reg-eu" {
			t.Errorf("%s %s did not get the project region: %v", action.Resource, action.Name, action.Payload)
		}
		for _, forbidden := range []string{"id", "createdAt", "updatedAt", "state", "instances"} {
			if _, ok := action.Payload[forbidden]; ok {
				t.Errorf("%s payload must not contain %q", action.Resource, forbidden)
			}
		}
	}
}

func TestDeployCreatesAProjectThatDoesNotExist(t *testing.T) {
	f := projectFake(t)
	cfg := fullConfig()
	cfg.DNS = nil
	cfg.Project = "ghost"
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatalf("an unknown project must be created, not fail: %v", err)
	}
	if plan.Actions[0].Resource != "project" || plan.Actions[0].Type != Create || plan.Actions[0].Name != "ghost" {
		t.Fatalf("the project must be created first, got %v", actionKinds(plan))
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	if len(f.collections["/v2/projects"]) != 2 {
		t.Fatalf("projects = %v", f.collections["/v2/projects"])
	}
	for _, item := range f.collections["/v2/networks"] {
		if item["projectId"] == nil || item["projectId"] == "" {
			t.Fatalf("a resource of the new project carries no projectId: %v", item)
		}
	}
	if again, err := BuildPlan(f.client(), cfg, false); err != nil || len(again.Actions) != 0 {
		t.Fatalf("a second plan must be empty, got %v, %v", actionKinds(again), err)
	}
}

func TestDestroyOfAProjectThatDoesNotExistIsEmpty(t *testing.T) {
	f := projectFake(t)
	cfg := fullConfig()
	cfg.Project = "ghost"
	plan, err := BuildPlan(f.client(), cfg, true)
	if err != nil || len(plan.Actions) != 0 {
		t.Fatalf("plan = %v, err = %v", plan, err)
	}
}

func TestPlanApplyAndReplanIsStable(t *testing.T) {
	f := projectFake(t)
	cfg := fullConfig()
	cfg.DNS = nil
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v2/networks", "/v2/serverlets", "/v2/proxies", "/v2/storages", "/v2/crons"} {
		if len(f.collections[path]) != 1 {
			t.Fatalf("%s holds %v after apply", path, f.collections[path])
		}
	}
	again, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Actions) != 0 {
		t.Fatalf("a second plan after apply must be empty, got %v", actionKinds(again))
	}
}

func TestBuildPlanUpdatesChangedResourceAndKeepsUnchangedOnes(t *testing.T) {
	f := projectFake(t)
	cfg := fullConfig()
	cfg.DNS = nil
	plan, _ := BuildPlan(f.client(), cfg, false)
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	cfg.Serverlets[0].Image = "nginx:2"
	cfg.Serverlets[0].Env = map[string]string{"A": "2"}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 {
		t.Fatalf("only the serverlet changed: %v", actionKinds(plan))
	}
	action := plan.Actions[0]
	if action.Type != Update || action.Changes["image"] != "nginx:2" || action.Previous["image"] != "nginx:1" {
		t.Fatalf("update = %#v", action)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	if got := f.collections["/v2/serverlets"][0]["image"]; got != "nginx:2" {
		t.Fatalf("remote image = %v", got)
	}
}

func TestBuildPlanDeletesRemoteResourcesRemovedFromTheConfig(t *testing.T) {
	f := projectFake(t)
	f.seed("/v2/serverlets", map[string]interface{}{"id": "sl-keep", "name": "web", "image": "nginx:1", "regionId": "reg-eu", "cpu": 0.5})
	f.seed("/v2/variables", map[string]interface{}{"id": "var-a", "key": "A", "maskedValue": "1", "serverletId": "sl-keep", "projectId": "proj-1"})
	f.seed("/v2/serverlets", map[string]interface{}{"id": "sl-old", "name": "old", "image": "x"})
	f.seed("/v2/networks", map[string]interface{}{"id": "net-old", "name": "legacy"})
	cfg := &config.Config{Workspace: "acme", Project: "demo", Region: "europe",
		Serverlets: []config.ServerletConfig{{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx:1"}, Env: map[string]string{"A": "1"}}}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(actionKinds(plan), "|")
	if got != "delete network legacy|delete serverlet old" {
		t.Fatalf("plan = %s", got)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	if len(f.collections["/v2/serverlets"]) != 1 || len(f.collections["/v2/networks"]) != 0 {
		t.Fatalf("remote state after apply: %v %v", f.collections["/v2/serverlets"], f.collections["/v2/networks"])
	}
}

func TestBuildPlanWithoutAProjectDeletesRemoteResourcesThatAreNotDeclared(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("/v2/serverlets", map[string]interface{}{"id": "sl-1", "name": "other", "image": "x"})
	cfg := &config.Config{Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(actionKinds(plan), "|"); got != "create serverlet web|delete serverlet other" || plan.Actions[1].ID != "sl-1" {
		t.Fatalf("plan = %v", got)
	}
}

func TestBuildPlanDestroyWithProjectDeletesOnlyDeclaredResources(t *testing.T) {
	f := projectFake(t)
	f.seed("/v2/serverlets", map[string]interface{}{"id": "sl-1", "name": "web", "image": "x"})
	f.seed("/v2/serverlets", map[string]interface{}{"id": "sl-2", "name": "unrelated", "image": "x"})
	cfg := &config.Config{Workspace: "acme", Project: "demo", Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "x"}}}}
	plan, err := BuildPlan(f.client(), cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := actionKinds(plan); len(got) != 1 || got[0] != "delete serverlet web" {
		t.Fatalf("plan = %v (%#v)", got, plan.Actions)
	}
}

func TestBuildPlanErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(*fakeAPI)
		cfg   func() *config.Config
		want  string
	}{
		"unknown workspace": {
			setup: func(f *fakeAPI) {},
			cfg:   func() *config.Config { c := fullConfig(); c.Workspace = "nobody"; return c },
			want:  `workspace "nobody" not found`,
		},
		"unknown region": {
			setup: func(f *fakeAPI) {},
			cfg:   func() *config.Config { c := fullConfig(); c.Region = "mars"; return c },
			want:  `region "mars" not found`,
		},
		"regions unavailable": {
			setup: func(f *fakeAPI) { f.fail("GET", "/v2/regions", 500) },
			cfg:   fullConfig,
			want:  "listing regions",
		},
		"serverlet listing fails": {
			setup: func(f *fakeAPI) { f.fail("GET", "/v2/serverlets", 500) },
			cfg:   fullConfig,
			want:  "serverlets",
		},
		"network listing fails": {
			setup: func(f *fakeAPI) { f.fail("GET", "/v2/networks", 503) },
			cfg:   fullConfig,
			want:  "networks",
		},
		"no project and listing fails": {
			setup: func(f *fakeAPI) { f.fail("GET", "/v2/crons", 500) },
			cfg: func() *config.Config {
				return &config.Config{Crons: []config.CronConfig{{Name: "job"}}}
			},
			want: "listing crons",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := projectFake(t)
			tc.setup(f)
			cfg := tc.cfg()
			cfg.DNS = nil
			_, err := BuildPlan(f.client(), cfg, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestBuildPlanRenamesLockedResourceOfEveryType(t *testing.T) {
	f := projectFake(t)
	f.seed("/v2/networks", map[string]interface{}{"id": "n-1", "name": "net-old", "regionId": "reg-eu"})
	f.seed("/v2/storages", map[string]interface{}{"id": "s-1", "name": "disk-old", "regionId": "reg-eu"})
	f.seed("/v2/crons", map[string]interface{}{"id": "c-1", "name": "cron-old", "regionId": "reg-eu"})
	cfg := &config.Config{Workspace: "acme", Project: "demo", Region: "europe",
		Networks: []config.NetworkConfig{{Name: "net-new"}},
		Storages: []config.StorageConfig{{Name: "disk-new"}},
		Crons:    []config.CronConfig{{Name: "cron-new"}},
		Locks: map[string]string{
			"networks.net-new":  config.LockHash("n-1"),
			"storages.disk-new": config.LockHash("s-1"),
			"crons.cron-new":    config.LockHash("c-1"),
		},
	}
	// The cloud locks come from the pull; they are keyed by the old names.
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range plan.Actions {
		if action.Type != Update || action.Changes["name"] == nil {
			t.Fatalf("expected renames only, got %v", actionKinds(plan))
		}
	}
	if len(plan.Actions) != 3 {
		t.Fatalf("plan = %v", actionKinds(plan))
	}
}

func TestBuildPlanLockedProxyAndDNSGroupsAreMatched(t *testing.T) {
	f := projectFake(t)
	f.seed("/v2/proxies", map[string]interface{}{"id": "p-1", "domain": "old.example.com", "regionId": "reg-eu"})
	cfg := &config.Config{Workspace: "acme", Project: "demo", Region: "europe",
		Proxies: []config.ProxyConfig{{Domain: "new.example.com"}},
		Locks:   map[string]string{"proxies.new.example.com": config.LockHash("p-1")},
	}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Update || plan.Actions[0].RemoteName != "old.example.com" {
		t.Fatalf("a locked proxy is renamed instead of recreated: %v", actionKinds(plan))
	}
}

func TestFindLockedRemote(t *testing.T) {
	remote := []map[string]interface{}{{"id": "a", "name": "one"}, {"id": "b", "name": "two"}}
	hash := config.LockHash("b")
	cloud := map[string]string{"serverlets.two": hash, "networks.two": hash}
	local := map[string]string{"serverlets.renamed": hash}
	if got := findLockedRemote(remote, map[string]bool{}, local, cloud, "serverlets"); got == nil || got["id"] != "b" {
		t.Fatalf("match = %v", got)
	}
	if got := findLockedRemote(remote, map[string]bool{}, local, cloud, ""); got != nil {
		t.Fatalf("no group, no match: %v", got)
	}
	if got := findLockedRemote(remote, map[string]bool{}, local, cloud, "networks"); got != nil {
		t.Fatalf("the network group has no local lock: %v", got)
	}
	if got := findLockedRemote(remote, map[string]bool{"btwo": true}, local, cloud, "serverlets"); got != nil {
		t.Fatalf("an already used remote must not match twice: %v", got)
	}
	if got := findLockedRemote(remote, map[string]bool{}, map[string]string{"serverlets.x": "other"}, cloud, "serverlets"); got != nil {
		t.Fatalf("different fingerprints must not match: %v", got)
	}
}

func TestMatchingResources(t *testing.T) {
	remote := []map[string]interface{}{{"id": "1", "name": "a"}, {"id": "2", "name": "b"}, {"id": "3", "name": "c"}}
	desired := []map[string]interface{}{{"name": "a"}, {"name": "c"}, {"name": "zzz"}}
	got := matchingResources(remote, desired, "name")
	if len(got) != 2 || got[0]["id"] != "1" || got[1]["id"] != "3" {
		t.Fatalf("matching = %v", got)
	}
	if got := matchingResources(nil, desired, "name"); got == nil || len(got) != 0 {
		t.Fatalf("empty remote must give an empty, non-nil list: %#v", got)
	}
}

func TestFindRemote(t *testing.T) {
	remote := []map[string]interface{}{{"id": "1", "name": "a"}, {"id": "2", "name": "b", "domain": "b.example.com"}}
	if got := findRemote(remote, map[string]interface{}{"id": "2", "name": "renamed"}, "name"); got["id"] != "2" {
		t.Fatalf("by id: %v", got)
	}
	if got := findRemote(remote, map[string]interface{}{"name": "a"}, "name"); got["id"] != "1" {
		t.Fatalf("by name: %v", got)
	}
	if got := findRemote(remote, map[string]interface{}{"name": "none"}, "name"); got != nil {
		t.Fatalf("no match: %v", got)
	}
	if got := findRemote(remote, map[string]interface{}{"domain": "b.example.com"}, "domain"); got["id"] != "2" {
		t.Fatalf("by domain: %v", got)
	}
	if got := findRemote(remote, map[string]interface{}{"domain": "a"}, "domain"); got["id"] != "1" {
		t.Fatalf("a zone may carry its domain in the name field: %v", got)
	}
	if got := findRemote(remote, map[string]interface{}{}, "name"); got != nil {
		t.Fatalf("nameless desired item must not match: %v", got)
	}
}

func TestChangedFieldsNormalizesNumbers(t *testing.T) {
	changes := changedFields(
		map[string]interface{}{"port": 8080, "image": "a", "same": float64(3), "list": []interface{}{"x"}},
		map[string]interface{}{"port": float64(8080), "image": "b", "same": 3, "list": []interface{}{"x"}},
	)
	if len(changes) != 1 || changes["image"] != "a" {
		t.Fatalf("changes = %v", changes)
	}
	if got := changedFields(map[string]interface{}{"x": 1.5}, map[string]interface{}{"x": 1.5}); len(got) != 0 {
		t.Fatalf("equal fractions are no change: %v", got)
	}
	if got := changedFields(map[string]interface{}{"x": "new"}, map[string]interface{}{}); got["x"] != "new" {
		t.Fatalf("a field missing remotely is a change: %v", got)
	}
}

func TestWritablePayloadDropsReadOnlyFields(t *testing.T) {
	got := writablePayload(map[string]interface{}{"id": "1", "createdAt": "x", "updatedAt": "y", "instances": 1, "state": "up", "records": []int{}, "name": "keep", "regionId": "r"})
	if len(got) != 2 || got["name"] != "keep" || got["regionId"] != "r" {
		t.Fatalf("payload = %v", got)
	}
}

func TestItemsAsMapsAndArrayMaps(t *testing.T) {
	if got, err := itemsAsMaps([]config.NetworkConfig{{Name: "a"}}); err != nil || len(got) != 1 || got[0]["name"] != "a" {
		t.Fatalf("itemsAsMaps = %v, %v", got, err)
	}
	if got, err := itemsAsMaps(nil); err != nil || got != nil {
		t.Fatalf("nil items = %v, %v", got, err)
	}
	if _, err := itemsAsMaps(make(chan int)); err == nil {
		t.Fatal("unmarshalable items must fail")
	}
	if _, err := itemsAsMaps("not a list"); err == nil {
		t.Fatal("a non-list must fail")
	}
	if got, err := arrayMaps(nil); err != nil || got != nil {
		t.Fatalf("arrayMaps(nil) = %v, %v", got, err)
	}
	if got, err := arrayMaps([]config.DNSRecordConfig{{Name: "a"}}); err != nil || len(got) != 1 {
		t.Fatalf("arrayMaps = %v, %v", got, err)
	}
	if _, err := arrayMaps(make(chan int)); err == nil {
		t.Fatal("unmarshalable records must fail")
	}
	if _, err := arrayMaps("nope"); err == nil {
		t.Fatal("non-array records must fail")
	}
}

func TestPlanClientIsNotCalledWhenNothingIsDeclared(t *testing.T) {
	f := newFakeAPI(t)
	plan, err := BuildPlan(f.client(), &config.Config{}, false)
	if err != nil || len(plan.Actions) != 0 {
		t.Fatalf("plan = %v, %v", plan, err)
	}
	if calls := f.calls; len(calls) != 0 {
		t.Fatalf("an empty config must not touch the API: %v", calls)
	}
	_ = apiclient.NewApiClientWithToken
}

// Without a project there is no scope to add (the API's token decides).
func TestPlanWithoutAProjectAddsNoScope(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Networks: []config.NetworkConfig{{Name: "backend"}}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range plan.Actions {
		if _, ok := action.Payload["projectId"]; ok {
			t.Errorf("no project configured, yet the payload has a projectId: %#v", action.Payload)
		}
	}
}

// The entrypoint is one command line and Cloud takes it as written; an array in the config is joined with quoting.
func TestAPIBodySendsEntrypointAsOneCommandLine(t *testing.T) {
	line := `bash -c "bash /data/a.sh && exec bash /data/b.sh"`
	if got := apiBody(map[string]interface{}{"entrypoint": line})["entrypoint"]; got != line {
		t.Fatalf("entrypoint = %#v, want %q", got, line)
	}

	var entrypoint config.Entrypoint
	if err := json.Unmarshal([]byte(`["bash","-c","bash /data/a.sh && exec bash /data/b.sh"]`), &entrypoint); err != nil {
		t.Fatal(err)
	}
	if string(entrypoint) != line {
		t.Fatalf("an array entrypoint became %q, want %q", entrypoint, line)
	}
}

// Cloud saves command lines trimmed and returns cpu, ram and size as numbers: a deployed config plans no change.
func TestPlanIsEmptyForWhatCloudReturnsAfterADeploy(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/serverlets":
			_, _ = w.Write([]byte(`[{"id":"sl-1","name":"web","image":"nginx","cpu":0.5,"ram":512,"entrypoint":"node server.js","healthcheck":"true"}]`))
		case "/v2/storages":
			_, _ = w.Write([]byte(`[{"id":"st-1","name":"data","size":0.5}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer ts.Close()
	cfg := &config.Config{
		Serverlets: []config.ServerletConfig{{Cpu: 0.5, Ram: 512, Serverlet: api.Serverlet{Name: "web", Image: "nginx", Healthcheck: "true\n"}, Entrypoint: "node server.js\n"}},
		Storages:   []config.StorageConfig{{Name: "data", Size: 0.5}},
	}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 0 {
		t.Fatalf("actions = %#v", plan.Actions)
	}
	cfg.Serverlets[0].Ram = 1024
	if plan, err = BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false); err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Changes["ram"] != float64(1024) || len(plan.Actions[0].Changes) != 1 {
		t.Fatalf("only ram changes: %#v", plan.Actions)
	}
}

// cpu, ram and size are optional: an unset one is not sent, so Cloud applies its default and keeps what it has.
func TestSizingIsNotSentWhenUnset(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "demo",
		Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}},
		Storages:   []config.StorageConfig{{Name: "data"}},
	}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range plan.Actions {
		for _, key := range []string{"cpu", "ram", "size"} {
			if value, set := action.Payload[key]; set {
				t.Errorf("%s %s sends %s = %v", action.Resource, action.Name, key, value)
			}
		}
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	// what Cloud filled in does not show as a change
	f.collections["/v2/serverlets"][0]["cpu"], f.collections["/v2/serverlets"][0]["ram"] = 0.15, 256
	f.collections["/v2/storages"][0]["size"] = 1
	again, err := BuildPlan(f.client(), cfg, false)
	if err != nil || len(again.Actions) != 0 {
		t.Fatalf("a second plan must be empty: %v %v", err, again.Actions)
	}
}

// maskVariable does what Cloud does with a variable: the value is kept only as
// what is shown, a mask for a secret.
func maskVariable(base string, item map[string]interface{}) {
	if base != "/v2/variables" {
		return
	}
	if value, ok := item["value"].(string); ok {
		delete(item, "value")
		if secret, _ := item["isSecret"].(bool); secret {
			value = MaskSecret(value)
		}
		item["maskedValue"] = value
	}
}

// A cron of futrou.json is sent with what it calls and how, and a changed timeout is an update, not a new cron.
func TestCronSettingsAreSentAndChangesAreUpdates(t *testing.T) {
	f := projectFake(t)
	httpType := api.CronTypeHttp
	cfg := &config.Config{Workspace: "acme", Project: "demo", Region: "europe",
		Crons: []config.CronConfig{{
			Name: "ping", Type: &httpType, Schedule: "*/5 * * * *", Method: "POST", Url: "https://example.com/health",
			Headers: map[string]string{"X-Env": "prod"}, Body: `{"a":1}`, Timeout: 45, Enabled: true,
		}},
	}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Create || plan.Actions[0].Resource != "cron" {
		t.Fatalf("plan = %v", actionKinds(plan))
	}
	payload := plan.Actions[0].Payload
	if payload["schedule"] != "*/5 * * * *" || payload["method"] != "POST" || payload["url"] != "https://example.com/health" || payload["body"] != `{"a":1}` {
		t.Errorf("payload = %#v", payload)
	}
	if payload["timeout"] != float64(45) && payload["timeout"] != 45 {
		t.Errorf("the timeout is sent: %#v", payload["timeout"])
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}

	cfg.Crons[0].Timeout = 90
	again, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Actions) != 1 || again.Actions[0].Type != Update || again.Actions[0].Changes["timeout"] == nil {
		t.Fatalf("a changed timeout is an update of the cron: %v", actionKinds(again))
	}
}

// assertResourcePlanned runs the same checks for one type of resource, the way a deploy meets it: declared
// and missing it is created in the scope of the project, once Cloud has it nothing changes, a changed
// declaration updates it, and Cloud having it undeclared deletes it.
func assertResourcePlanned(t *testing.T, spec resourceSpec, declare, change func(*config.Config)) {
	t.Helper()
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "demo"}
	declare(cfg)

	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Create || plan.Actions[0].Resource != spec.resource || plan.Actions[0].Path != spec.path {
		t.Fatalf("a declared resource that Cloud lacks is created at %s: %v", spec.path, actionKinds(plan))
	}
	created := plan.Actions[0]
	if created.Payload["projectId"] != "proj-1" || created.Payload["workspaceId"] != "ws-1" {
		t.Fatalf("a create carries the scope of the project: %v", created.Payload)
	}

	remote := map[string]interface{}{"id": "remote-1"}
	for key, value := range created.Payload {
		remote[key] = value
	}
	f.seed(spec.path, remote)
	if plan, err = BuildPlan(f.client(), cfg, false); err != nil || len(plan.Actions) != 0 {
		t.Fatalf("what Cloud has as declared plans nothing: %v %v", actionKinds(plan), err)
	}

	changed := &config.Config{Workspace: "acme", Project: "demo"}
	declare(changed)
	change(changed)
	if plan, err = BuildPlan(f.client(), changed, false); err != nil {
		t.Fatal(err)
	}
	// the config Cloud gives for a project has no IDs, so an action either knows it or looks it up in the workspace
	resolvable := func(a Action) bool { return a.ID == "remote-1" || a.Query == "?workspaceId=ws-1" }
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Update || !resolvable(plan.Actions[0]) || len(plan.Actions[0].Changes) == 0 {
		t.Fatalf("a changed declaration updates what Cloud has: %v (action %+v)", actionKinds(plan), plan.Actions)
	}

	if plan, err = BuildPlan(f.client(), &config.Config{Workspace: "acme", Project: "demo"}, false); err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Delete || !resolvable(plan.Actions[0]) {
		t.Fatalf("what Cloud has and the config does not declare is deleted: %v", actionKinds(plan))
	}
	if plan, err = BuildPlan(f.client(), cfg, true); err != nil || len(plan.Actions) != 1 || plan.Actions[0].Type != Delete {
		t.Fatalf("destroying deletes what is declared: %v %v", actionKinds(plan), err)
	}
}
