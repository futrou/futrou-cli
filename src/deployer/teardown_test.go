package deployer

import (
	"encoding/json"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildTeardownPlanDeletesDependentsFirstThenProject(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/projects":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"id": "proj-1", "name": "demo"}})
		default:
			if r.URL.Query().Get("projectId") != "proj-1" {
				t.Errorf("%s must be scoped to the project", r.URL.Path)
			}
			json.NewEncoder(w).Encode([]map[string]interface{}{{"id": "id" + r.URL.Path, "name": r.URL.Path, "domain": r.URL.Path}})
		}
	}))
	defer ts.Close()

	cfg := &config.Config{Workspace: "11111111-1111-1111-1111-111111111111", Project: "demo"}
	plan, err := BuildTeardownPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, action := range plan.Actions {
		if action.Type != Delete || action.ID == "" {
			t.Fatalf("unexpected action: %#v", action)
		}
		order = append(order, action.Resource)
	}
	want := []string{"cron", "proxy", "statico", "serverlet", "storage", "network", "dns zone", "project"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
	if last := plan.Actions[len(plan.Actions)-1]; last.Path != "/v2/projects" || last.ID != "proj-1" {
		t.Fatalf("the project must be deleted last: %#v", last)
	}
}

func TestBuildTeardownPlanRequiresProject(t *testing.T) {
	if _, err := BuildTeardownPlan(apiclient.NewApiClientWithToken("http://unused.invalid", "token"), &config.Config{}); err == nil {
		t.Fatal("expected an error without a project")
	}
}

func TestBuildTeardownPlanDeletesServerletsThatOthersNeedLast(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/projects":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"id": "proj-1", "name": "demo"}})
		case "/v2/serverlets":
			json.NewEncoder(w).Encode([]map[string]interface{}{
				{"id": "sl-db", "name": "db"}, {"id": "sl-web", "name": "web", "needs": []string{"db:healthy"}}, {"id": "sl-job", "name": "job", "needs": []string{"web"}},
			})
		default:
			json.NewEncoder(w).Encode([]map[string]interface{}{})
		}
	}))
	defer ts.Close()
	cfg := &config.Config{Workspace: "11111111-1111-1111-1111-111111111111", Project: "demo"}
	plan, err := BuildTeardownPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, action := range plan.Actions {
		if action.Resource == "serverlet" {
			order = append(order, action.Name)
		}
	}
	if strings.Join(order, ",") != "job,web,db" {
		t.Fatalf("serverlets must be deleted dependents first, got %v", order)
	}
}

func TestBuildTeardownPlanWithFakeAPI(t *testing.T) {
	f := projectFake(t)
	f.seed("/v2/serverlets", map[string]interface{}{"id": "s-db", "name": "db", "projectId": "proj-1"})
	f.seed("/v2/serverlets", map[string]interface{}{"id": "s-api", "name": "api", "projectId": "proj-1", "needs": []interface{}{"db"}})
	f.seed("/v2/serverlets", map[string]interface{}{"id": "s-other", "name": "other", "projectId": "proj-2"})
	f.seed("/v2/networks", map[string]interface{}{"id": "n-1", "name": "net", "projectId": "proj-1"})
	cfg := &config.Config{Workspace: "acme", Project: "demo"}
	plan, err := BuildTeardownPlan(f.client(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(actionKinds(plan), "|"); got != "delete serverlet api|delete serverlet db|delete network net|delete project demo" {
		t.Fatalf("plan = %s", got)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	if len(f.collections["/v2/projects"]) != 0 || len(f.collections["/v2/networks"]) != 0 {
		t.Fatal("the project and its resources must be gone")
	}
	if len(f.collections["/v2/serverlets"]) != 1 || f.collections["/v2/serverlets"][0]["id"] != "s-other" {
		t.Fatalf("resources of other projects stay: %v", f.collections["/v2/serverlets"])
	}

	g := projectFake(t)
	g.fail("GET", "/v2/storages", 500)
	if _, err := BuildTeardownPlan(g.client(), cfg); err == nil || !strings.Contains(err.Error(), "storages") {
		t.Fatalf("error = %v", err)
	}
	h := projectFake(t)
	if _, err := BuildTeardownPlan(h.client(), &config.Config{Workspace: "acme", Project: "ghost"}); err == nil {
		t.Fatal("an unknown project must fail")
	}
}
