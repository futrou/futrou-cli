package deployer

import (
	"fmt"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"net/url"
)

// teardownOrder lists the resources removed by BuildTeardownPlan, dependents
// first: workloads before the storages and networks they use.
var teardownOrder = []string{"cron", "proxy", "statico", "serverlet", "storage", "network", "dns zone"}

// BuildTeardownPlan plans the deletion of every resource in the project
// selected by cfg, followed by the project itself.
func BuildTeardownPlan(client *apiclient.ApiClient, cfg *config.Config) (*Plan, error) {
	project, err := cfg.ResolveProject(client)
	if err != nil {
		return nil, err
	}
	plan := &Plan{}
	for _, resource := range teardownOrder {
		for _, spec := range resources {
			if spec.resource != resource {
				continue
			}
			var remote []map[string]interface{}
			status, err := client.RequestInto("GET", spec.path+"?projectId="+url.QueryEscape(project.Id), nil, &remote)
			if status == 404 && spec.resource == "statico" {
				continue // an API server without statico has none to delete
			}
			if err != nil {
				return nil, fmt.Errorf("listing %ss: %w", spec.resource, err)
			}
			if spec.resource == "serverlet" {
				remote = orderByNeeds(remote, true)
			}
			for _, item := range remote {
				plan.Actions = append(plan.Actions, Action{Type: Delete, Resource: spec.resource, Name: itemName(item, spec.nameKey), ID: stringValue(item["id"]), Path: spec.path})
			}
		}
	}
	plan.Actions = append(plan.Actions, Action{Type: Delete, Resource: "project", Name: project.Name, ID: project.Id, Path: "/v2/projects"})
	return plan, nil
}
