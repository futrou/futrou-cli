package deployer

import "futrou-cli/src/config"

// proxyResource is how proxys are planned: nothing but their own fields, in the region of the project.
var proxyResource = resourceSpec{
	resource: "proxy",
	path:     "/v2/proxies",
	nameKey:  "domain",
	items:    func(c *config.Config) interface{} { return c.Proxies },
	regional: true,
	equivalent: func(field string, declared, stored interface{}) bool {
		return field == "target" && proxyTargetsMatch(declared, stored)
	},
}

// proxyTargetsMatch is true when Cloud stores the serverlet a proxy points to by its internal name
// ("serverlet-web") and the config names it as the serverlet is called ("web").
func proxyTargetsMatch(declared, stored interface{}) bool {
	name, ok := declared.(string)
	return ok && name != "" && stored == "serverlet-"+name
}
