package deployer

import (
	"testing"

	"futrou-cli/src/config"
)

func TestNetworkResourceIsPlanned(t *testing.T) {
	assertResourcePlanned(t, networkResource,
		func(c *config.Config) { c.Networks = []config.NetworkConfig{{Name: "backend", Ipv4: "10.0.0.0/24"}} },
		func(c *config.Config) { c.Networks[0].Ipv4 = "10.1.0.0/24" })
}

func TestNetworkResourceIsRegional(t *testing.T) {
	if !networkResource.regional || networkResource.path != "/v2/networks" || networkResource.nameKey != "name" {
		t.Fatalf("spec = %+v", networkResource)
	}
}
