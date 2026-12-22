package deployer

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"futrou-cli/src/api"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/cliconfig"
	"futrou-cli/src/config"
)

func TestPlanWorkspaceUsesTheLoginDefaultWhenTheConfigNamesNone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FUTROU_API_URL", "")
	t.Setenv("FUTROU_API_TOKEN", "")
	ts := httptest.NewServer(http.NotFoundHandler())
	defer ts.Close()

	stored := &cliconfig.CliConfig{}
	stored.SetDefaultWorkspace(ts.URL, "ws-default")
	if err := cliconfig.Save(stored); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".futrou")); err != nil {
		t.Fatal(err)
	}

	w := &planWorkspace{client: apiclient.NewApiClientWithToken(ts.URL, "tok"), cfg: &config.Config{}}
	if id, err := w.get(); err != nil || id != "ws-default" {
		t.Fatalf("workspace = %q, %v; want the login default", id, err)
	}
}

func TestPlanWorkspaceResolvesANameOnce(t *testing.T) {
	var lists int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&lists, 1)
		json.NewEncoder(w).Encode([]map[string]string{{"id": "ws-1", "name": "acme"}})
	}))
	defer ts.Close()

	w := &planWorkspace{client: apiclient.NewApiClientWithToken(ts.URL, "tok"), cfg: &config.Config{Workspace: "acme"}}
	for i := 0; i < 5; i++ {
		if id, err := w.get(); err != nil || id != "ws-1" {
			t.Fatalf("workspace = %q, %v", id, err)
		}
	}
	if lists != 1 {
		t.Errorf("the workspace was looked up %d times, want 1", lists)
	}
}

func TestPlanWorkspaceIsEmptyWithoutAnyWorkspace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FUTROU_API_URL", "")
	t.Setenv("FUTROU_API_TOKEN", "")
	w := &planWorkspace{client: apiclient.NewApiClientWithToken("http://127.0.0.1:1", "tok"), cfg: &config.Config{}}
	if id, err := w.get(); err != nil || id != "" {
		t.Fatalf("workspace = %q, %v; want none", id, err)
	}
}

// scopedAPI is a fake of the Cloud lists: like Cloud, it refuses a list that
// names neither a project nor a workspace. workspaceWide is what a list of the
// whole workspace returns; a list of one project is empty.
func scopedAPI(t *testing.T, workspaceWide map[string]interface{}, lists *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/workspaces":
			json.NewEncoder(w).Encode([]map[string]string{{"id": "ws-1", "name": "acme"}})
		case "/v2/workspaces/ws-1":
			json.NewEncoder(w).Encode(map[string]string{"id": "ws-1", "name": "acme"})
		case "/v2/projects":
			json.NewEncoder(w).Encode([]map[string]string{{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}})
		default:
			*lists = append(*lists, r.URL.RequestURI())
			query := r.URL.Query()
			if query.Get("projectId") == "" && query.Get("workspaceId") == "" {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"message": "No workspaceId provided"})
				return
			}
			if items, ok := workspaceWide[r.URL.Path]; ok && query.Get("projectId") == "" {
				json.NewEncoder(w).Encode(items)
				return
			}
			json.NewEncoder(w).Encode([]string{})
		}
	}))
}

func webServerlet(project string) *config.Config {
	return &config.Config{Workspace: "acme", Project: project, Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
}

func serverletActions(plan *Plan) []Action {
	var actions []Action
	for _, action := range plan.Actions {
		if action.Resource == "serverlet" {
			actions = append(actions, action)
		}
	}
	return actions
}

func TestPlanForAnEmptyExistingProjectNamesTheWorkspaceInEveryList(t *testing.T) {
	var lists []string
	ts := scopedAPI(t, nil, &lists)
	defer ts.Close()

	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "tok"), webServerlet("demo"), false)
	if err != nil {
		t.Fatal(err)
	}
	if actions := serverletActions(plan); len(actions) != 1 || actions[0].Type != Create {
		t.Fatalf("serverlet actions = %#v, want one create", actions)
	}
	// only a type the config declares has anything to look for outside the project
	for _, list := range lists {
		if !strings.Contains(list, "projectId=") && list != "/v2/serverlets?workspaceId=ws-1" {
			t.Errorf("needless or unscoped list: %s", list)
		}
	}
}

