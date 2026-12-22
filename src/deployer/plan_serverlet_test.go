package deployer

import (
	"strings"
	"testing"

	"futrou-cli/src/api"
	"futrou-cli/src/config"
)

func TestServerletResourceIsPlanned(t *testing.T) {
	assertResourcePlanned(t, serverletResource,
		func(c *config.Config) {
			c.Serverlets = []config.ServerletConfig{{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx:1"}}}
		},
		func(c *config.Config) { c.Serverlets[0].Image = "nginx:2" })
}

// What a serverlet needs is created first and deleted last.
func TestServerletResourceIsOrderedByWhatItNeeds(t *testing.T) {
	serverlets := []config.ServerletConfig{
		{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx"}},
		{Cpu: 0.5, Serverlet: api.Serverlet{Name: "db", Image: "postgres"}},
	}
	serverlets[0].Needs = []string{"db:healthy"}
	for destroy, want := range map[bool]string{false: "create serverlet db|create serverlet web", true: ""} {
		f := projectFake(t)
		plan, err := BuildPlan(f.client(), &config.Config{Workspace: "acme", Project: "demo", Serverlets: serverlets}, destroy)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(actionKinds(plan), "|"); got != want {
			t.Fatalf("destroy=%v: plan = %q, want %q", destroy, got, want)
		}
	}
}

// env and secrets are variables of a serverlet, so they are not sent as fields of it.
func TestServerletResourceKeepsEnvOutOfItsFields(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "demo", Env: map[string]string{"TZ": "UTC"},
		Serverlets: []config.ServerletConfig{{Cpu: 0.5, Env: map[string]string{"MODE": "prod"}, Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 {
		t.Fatalf("plan = %v", actionKinds(plan))
	}
	for _, field := range []string{"env", "secrets"} {
		if _, ok := plan.Actions[0].Payload[field]; ok {
			t.Fatalf("%s must not be a field of the serverlet: %v", field, plan.Actions[0].Payload)
		}
	}
	if len(plan.Actions[0].Details) == 0 && plan.Actions[0].after == nil {
		t.Fatalf("the variables are planned beside the serverlet: %+v", plan.Actions[0])
	}
}

func TestServerletResourceIsRegional(t *testing.T) {
	if !serverletResource.regional || serverletResource.path != "/v2/serverlets" || serverletResource.nameKey != "name" {
		t.Fatalf("spec = %+v", serverletResource)
	}
	if serverletResource.prepare == nil || serverletResource.take == nil || serverletResource.onCreate == nil || serverletResource.onUpdate == nil {
		t.Fatal("a serverlet has variables and needs to plan")
	}
}

// The same name cannot be an env and a secret of the project: the plan fails before anything is sent.
func TestServerletResourceRefusesAVariableThatIsEnvAndSecret(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "demo", Env: map[string]string{"KEY": "a"}, Secrets: map[string]string{"KEY": "b"},
		Serverlets: []config.ServerletConfig{{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
	if _, err := BuildPlan(f.client(), cfg, false); err == nil || !strings.Contains(err.Error(), "KEY") {
		t.Fatalf("error = %v", err)
	}
}
