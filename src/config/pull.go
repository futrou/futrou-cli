package config

import (
	"encoding/json"
	"fmt"
	"futrou-cli/src/api"
	"futrou-cli/src/constants"
	"net/url"
)

// APIRequester is the API capability required to pull a cloud project.
type APIRequester interface {
	RequestInto(method, path string, body interface{}, value interface{}) (int, error)
}

// Pull fills this config from the current cloud representation of selector.
// An empty selector uses cfg.Project.
func (cfg *Config) Pull(client APIRequester, selector string) error {
	if cfg == nil {
		return fmt.Errorf("config is required")
	}
	if selector == "" {
		selector = cfg.Project
	}
	if selector == "" {
		return fmt.Errorf("project name or ID is required")
	}
	workspaceID, err := resolveCloudWorkspaceID(client, cfg.Workspace)
	if err != nil {
		return err
	}
	project, err := findCloudProject(client, selector, workspaceID)
	if err != nil {
		return err
	}
	workspace, err := pullWorkspaceName(client, project)
	if err != nil {
		return err
	}
	q := "?projectId=" + url.QueryEscape(project.Id)
	networks, err := pullCollection(client, "/v2/networks"+q)
	if err != nil {
		return err
	}
	serverlets, err := pullCollection(client, "/v2/serverlets"+q)
	if err != nil {
		return err
	}
	dns, err := pullDNS(client, q)
	if err != nil {
		return err
	}
	proxies, err := pullCollection(client, "/v2/proxies"+q)
	if err != nil {
		return err
	}
	storages, err := pullCollection(client, "/v2/storages"+q)
	if err != nil {
		return err
	}
	crons, err := pullCollection(client, "/v2/crons"+q)
	if err != nil {
		return err
	}
	staticos, err := pullOptionalCollection(client, "/v2/staticos"+q)
	if err != nil {
		return err
	}
	nameNetworks(serverlets, networks)
	pathMounts(serverlets)
	locks := resourceLocks(project, workspace, networks, serverlets, dns, proxies, storages, crons)
	for _, item := range staticos {
		if id, _ := item["id"].(string); id != "" && stringValue(item["name"]) != "" {
			locks["statico."+stringValue(item["name"])] = LockHash(id)
		}
	}
	data, _ := json.Marshal(map[string]interface{}{"$schema": constants.ProjectConfigSchemaURL, "workspace": workspace, "project": project.Name, "networks": portableItems(networks), "serverlets": portableItems(serverlets), "dns": portableItems(dns), "proxies": portableItems(proxies), "storages": portableItems(storages), "crons": portableItems(crons), "statico": staticoWebsites(staticos), "locks": locks})
	// JSON unmarshalling merges maps into an existing struct. Clear it first so
	// locks and resources are a complete snapshot, never a partial merge.
	region, install, build, commands := cfg.Region, cfg.InstallCommand, cfg.BuildCommand, cfg.Commands
	env, secrets := cfg.Env, cfg.Secrets
	*cfg = Config{}
	cfg.Region, cfg.InstallCommand, cfg.BuildCommand, cfg.Commands = region, install, build, commands
	cfg.Env, cfg.Secrets = env, secrets
	if err := json.Unmarshal(data, cfg); err != nil {
		return fmt.Errorf("reading pulled configuration: %w", err)
	}
	cfg.pulledWorkspaceID, cfg.pulledProjectID = project.WorkspaceId, project.Id
	if cfg.pulledWorkspaceID == "" {
		cfg.pulledWorkspaceID = workspaceID
	}
	if cfg.Project == "" {
		cfg.Project = project.Id
	}
	return cfg.Validate()
}

// nameNetworks replaces the network IDs in the "networks" of every serverlet
// with the network's name: the API stores IDs, the config (and a deploy that
// compares against it) uses names. An ID of no pulled network stays.
func nameNetworks(serverlets, networks []map[string]interface{}) {
	names := map[string]string{}
	for _, network := range networks {
		if id, name := stringValue(network["id"]), stringValue(network["name"]); id != "" && name != "" {
			names[id] = name
		}
	}
	for _, serverlet := range serverlets {
		list, ok := serverlet["networks"].([]interface{})
		if !ok {
			continue
		}
		named := make([]interface{}, len(list))
		for i, entry := range list {
			named[i] = entry
			if name, ok := names[stringValue(entry)]; ok {
				named[i] = name
			}
		}
		serverlet["networks"] = named
	}
}

// pathMounts turns the mounts of every serverlet from the API's storage ID ->
// path into the config's path -> storage.
func pathMounts(serverlets []map[string]interface{}) {
	for _, serverlet := range serverlets {
		mounts, ok := serverlet["mounts"].(map[string]interface{})
		if !ok {
			continue
		}
		inverted := make(map[string]interface{}, len(mounts))
		for storage, path := range mounts {
			inverted[stringValue(path)] = storage
		}
		serverlet["mounts"] = inverted
	}
}

func stringValue(value interface{}) string { result, _ := value.(string); return result }

func resolveCloudWorkspaceID(client APIRequester, workspace string) (string, error) {
	if workspace == "" {
		return "", fmt.Errorf("workspace name or ID is required to pull a project")
	}
	if looksLikeResourceID(workspace) {
		return workspace, nil
	}
	var workspaces []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/workspaces", nil, &workspaces); err != nil {
		return "", fmt.Errorf("listing workspaces: %w", err)
	}
	var names []string
	for _, item := range workspaces {
		if name, _ := item["name"].(string); name != "" {
			names = append(names, name)
		}
		if item["name"] == workspace {
			if id, _ := item["id"].(string); id != "" {
				return id, nil
			}
		}
	}
	return "", &WorkspaceNotFoundError{Name: workspace, Available: names}
}

