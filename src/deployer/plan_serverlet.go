package deployer

import "futrou-cli/src/config"

// serverletResource is how serverlets are planned. Their env and secrets are variables of the serverlet,
// not fields of it (variables.go), and what they need decides the order (needs.go).
var serverletResource = resourceSpec{
	resource: "serverlet",
	path:     "/v2/serverlets",
	nameKey:  "name",
	items:    func(c *config.Config) interface{} { return c.Serverlets },
	regional: true,
	prepare:  prepareServerlets,
	take:     takeServerletVariables,
	onCreate: func(p *resourcePlanner, item map[string]interface{}, taken interface{}, action *Action) error {
		if variables, _ := taken.(*serverletVariables); variables != nil {
			variables.planCreate(action)
		}
		return nil
	},
	onUpdate: func(p *resourcePlanner, item map[string]interface{}, taken interface{}, action *Action) error {
		if variables, _ := taken.(*serverletVariables); variables != nil {
			return variables.planUpdate(p.client, action)
		}
		return nil
	},
}

// prepareServerlets adds the variables of the project to every serverlet and orders them by what they need:
// what others wait for is created first and deleted last.
func prepareServerlets(p *resourcePlanner, desired []map[string]interface{}) ([]map[string]interface{}, error) {
	if err := applyProjectVariables(desired, p.cfg.Env, p.cfg.Secrets); err != nil {
		return nil, err
	}
	return orderByNeeds(desired, p.destroy), nil
}

// takeServerletVariables moves env and secrets out of the payload of a serverlet.
func takeServerletVariables(p *resourcePlanner, name string, payload map[string]interface{}) (interface{}, error) {
	return takeVariables(payload, name, p.remoteConfig, p.plan.pending)
}
