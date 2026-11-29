package commands

import (
	"fmt"
	"net/url"

	"futrou-cli/src/cliconfig"
	projectconfig "futrou-cli/src/config"
	"futrou-cli/src/utils"

	"github.com/urfave/cli/v2"
)

// firstSet is the value of the first of the string flags that is set: the
// current name of a flag, then its older, hidden spellings.
func firstSet(c *cli.Context, names ...string) string {
	for _, name := range names {
		if v := c.String(name); v != "" {
			return v
		}
	}
	return ""
}

// workspaceFlag and projectFlag are shared by every command that needs to
// resolve a workspace (and, where relevant, a project within it).
var workspaceFlag = &cli.StringFlag{Name: "workspace", Aliases: []string{"w"}, Usage: "Workspace name or ID (default: the current one)"}
var projectFlag = &cli.StringFlag{Name: "project", Aliases: []string{"p"}, Usage: "Project name or ID (default: all when listing, \"default\" when creating)"}

// resolveWorkspaceID resolves --workspace to a workspace ID. A UUID is used
// directly; a name is looked up. If the flag is empty, it falls back to the
// workspace declared in the project's futrou.json (if one exists in the
// current directory), then to the default workspace stored at login.
func resolveWorkspaceID(c *cli.Context) (string, error) {
	name := c.String("workspace")
	if name == "" {
		if cfg, _, err := projectconfig.LoadConfig(".", ""); err == nil {
			name = cfg.Workspace
		}
	}
	if name == "" {
		apiUrl := utils.NormalizeApiUrl(globalApiUrl(c))
		if cfg, err := cliconfig.Load(); err == nil {
			name = cfg.DefaultWorkspaceFor(apiUrl)
		}
		if name == "" {
			return defaultWorkspaceFromAccount(c)
		}
	}
	if utils.IsUuid(name) {
		return name, nil
	}

	client, err := requireAuth(c)
	if err != nil {
		return "", err
	}

	path := "/v2/workspaces?" + url.Values{"name": {name}}.Encode()
	var workspaces []map[string]interface{}
	_, err = client.RequestInto("GET", path, nil, &workspaces)
	if err != nil {
		return "", err
	}
	if len(workspaces) == 0 {
		return "", fmt.Errorf("no workspace named %q found", name)
	}

	id, _ := workspaces[0]["id"].(string)
	if id == "" {
		return "", fmt.Errorf("workspace response missing id")
	}
	return id, nil
}

// resolveProjectID resolves --project (within the given workspace) to a
// project ID. A UUID is used directly; a name is looked up via an exact
// match. If the flag is empty, it falls back to the project declared in the
// current directory's futrou.json, then to a project named "default".
func resolveProjectID(c *cli.Context, workspaceID string) (string, error) {
	name := c.String("project")
	if name == "" {
		if cfg, _, err := projectconfig.LoadConfig(".", ""); err == nil {
			name = cfg.Project
		}
	}
	if name == "" {
		name = "default"
	}
	if utils.IsUuid(name) {
		return name, nil
	}

	client, err := requireAuth(c)
	if err != nil {
		return "", err
	}

	path := "/v2/workspaces/" + workspaceID + "/projects?" + url.Values{"name": {name}}.Encode()
	var projects []map[string]interface{}
	_, err = client.RequestInto("GET", path, nil, &projects)
	if err != nil {
		return "", err
	}
	if len(projects) == 0 {
		return "", fmt.Errorf("no project named %q found in this workspace", name)
	}

	id, _ := projects[0]["id"].(string)
	if id == "" {
		return "", fmt.Errorf("project response missing id")
	}
	return id, nil
}

// defaultWorkspaceFromAccount is the workspace to use when nothing names one and
// no default is stored (a login from before defaults, or an API token): the
// oldest workspace of the account, else the one the token belongs to. It is
// remembered as the default for the next command.
func defaultWorkspaceFromAccount(c *cli.Context) (string, error) {
	client, err := requireAuth(c)
	if err != nil {
		return "", err
	}
	cfg, err := cliconfig.Load()
	if err != nil {
		return "", err
	}
	apiUrl := utils.NormalizeApiUrl(globalApiUrl(c))
	id, err := cfg.EnsureDefaultWorkspace(apiUrl, client.ApiToken())
	if id == "" {
		if err != nil {
			return "", fmt.Errorf("no workspace specified and none could be found (%w) — pass --workspace or add \"workspace\" to futrou.json", err)
		}
		return "", fmt.Errorf("no workspace specified — pass --workspace, add \"workspace\" to futrou.json, or run 'futrou login'")
	}
	if globalApiToken(c) == "" { // a login's default is kept; a token given for one command is not
		_ = cliconfig.Save(cfg)
	}
	return id, nil
}

// projectQuery is the query string that limits a listing to the project selected by
// --workspace/--project, else futrou.json, else the login's default workspace and
// its "default" project.
func projectQuery(c *cli.Context) (string, error) {
	workspaceID, projectID, err := resolveScope(c)
	if err != nil {
		return "", err
	}
	return "?" + url.Values{"workspaceId": {workspaceID}, "projectId": {projectID}}.Encode(), nil
}

// listQuery is the query string of a listing: every project of the workspace
// (--workspace, else futrou.json, else the login's default workspace), narrowed
// to one project only when --project names it. Unlike projectQuery it never falls
// back to the project of futrou.json or to "default".
func listQuery(c *cli.Context) (string, error) {
	workspaceID, err := resolveWorkspaceID(c)
	if err != nil {
		return "", err
	}
	values := url.Values{"workspaceId": {workspaceID}}
	if c.String("project") != "" {
		projectID, err := resolveProjectID(c, workspaceID)
		if err != nil {
			return "", err
		}
		values.Set("projectId", projectID)
	}
	return "?" + values.Encode(), nil
}

// workspaceQuery is projectQuery for resources that belong to a workspace, not a
// project (servers, projects): only the workspace is selected.
func workspaceQuery(c *cli.Context) (string, error) {
	workspaceID, err := resolveWorkspaceID(c)
	if err != nil {
		return "", err
	}
	return "?" + url.Values{"workspaceId": {workspaceID}}.Encode(), nil
}

// resolveScope is the workspace and project a project-scoped command works in:
// --workspace/--project, else futrou.json, else the login's default workspace and
// its "default" project.
func resolveScope(c *cli.Context) (workspaceID, projectID string, err error) {
	if workspaceID, err = resolveWorkspaceID(c); err != nil {
		return "", "", err
	}
	if projectID, err = resolveProjectID(c, workspaceID); err != nil {
		return "", "", err
	}
	return workspaceID, projectID, nil
}
