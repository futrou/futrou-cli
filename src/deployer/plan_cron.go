package deployer

import "futrou-cli/src/config"

// cronResource is how crons are planned: nothing but their own fields, in the region of the project.
var cronResource = resourceSpec{
	resource: "cron",
	path:     "/v2/crons",
	nameKey:  "name",
	items:    func(c *config.Config) interface{} { return c.Crons },
	regional: true,
	// Cloud refuses a cron without a method
	onCreate: func(_ *resourcePlanner, _ map[string]interface{}, _ interface{}, action *Action) error {
		if method, _ := action.Payload["method"].(string); method == "" {
			action.Payload["method"] = "HEAD"
		}
		return nil
	},
}
