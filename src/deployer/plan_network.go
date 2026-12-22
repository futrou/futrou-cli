package deployer

import "futrou-cli/src/config"

// networkResource is how networks are planned: nothing but their own fields, in the region of the project.
var networkResource = resourceSpec{
	resource: "network",
	path:     "/v2/networks",
	nameKey:  "name",
	items:    func(c *config.Config) interface{} { return c.Networks },
	regional: true,
}
