package deployer

import (
	"errors"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
)

// planProject compares the project of cfg with Cloud and returns what Cloud has for it
// (nil without a project). A project that does not exist yet is created with the deploy, and one the
// lock file knows under another name is renamed. finished is true when there is nothing more
// to plan: destroying a project that does not exist.
func planProject(client *apiclient.ApiClient, cfg *config.Config, destroy bool, workspace *planWorkspace, plan *Plan) (remoteConfig *config.Config, finished bool, err error) {
	if cfg.Project == "" {
		return nil, false, nil
	}
	remoteConfig = &config.Config{Workspace: cfg.Workspace, Project: cfg.Project}
	pullErr := remoteConfig.Pull(client, "")
	if pullErr == nil {
		return remoteConfig, false, nil
	}
	var missing *config.ProjectNotFoundError
	if !errors.As(pullErr, &missing) {
		return nil, false, pullError(cfg, pullErr)
	}
	if destroy {
		return nil, true, nil // nothing to destroy
	}
	// A project the lock file knows under another name was renamed in the
	// config: it is renamed, not created again with everything in it.
	renamed, err := cfg.FindLockedProject(client)
	if err != nil {
		return nil, false, err
	}
	if renamed != nil {
		remoteConfig = &config.Config{Workspace: cfg.Workspace, Project: cfg.Project}
		if err := remoteConfig.Pull(client, renamed.Id); err != nil {
			return nil, false, pullError(cfg, err)
		}
		plan.renamedProjectID = renamed.Id
		plan.Actions = append(plan.Actions, Action{Type: Update, Resource: "project", Name: cfg.Project, RemoteName: renamed.Name, ID: renamed.Id, Changes: map[string]interface{}{"name": cfg.Project}, Previous: map[string]interface{}{"name": renamed.Name}, Path: "/v2/projects"})
		return remoteConfig, false, nil
	}
	// A project that does not exist yet is created with the deploy.
	workspaceID, err := workspace.get()
	if err != nil {
		return nil, false, err
	}
	payload := map[string]interface{}{"name": cfg.Project}
	if workspaceID != "" {
		payload["workspaceId"] = workspaceID
	}
	plan.pending = &pendingProject{workspaceID: workspaceID}
	plan.Actions = append(plan.Actions, Action{Type: Create, Resource: "project", Name: cfg.Project, Payload: payload, Path: "/v2/projects"})
	return &config.Config{Workspace: cfg.Workspace, Project: cfg.Project}, false, nil
}
