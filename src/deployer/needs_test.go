package deployer

import (
	"futrou-cli/src/api"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"strings"
	"testing"
)

func TestOrderByNeeds(t *testing.T) {
	items := []map[string]interface{}{
		{"name": "web", "needs": []interface{}{"db:healthy", "cache"}},
		{"name": "worker", "needs": []interface{}{"web"}},
		{"name": "db"},
		{"name": "cache", "needs": []interface{}{"db:started"}},
		{"name": "solo"},
	}
	if got := names(orderByNeeds(items, false)); got != "db,cache,web,worker,solo" {
		t.Errorf("create order = %s", got)
	}
	if got := names(orderByNeeds(items, true)); got != "solo,worker,web,cache,db" {
		t.Errorf("delete order = %s", got)
	}
	// Unknown and cyclic needs must not hang or drop serverlets.
	odd := []map[string]interface{}{
		{"name": "a", "needs": []interface{}{"b", "ghost", ":bad"}}, {"name": "b", "needs": []interface{}{"a"}},
	}
	if got := orderByNeeds(odd, false); len(got) != 2 {
		t.Errorf("no serverlet may be dropped, got %s", names(got))
	}
}

func TestBuildPlanCreatesServerletsAfterTheOnesTheyNeed(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{"/v2/serverlets": []map[string]interface{}{}})
	defer ts.Close()
	cfg := &config.Config{Serverlets: []config.ServerletConfig{
		{Serverlet: api.Serverlet{Name: "web", Image: "nginx", Needs: []string{"db:healthy"}}},
		{Serverlet: api.Serverlet{Name: "db", Image: "postgres"}},
	}}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 2 || plan.Actions[0].Name != "db" || plan.Actions[1].Name != "web" {
		t.Fatalf("db must be created before web: %#v", plan.Actions)
	}
	needs, _ := plan.Actions[1].Payload["needs"].([]interface{})
	if len(needs) != 1 || needs[0] != "db:healthy" {
		t.Fatalf("the needs must be sent as written: %#v", plan.Actions[1].Payload["needs"])
	}
}

func TestBuildPlanServletNeedsOrderAcrossUpdates(t *testing.T) {
	f := newFakeAPI(t)
	cfg := &config.Config{Serverlets: []config.ServerletConfig{
		{Serverlet: api.Serverlet{Name: "web", Image: "w", Needs: []string{"api:healthy"}}},
		{Serverlet: api.Serverlet{Name: "api", Image: "a", Needs: []string{"db"}}},
		{Serverlet: api.Serverlet{Name: "db", Image: "d"}},
	}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(actionKinds(plan), "|"); got != "create serverlet db|create serverlet api|create serverlet web" {
		t.Fatalf("plan = %s", got)
	}
}
