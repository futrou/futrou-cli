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

// resolveWorkspaceID is the ID of the workspace a command works in: the one
// givenWorkspaceID knows, else the account's, for what cannot leave it to Cloud.
func resolveWorkspaceID(c *cli.Context) (string, error) {
	id, err := givenWorkspaceID(c)
	if err != nil || id != "" {
		return id, err
	}
	return defaultWorkspaceFromAccount(c)
}

// givenWorkspaceID is the ID of --workspace, else of the workspace of the
// futrou.json in the current directory, else of the default stored at login; a
// name is looked up. It is empty when none names one: a list or a create then
// sends none and Cloud uses the caller's own (staff list every workspace).
func givenWorkspaceID(c *cli.Context) (string, error) {
	name := c.String("workspace")
	if name == "" {
		if cfg, _, err := projectconfig.LoadConfig(".", ""); err == nil {
			name = cfg.Workspace
		}
	}
	if name == "" {
		if cfg, err := cliconfig.Load(); err == nil {
			name = cfg.DefaultWorkspaceFor(utils.NormalizeApiUrl(globalApiUrl(c)))
		}
	}
	if name == "" || utils.IsUuid(name) {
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

// listQuery is the query string of a listing: every project of the workspace
// (givenWorkspaceID), narrowed to one project only when --project names it. It
// never falls back to the project of futrou.json or to "default".
func listQuery(c *cli.Context) (string, error) {
	workspaceID, err := givenWorkspaceID(c)
	if err != nil {
		return "", err
	}
	values := url.Values{}
	if project := c.String("project"); project != "" {
		// a project's name is only unique within a workspace
		if workspaceID == "" && !utils.IsUuid(project) {
			if workspaceID, err = defaultWorkspaceFromAccount(c); err != nil {
				return "", err
			}
		}
		projectID, err := resolveProjectID(c, workspaceID)
		if err != nil {
			return "", err
		}
		values.Set("projectId", projectID)
	}
	if workspaceID != "" {
		values.Set("workspaceId", workspaceID)
	}
	return queryString(values), nil
}

// workspaceQuery is the query string for resources that belong to a workspace, not
// a project (servers, projects): only the workspace is selected.
func workspaceQuery(c *cli.Context) (string, error) {
	workspaceID, err := givenWorkspaceID(c)
	if err != nil {
		return "", err
	}
	values := url.Values{}
	if workspaceID != "" {
		values.Set("workspaceId", workspaceID)
	}
	return queryString(values), nil
}

// queryString is values as the end of a path: "?a=b", or nothing without any.
func queryString(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}
