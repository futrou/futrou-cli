package deployer

import (
	"encoding/json"
	"futrou-cli/src/api"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestApplyExecutesActionsInOrder(t *testing.T) {
	var calls []recordedCall
	ts := recordingServer(t, "", &calls)
	defer ts.Close()

	plan := &Plan{Actions: []Action{
		{Type: Create, Resource: "network", Name: "backend", Payload: map[string]interface{}{"name": "backend"}, Path: "/v2/networks"},
		{Type: Update, Resource: "serverlet", Name: "web", ID: "sl-1", Changes: map[string]interface{}{"image": "nginx:2"}, Path: "/v2/serverlets"},
		{Type: Delete, Resource: "storage", Name: "data", ID: "st-1", Path: "/v2/storages"},
	}}
	if err := Apply(apiclient.NewApiClientWithToken(ts.URL, "token"), plan); err != nil {
		t.Fatal(err)
	}
	want := []recordedCall{{"POST", "/v2/networks"}, {"PATCH", "/v2/serverlets/sl-1"}, {"DELETE", "/v2/storages/st-1"}}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}

func TestApplyStopsAtFirstFailure(t *testing.T) {
	var calls []recordedCall
	ts := recordingServer(t, "/v2/storages/st-1", &calls)
	defer ts.Close()

	plan := &Plan{Actions: []Action{
		{Type: Delete, Resource: "storage", Name: "data", ID: "st-1", Path: "/v2/storages"},
		{Type: Delete, Resource: "project", Name: "demo", ID: "proj-1", Path: "/v2/projects"},
	}}
	err := Apply(apiclient.NewApiClientWithToken(ts.URL, "token"), plan)
	if err == nil || !strings.Contains(err.Error(), `delete storage "data"`) {
		t.Fatalf("expected a descriptive error, got %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("the project must not be deleted after a failure: %v", calls)
	}
}

func TestApplyResolvesMissingIDsByName(t *testing.T) {
	var calls []recordedCall
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, recordedCall{r.Method, r.URL.Path})
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			json.NewEncoder(w).Encode([]map[string]string{{"id": "net-9", "name": "backend"}})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{})
	}))
	defer ts.Close()

	plan := &Plan{Actions: []Action{{Type: Delete, Resource: "network", Name: "backend", Path: "/v2/networks"}}}
	if err := Apply(apiclient.NewApiClientWithToken(ts.URL, "token"), plan); err != nil {
		t.Fatal(err)
	}
	if last := calls[len(calls)-1]; last != (recordedCall{"DELETE", "/v2/networks/net-9"}) {
		t.Fatalf("calls = %v", calls)
	}

	missing := &Plan{Actions: []Action{{Type: Delete, Resource: "network", Name: "ghost", Path: "/v2/networks"}}}
	if err := Apply(apiclient.NewApiClientWithToken(ts.URL, "token"), missing); err == nil {
		t.Fatal("expected an error for an unknown resource")
	}
}