func TestPlanNeverAdoptsAResourceOutsideTheProject(t *testing.T) {
	for name, owner := range map[string]interface{}{"another project": "proj-2", "no project": nil} {
		t.Run(name, func(t *testing.T) {
			var lists []string
			ts := scopedAPI(t, map[string]interface{}{
				"/v2/serverlets": []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "caddy", "projectId": owner}},
			}, &lists)
			defer ts.Close()

			plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "tok"), webServerlet("demo"), false)
			if err != nil {
				t.Fatal(err)
			}
			if actions := serverletActions(plan); len(actions) != 1 || actions[0].Type != Create {
				t.Fatalf("serverlet actions = %#v, want one create", actions)
			}
		})
	}
}

func TestPlanDestroyLeavesResourcesOutsideTheProject(t *testing.T) {
	var lists []string
	ts := scopedAPI(t, map[string]interface{}{
		"/v2/serverlets": []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx", "projectId": "proj-2"}},
	}, &lists)
	defer ts.Close()

	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "tok"), webServerlet("demo"), true)
	if err != nil {
		t.Fatal(err)
	}
	if actions := serverletActions(plan); len(actions) != 0 {
		t.Fatalf("another project's serverlet must not be deleted: %#v", actions)
	}
}

func TestPlanFindsTheProjectsResourceInTheWorkspaceList(t *testing.T) {
	var lists []string
	ts := scopedAPI(t, map[string]interface{}{
		"/v2/serverlets": []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx", "projectId": "proj-1"}},
	}, &lists)
	defer ts.Close()

	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "tok"), webServerlet("demo"), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range serverletActions(plan) {
		if action.Type == Create {
			t.Fatalf("an existing serverlet must not be recreated: %#v", plan.Actions)
		}
	}
}

func TestPlanWithoutAProjectNamesTheWorkspace(t *testing.T) {
	var lists []string
	ts := scopedAPI(t, nil, &lists)
	defer ts.Close()

	if _, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "tok"), webServerlet(""), false); err != nil {
		t.Fatal(err)
	}
}

// The API refuses to list without a workspace, so an update or delete that has to look
// its ID up (the cloud config carries none for serverlets) lists in the plan's workspace.
func TestAddListQueriesScopesEveryActionThatResolvesItsID(t *testing.T) {
	planner := &resourcePlanner{
		workspace: &planWorkspace{id: "ws 1", done: true},
		plan: &Plan{Actions: []Action{
			{Type: Update, Resource: "serverlet", Name: "web", Path: "/v2/serverlets"},
			{Type: Delete, Resource: "proxy", Name: "a.example.com", Path: "/v2/proxies"},
			{Type: Update, Resource: "statico", Name: "docs", Path: "/v2/staticos"},
			{Type: Create, Resource: "cron", Name: "nightly", Path: "/v2/crons"},
			{Type: Update, Resource: "storage", Name: "data", ID: "s-1", Path: "/v2/storages"},
			{Type: Update, Resource: "dns record", Name: "example.com / www A", Path: "/v2/dns/z-1/records"},
		}},
	}
	if err := planner.addListQueries(); err != nil {
		t.Fatal(err)
	}
	want := []string{"?workspaceId=ws+1", "?workspaceId=ws+1", "?workspaceId=ws+1", "", "", ""}
	for i, action := range planner.plan.Actions {
		if action.Query != want[i] {
			t.Errorf("%s %s: query = %q, want %q", action.Type, action.Resource, action.Query, want[i])
		}
	}
}

func TestAddListQueriesWithoutAWorkspaceAddsNothing(t *testing.T) {
	planner := &resourcePlanner{
		workspace: &planWorkspace{done: true},
		plan:      &Plan{Actions: []Action{{Type: Update, Resource: "serverlet", Name: "web", Path: "/v2/serverlets"}}},
	}
	if err := planner.addListQueries(); err != nil {
		t.Fatal(err)
	}
	if planner.plan.Actions[0].Query != "" {
		t.Fatalf("query = %q", planner.plan.Actions[0].Query)
	}
}
