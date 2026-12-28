package deployer

import (
	"testing"

	"futrou-cli/src/config"
)

func TestCronResourceIsPlanned(t *testing.T) {
	assertResourcePlanned(t, cronResource,
		func(c *config.Config) {
			c.Crons = []config.CronConfig{{Name: "nightly", Schedule: "0 0 * * *", Method: "GET", Url: "https://example.com/"}}
		},
		func(c *config.Config) { c.Crons[0].Schedule = "30 1 * * *" })
}

func TestCronResourceIsRegional(t *testing.T) {
	if !cronResource.regional || cronResource.path != "/v2/crons" || cronResource.nameKey != "name" {
		t.Fatalf("spec = %+v", cronResource)
	}
}

// Cloud refuses a cron without a method, so one that names none is created with HEAD.
func TestPlanCronCreateDefaultsToHEAD(t *testing.T) {
	ts := routedServer(t, map[string]interface{}{"/v2/projects": []interface{}{}})
	defer ts.Close()
	p := &resourcePlanner{plan: &Plan{}}
	for _, tc := range []struct{ declared, want string }{{"", "HEAD"}, {"GET", "GET"}} {
		payload := map[string]interface{}{"name": "tick"}
		if tc.declared != "" {
			payload["method"] = tc.declared
		}
		action := Action{Payload: payload}
		if err := cronResource.onCreate(p, nil, nil, &action); err != nil || action.Payload["method"] != tc.want {
			t.Fatalf("method = %v, %v", action.Payload["method"], err)
		}
	}
}
