package deployer

import (
	"futrou-cli/src/api"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"strings"
	"testing"
)

func TestResolveRegionID(t *testing.T) {
	ts := regionsServer(t)
	defer ts.Close()
	client := apiclient.NewApiClientWithToken(ts.URL, "token")
	for region, want := range map[string]string{
		"reg-eu": "reg-eu", "europe": "reg-eu", "EUROPE": "reg-eu", "Europe (Frankfurt)": "reg-eu", "us-east": "reg-us",
	} {
		got, err := ResolveRegionID(client, region)
		if err != nil || got != want {
			t.Errorf("ResolveRegionID(%q) = %q, %v; want %q", region, got, err, want)
		}
	}
	_, err := ResolveRegionID(client, "mars")
	if err == nil || !strings.Contains(err.Error(), `"mars"`) || !strings.Contains(err.Error(), "europe, us-east") {
		t.Fatalf("expected an error listing the available regions, got %v", err)
	}
}

func TestBuildPlanAppliesProjectRegionToEveryRegionalResource(t *testing.T) {
	ts := regionsServer(t)
	defer ts.Close()

	cfg := &config.Config{
		Region:     "europe",
		Networks:   []config.NetworkConfig{{Name: "backend"}},
		Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}, {Serverlet: api.Serverlet{Name: "eu-only", Image: "nginx", RegionId: "reg-us"}}},
		Storages:   []config.StorageConfig{{Name: "data"}},
		Proxies:    []config.ProxyConfig{{Domain: "example.com"}},
		Crons:      []config.CronConfig{{Name: "job"}},
		DNS:        []config.DNSConfig{{Domain: "example.com", Name: "example.com"}},
	}
	// The DNS zone is looked up during planning; answer it from a shared table.
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	regions := map[string]interface{}{}
	for _, action := range plan.Actions {
		if action.Type == Create {
			regions[action.Resource+":"+action.Name] = action.Payload["regionId"]
		}
	}
	want := map[string]interface{}{
		"network:backend": "reg-eu", "serverlet:web": "reg-eu", "serverlet:eu-only": "reg-us",
		"storage:data": "reg-eu", "proxy:example.com": "reg-eu", "cron:job": "reg-eu", "dns zone:example.com": nil,
	}
	for key, region := range want {
		if got, ok := regions[key]; !ok || got != region {
			t.Errorf("%s regionId = %v (present %v), want %v", key, got, ok, region)
		}
	}
}

func TestBuildPlanWithoutRegionDoesNotListRegions(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{"/v2/serverlets": []map[string]interface{}{}}) // /v2/regions would fail the test
	defer ts.Close()
	cfg := &config.Config{Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, present := plan.Actions[0].Payload["regionId"]; present {
		t.Fatalf("no region configured, so no regionId: %#v", plan.Actions[0].Payload)
	}
}

func TestBuildPlanUnknownRegionFailsBeforePlanning(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{"/v2/regions": []map[string]interface{}{{"id": "reg-eu", "name": "europe"}}})
	defer ts.Close()
	cfg := &config.Config{Region: "mars", Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web"}}}}
	if _, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false); err == nil {
		t.Fatal("expected an unknown region error")
	}
}

func TestBuildPlanRegionAlreadyAppliedIsNoChange(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{
		"/v2/regions":    []map[string]interface{}{{"id": "reg-eu", "name": "europe"}},
		"/v2/serverlets": []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx", "regionId": "reg-eu"}},
	})
	defer ts.Close()
	cfg := &config.Config{Region: "europe", Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
	plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
	if err != nil || len(plan.Actions) != 0 {
		t.Fatalf("a serverlet already in the region needs no change: %#v, %v", plan.Actions, err)
	}
}

func TestResolveRegionIDErrors(t *testing.T) {
	f := newFakeAPI(t)
	f.fail("GET", "/v2/regions", 500)
	if _, err := ResolveRegionID(f.client(), "europe"); err == nil || !strings.Contains(err.Error(), "listing regions") {
		t.Fatalf("error = %v", err)
	}
	g := newFakeAPI(t)
	g.seed("/v2/regions", map[string]interface{}{"id": "r-1", "displayName": "Only Display"})
	if id, err := ResolveRegionID(g.client(), "only display"); err != nil || id != "r-1" {
		t.Fatalf("display names match case-insensitively: %q, %v", id, err)
	}
	if _, err := ResolveRegionID(g.client(), "x"); err == nil {
		t.Fatal("expected not found")
	}
}
