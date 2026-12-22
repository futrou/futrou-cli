package deployer

import "futrou-cli/src/config"

// storageResource is how storages are planned: nothing but their own fields, in the region of the project.
var storageResource = resourceSpec{
	resource: "storage",
	path:     "/v2/storages",
	nameKey:  "name",
	items:    func(c *config.Config) interface{} { return c.Storages },
	regional: true,
}
