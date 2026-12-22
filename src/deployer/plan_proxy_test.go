package deployer

import (
	"testing"

	"futrou-cli/src/config"
)

func TestProxyResourceIsPlanned(t *testing.T) {
	assertResourcePlanned(t, proxyResource,
		func(c *config.Config) {
			c.Proxies = []config.ProxyConfig{{Domain: "app.example.com", Target: "web", Port: 8080}}
		},
		func(c *config.Config) { c.Proxies[0].Port = 9090 })
}

func TestProxyResourceIsFoundByItsDomain(t *testing.T) {
	if !proxyResource.regional || proxyResource.path != "/v2/proxies" || proxyResource.nameKey != "domain" {
		t.Fatalf("spec = %+v", proxyResource)
	}
}

// Cloud keeps the target of a proxy as "serverlet-<name>"; naming the serverlet as it is called is not a change.
func TestProxyTargetIsNotAChangeWhenCloudStoresTheServerletsInternalName(t *testing.T) {
	for stored, wantChanges := range map[string]int{"serverlet-web": 0, "web": 0, "serverlet-other": 1, "https://example.com": 1} {
		f := projectFake(t)
		cfg := &config.Config{Workspace: "acme", Project: "demo", Proxies: []config.ProxyConfig{{Domain: "app.example.com", Target: "web", Port: 80}}}
		plan, err := BuildPlan(f.client(), cfg, false)
		if err != nil {
			t.Fatal(err)
		}
		remote := map[string]interface{}{"id": "p-1"}
		for key, value := range plan.Actions[0].Payload {
			remote[key] = value
		}
		remote["target"] = stored
		f.seed("/v2/proxies", remote)
		plan, err = BuildPlan(f.client(), cfg, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Actions) != wantChanges {
			t.Fatalf("stored target %q: plan = %v, want %d change(s)", stored, actionKinds(plan), wantChanges)
		}
	}
}

func TestProxyTargetsMatch(t *testing.T) {
	for _, tc := range []struct {
		declared, stored interface{}
		want             bool
	}{
		{"web", "serverlet-web", true}, {"web", "web", false}, {"", "serverlet-", false}, {nil, "serverlet-web", false}, {"web", nil, false}, {80, "serverlet-80", false},
	} {
		if got := proxyTargetsMatch(tc.declared, tc.stored); got != tc.want {
			t.Errorf("proxyTargetsMatch(%v, %v) = %v, want %v", tc.declared, tc.stored, got, tc.want)
		}
	}
}
