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
