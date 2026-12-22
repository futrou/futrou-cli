package deployer

import (
	"encoding/json"
	"errors"
	"fmt"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"futrou-cli/src/statico"
	"futrou-cli/src/utils"
	"os"
)

// staticoWebsiteKeys are the fields of a statico website; the rest of its config
// describes its next StaticoVersion and is not sent with the website.
var staticoWebsiteKeys = []string{"name", "workspaceId", "projectId", "regionId", "public"}

// staticoResource is how static websites are planned: the website is its own fields, its files are
// what planStatico adds to the action (a new version is uploaded after the website itself).
var staticoResource = resourceSpec{
	resource: "statico",
	path:     "/v2/staticos",
	nameKey:  "name",
	items:    func(c *config.Config) interface{} { return c.Staticos },
	regional: true,
	fields:   staticoWebsiteKeys,
	onCreate: func(p *resourcePlanner, item map[string]interface{}, _ interface{}, action *Action) error {
		return planStatico(p.client, p.cfg, p.workspace, p.plan.pending, p.plan.renamedProjectID, item, false, action)
	},
	onUpdate: func(p *resourcePlanner, item map[string]interface{}, _ interface{}, action *Action) error {
		return planStatico(p.client, p.cfg, p.workspace, p.plan.pending, p.plan.renamedProjectID, item, true, action)
	},
}

func onlyKeys(payload map[string]interface{}, keys []string) map[string]interface{} {
	out := make(map[string]interface{}, len(keys))
	for _, key := range keys {
		if value, ok := payload[key]; ok {
			out[key] = value
		}
	}
	return out
}

// Progress shows the uploads of a deploy; nil prints to the standard output (live
// on a terminal). A command that prints JSON sets statico.Silent().
var Progress statico.Progress

// planStatico adds what the website's files change to its action, using the
// same functions as `futrou statico upload`: statico.Check compares the
// selection with the served version (reading only what could be unchanged) and
// statico.Sync, run after the website itself was created or updated, uploads.
// Nothing is added when the served version already has these files and
// answers. A missing file or an include that matches nothing fails the plan,
// before the API is touched.
func planStatico(client *apiclient.ApiClient, cfg *config.Config, workspace *planWorkspace, pending *pendingProject, renamedProjectID string, item map[string]interface{}, exists bool, action *Action) error {
	var site config.StaticoConfig
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &site); err != nil {
		return fmt.Errorf("statico %q: %w", itemName(item, "name"), err)
	}
	answers, err := site.VersionOptions()
	if err != nil {
		return err
	}
	scope := statico.Scope{WorkspaceID: site.WorkspaceId, ProjectID: site.ProjectId}
	if scope.ProjectID == "" && renamedProjectID != "" {
		scope.ProjectID = renamedProjectID // the project is renamed by this deploy, so its new name is not found yet
	} else if scope.ProjectID == "" && cfg.Project != "" && pending == nil {
		project, err := cfg.ResolveProject(client)
		if err != nil {
			return err
		}
		scope.ProjectID = project.Id
	}
	if scope.WorkspaceID == "" {
		// The API refuses to list websites without a workspace.
		id, err := workspace.get()
		if err != nil {
			return err
		}
		scope.WorkspaceID = id
	}
	if !exists && action.Payload["projectId"] == nil && action.Payload["workspaceId"] == nil && scope.ProjectID != "" {
		action.Payload["projectId"] = scope.ProjectID // the API needs to know where to create it
	}

	client.SetAfterMutation(nil)
	var found *statico.Statico
	if exists {
		if st, err := statico.FindStatico(client, site.Name, scope); err == nil {
			found = st
		}
	}
	sel, base, opts := cfg.StaticoSelection(site), cfg.BaseDir(), statico.UploadOptions{VersionOptions: answers}
	diff, err := statico.Check(client, found, base, sel, opts)
	if err != nil {
		var include *statico.IncludeError
		if errors.As(err, &include) {
			return fmt.Errorf("statico %q: %w\n%s", site.Name, err, includeHelp(cfg, site, include))
		}
		return fmt.Errorf("statico %q: %w", site.Name, err)
	}
	if !diff.Changed() {
		return nil
	}
	// "key: value" lines, shown under the website like its other fields
	action.Details = append(action.Details, "include: "+diff.Include())
	if n := len(diff.Options.Redirects); n > 0 {
		action.Details = append(action.Details, fmt.Sprintf("redirects: %d", n))
	}
	for _, note := range diff.Notes() {
		action.Details = append(action.Details, "skipped: "+note)
	}
	for _, warning := range diff.Resolved.Warnings {
		action.Details = append(action.Details, "warning: "+warning)
	}
	action.after = func(client *apiclient.ApiClient) error {
		client.SetAfterMutation(nil)
		if pending != nil && scope.ProjectID == "" {
			scope.ProjectID = pending.id // the project was created by this deploy
		}
		st, err := statico.FindStatico(client, site.Name, scope)
		if err != nil {
			return fmt.Errorf("upload statico %q: %w", site.Name, err)
		}
		if Progress != nil {
			opts.Progress = Progress
		} else {
			opts.Progress = utils.NewTransferProgress(os.Stdout, utils.IsTerminal(os.Stdout))
		}
		result, err := statico.Sync(client, *st, base, sel, opts)
		if err != nil {
			return fmt.Errorf("upload statico %q: %w", site.Name, err)
		}
		fmt.Println(result.Message(site.Name))
		return nil
	}
	return nil
}