func TestApplyWithFakeAPIResolvesIDsAndFailsClearly(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("/v2/serverlets", map[string]interface{}{"id": "sl-1", "name": "web", "image": "old"})
	plan := &Plan{Actions: []Action{
		{Type: Update, Resource: "serverlet", Name: "web-new", RemoteName: "web", Changes: map[string]interface{}{"name": "web-new", "image": "new"}, Path: "/v2/serverlets"},
	}}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	if got := f.collections["/v2/serverlets"][0]; got["name"] != "web-new" || got["image"] != "new" {
		t.Fatalf("remote = %v", got)
	}
	if got := f.mutations(); len(got) != 1 || got[0] != "PATCH /v2/serverlets/sl-1" {
		t.Fatalf("mutations = %v", got)
	}

	for name, tc := range map[string]struct {
		action Action
		setup  func(*fakeAPI)
		want   string
	}{
		"update of unknown resource":    {Action{Type: Update, Resource: "serverlet", Name: "ghost", Path: "/v2/serverlets"}, func(*fakeAPI) {}, `serverlet "ghost" not found`},
		"delete of unknown resource":    {Action{Type: Delete, Resource: "network", Name: "ghost", Path: "/v2/networks"}, func(*fakeAPI) {}, `network "ghost" not found`},
		"listing fails while resolving": {Action{Type: Delete, Resource: "network", Name: "n", Path: "/v2/networks"}, func(g *fakeAPI) { g.fail("GET", "/v2/networks", 500) }, "resolving network"},
		"create rejected":               {Action{Type: Create, Resource: "proxy", Name: "p", Payload: map[string]interface{}{"domain": "p"}, Path: "/v2/proxies"}, func(g *fakeAPI) { g.fail("POST", "/v2/proxies", 422) }, `create proxy "p"`},
		"patch rejected":                {Action{Type: Update, Resource: "cron", Name: "c", ID: "c-1", Changes: map[string]interface{}{"x": 1}, Path: "/v2/crons"}, func(g *fakeAPI) { g.fail("PATCH", "/v2/crons/c-1", 409) }, `update cron "c"`},
		"delete rejected":               {Action{Type: Delete, Resource: "storage", Name: "s", ID: "s-1", Path: "/v2/storages"}, func(g *fakeAPI) { g.fail("DELETE", "/v2/storages/s-1", 500) }, `delete storage "s"`},
	} {
		t.Run(name, func(t *testing.T) {
			g := newFakeAPI(t)
			tc.setup(g)
			err := Apply(g.client(), &Plan{Actions: []Action{tc.action}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	if err := Apply(f.client(), &Plan{}); err != nil {
		t.Fatalf("an empty plan applies cleanly: %v", err)
	}
}

// The real API refuses to create a resource without workspaceId or projectId.
func TestApplySendsTheProjectScopeWithEveryCreate(t *testing.T) {
	f := projectFake(t)
	plan, err := BuildPlan(f.client(), fullConfig(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range plan.Actions {
		if action.Type != Create {
			continue
		}
		if action.Payload["projectId"] != "proj-1" {
			t.Errorf("create %s %q must carry projectId proj-1: %#v", action.Resource, action.Name, action.Payload)
		}
		if action.Payload["workspaceId"] != "ws-1" {
			t.Errorf("create %s %q must carry workspaceId ws-1: %#v", action.Resource, action.Name, action.Payload)
		}
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
}

// The config and the API both keep a serverlet's entrypoint as one command line.
func TestApplySendsTheEntrypointAsOneString(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "demo", Serverlets: []config.ServerletConfig{
		{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx:1"}, Entrypoint: "node server.js"},
	}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	got := f.collections["/v2/serverlets"][0]["entrypoint"]
	if got != "node server.js" {
		t.Fatalf("entrypoint sent to the API = %#v, want node server.js", got)
	}
	// planned again, the stored string equals the configured string: nothing to do
	again, err := BuildPlan(f.client(), cfg, false)
	if err != nil || len(again.Actions) != 0 {
		t.Fatalf("a second plan must be empty: %v %v", err, again.Actions)
	}
	// an update sends a string as well
	cfg.Serverlets[0].Entrypoint = "node other.js"
	update, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(f.client(), update); err != nil {
		t.Fatal(err)
	}
	if got := f.collections["/v2/serverlets"][0]["entrypoint"]; got != "node other.js" {
		t.Fatalf("updated entrypoint = %#v", got)
	}
}

// The config maps a path to a storage ("/data": id); the API maps the storage ID to the path.
func TestApplySendsMountsAsStorageToPath(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "demo", Serverlets: []config.ServerletConfig{
		{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx:1", Mounts: map[string]string{"/data": "st-1"}}},
	}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	if got := f.collections["/v2/serverlets"][0]["mounts"]; !reflect.DeepEqual(got, map[string]interface{}{"st-1": "/data"}) {
		t.Fatalf("mounts sent to the API = %#v, want {st-1: /data}", got)
	}
	again, err := BuildPlan(f.client(), cfg, false)
	if err != nil || len(again.Actions) != 0 {
		t.Fatalf("a second plan must be empty: %v %v", err, again.Actions)
	}
}
