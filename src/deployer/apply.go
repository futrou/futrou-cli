package deployer

import (
	"fmt"
	"futrou-cli/src/apiclient"
	"strings"
)

// Apply executes every action in order.
// Reporter is told while a plan is applied: Start when an action begins, and
// Done once its API call is made, before the files of a website are uploaded.
type Reporter interface {
	Start(action Action)
	Done(action Action)
}

// Report receives the progress of Apply; nil reports nothing.
var Report Reporter

func Apply(client *apiclient.ApiClient, plan *Plan) error {
	for _, action := range plan.Actions {
		if Report != nil {
			Report.Start(action)
		}
		// a website whose files changed but not its settings has nothing to send to the API itself
		if action.Type == Update && len(action.Changes) == 0 && action.after != nil {
			if Report != nil {
				Report.Done(action)
			}
			if err := action.after(client); err != nil {
				return err
			}
			continue
		}
		var body interface{}
		path := action.Path
		method := "POST"
		switch action.Type {
		case Create:
			if plan.pending != nil && action.Resource != "project" && plan.pending.id != "" {
				// the project was created by this deploy, so its ID is known only now
				if _, ok := action.Payload["projectId"]; !ok {
					action.Payload["projectId"] = plan.pending.id
				}
				if _, ok := action.Payload["workspaceId"]; !ok && plan.pending.workspaceID != "" {
					action.Payload["workspaceId"] = plan.pending.workspaceID
				}
			}
			body = apiBody(action.Payload)
		case Update:
			if action.ID == "" {
				var err error
				action.ID, err = resolveActionID(client, action)
				if err != nil {
					return err
				}
			}
			method, body, path = "PATCH", apiBody(action.Changes), action.Path+"/"+action.ID
		case Delete:
			if action.ID == "" {
				var err error
				action.ID, err = resolveActionID(client, action)
				if err != nil {
					return err
				}
			}
			method, body, path = "DELETE", map[string]interface{}{}, action.Path+"/"+action.ID
		}
		var result interface{}
		status, err := client.RequestInto(method, path, body, &result)
		if err != nil {
			return fmt.Errorf("%s %s %q: %w", action.Type, action.Resource, action.Name, err)
		}
		if status >= 400 {
			return fmt.Errorf("%s %s %q failed with status %d", action.Type, action.Resource, action.Name, status)
		}
		if plan.pending != nil && action.Type == Create && action.Resource == "project" {
			created, _ := result.(map[string]interface{})
			if plan.pending.id = stringValue(created["id"]); plan.pending.id == "" {
				return fmt.Errorf("create project %q: the API returned no ID", action.Name)
			}
			if id := stringValue(created["workspaceId"]); id != "" {
				plan.pending.workspaceID = id
			}
		}
		if Report != nil {
			Report.Done(action)
		}
		if action.after != nil {
			if err := action.after(client); err != nil {
				return err
			}
		}
	}
	return nil
}

func resolveActionID(client *apiclient.ApiClient, action Action) (string, error) {
	var resources []map[string]interface{}
	if _, err := client.RequestInto("GET", action.Path+action.Query, nil, &resources); err != nil {
		return "", fmt.Errorf("resolving %s %q: %w", action.Resource, action.Name, err)
	}
	name := action.Name
	if action.RemoteName != "" {
		name = action.RemoteName
	}
	if action.Resource == "dns record" {
		parts := strings.SplitN(name, " / ", 2)
		if len(parts) == 2 {
			name = parts[1]
		}
	}
	for _, resource := range resources {
		if action.Resource == "dns record" {
			fields := strings.Fields(name)
			if len(fields) >= 2 && itemName(resource, "name") == fields[0] && stringValue(resource["type"]) == fields[len(fields)-1] {
				return stringValue(resource["id"]), nil
			}
		} else if itemName(resource, "domain") == name || itemName(resource, "name") == name {
			return stringValue(resource["id"]), nil
		}
	}
	return "", fmt.Errorf("%s %q not found", action.Resource, action.Name)
}