func looksLikeResourceID(value string) bool {
	return len(value) == 36 && value[8] == '-' && value[13] == '-' && value[18] == '-' && value[23] == '-'
}

func pullWorkspaceName(client APIRequester, project *api.Project) (string, error) {
	if project.Workspace != nil && project.Workspace.Name != "" {
		return project.Workspace.Name, nil
	}
	if project.WorkspaceId == "" {
		return "", nil
	}
	var workspace map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/workspaces/"+url.PathEscape(project.WorkspaceId), nil, &workspace); err != nil {
		return "", fmt.Errorf("fetching workspace: %w", err)
	}
	name, _ := workspace["name"].(string)
	if name == "" {
		return "", fmt.Errorf("workspace %q has no name", project.WorkspaceId)
	}
	return name, nil
}

// ResolveWorkspaceID is the ID of the workspace cfg.Workspace names (a name or an ID).
func (cfg *Config) ResolveWorkspaceID(client APIRequester) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("workspace name or ID is required")
	}
	return resolveCloudWorkspaceID(client, cfg.Workspace)
}

// ResolveProject finds the cloud project selected by cfg.Project in the
// workspace selected by cfg.Workspace.
func (cfg *Config) ResolveProject(client APIRequester) (*api.Project, error) {
	if cfg == nil || cfg.Project == "" {
		return nil, fmt.Errorf("project name or ID is required")
	}
	workspaceID, err := resolveCloudWorkspaceID(client, cfg.Workspace)
	if err != nil {
		return nil, err
	}
	return findCloudProject(client, cfg.Project, workspaceID)
}

func findCloudProject(client APIRequester, selector, workspaceID string) (*api.Project, error) {
	var projects []api.Project
	path := "/v2/projects"
	if workspaceID != "" {
		path += "?workspaceId=" + url.QueryEscape(workspaceID)
	}
	if _, err := client.RequestInto("GET", path, nil, &projects); err != nil {
		return nil, fmt.Errorf("listing projects: %w", err)
	}
	for i := range projects {
		if projects[i].Id == selector || projects[i].Name == selector {
			return &projects[i], nil
		}
	}
	return nil, &ProjectNotFoundError{Selector: selector}
}

// WorkspaceNotFoundError means the account has no workspace of that name; Available are the ones it has.
type WorkspaceNotFoundError struct {
	Name      string
	Available []string
}

func (e *WorkspaceNotFoundError) Error() string { return fmt.Sprintf("workspace %q not found", e.Name) }

// ProjectNotFoundError means the cloud has no project of that name or ID. A
// deploy creates the project then, instead of failing.
type ProjectNotFoundError struct{ Selector string }

func (e *ProjectNotFoundError) Error() string { return fmt.Sprintf("project %q not found", e.Selector) }

func pullCollection(client APIRequester, path string) ([]map[string]interface{}, error) {
	var items []map[string]interface{}
	if _, err := client.RequestInto("GET", path, nil, &items); err != nil {
		return nil, fmt.Errorf("fetching %s: %w", path, err)
	}
	return items, nil
}

// pullOptionalCollection is pullCollection for a resource older API servers do
// not have: a 404 means none.
func pullOptionalCollection(client APIRequester, path string) ([]map[string]interface{}, error) {
	var items []map[string]interface{}
	status, err := client.RequestInto("GET", path, nil, &items)
	if status == 404 {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", path, err)
	}
	return items, nil
}

func pullDNS(client APIRequester, query string) ([]map[string]interface{}, error) {
	var zones []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/dns"+query, nil, &zones); err != nil {
		return nil, fmt.Errorf("fetching /v2/dns: %w", err)
	}
	for _, zone := range zones {
		if id, _ := zone["id"].(string); id != "" {
			var records []map[string]interface{}
			if _, err := client.RequestInto("GET", "/v2/dns/"+url.PathEscape(id)+"/records", nil, &records); err != nil {
				return nil, err
			}
			zone["records"] = records
		}
	}
	return zones, nil
}

// staticoWebsites keeps what a pulled website declares: its name, region and
// visibility. Limits, the storage and the served version are the cloud's own.
func staticoWebsites(items []map[string]interface{}) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		site := map[string]interface{}{}
		for _, key := range []string{"name", "regionId", "public"} {
			if value, ok := item[key]; ok && value != nil {
				site[key] = value
			}
		}
		out = append(out, site)
	}
	return out
}

func portableItems(items []map[string]interface{}) []map[string]interface{} {
	for _, item := range items {
		delete(item, "id")
		delete(item, "createdAt")
		delete(item, "updatedAt")
		delete(item, "startedAt")
		delete(item, "instances")
		delete(item, "state")
		delete(item, "status")
		delete(item, "projectId")
		delete(item, "dnsId")
		delete(item, "workspaceId")
		delete(item, "recordId")
		// relations the API expands next to their IDs (cronPlan next to
		// cronPlanId, ...): the config keeps the ID, and the expanded copy
		// would not belong in a config file
		for _, relation := range expandedRelations {
			delete(item, relation)
		}
		if records, ok := item["records"].([]map[string]interface{}); ok {
			portableItems(records)
		}
	}
	return items
}
