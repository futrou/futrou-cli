package deployer

import (
	"testing"

	"futrou-cli/src/config"
)

func TestStorageResourceIsPlanned(t *testing.T) {
	assertResourcePlanned(t, storageResource,
		func(c *config.Config) { c.Storages = []config.StorageConfig{{Name: "data", Size: 1}} },
		func(c *config.Config) { c.Storages[0].Size = 5 })
}

func TestStorageResourceIsRegional(t *testing.T) {
	if !storageResource.regional || storageResource.path != "/v2/storages" || storageResource.nameKey != "name" {
		t.Fatalf("spec = %+v", storageResource)
	}
}
