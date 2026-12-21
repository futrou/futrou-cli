// Package deployer plans and applies declarative Futrou project resources.
package deployer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/cliconfig"
	"futrou-cli/src/config"
	"futrou-cli/src/statico"
)

type ActionType string

const (
	Create ActionType = "create"
	Update ActionType = "update"
	Delete ActionType = "delete"
)

// Action is one API operation in a deploy plan.
type Action struct {
	Type       ActionType             `json:"type"`
	Resource   string                 `json:"resource"`
	Name       string                 `json:"name"`
	RemoteName string                 `json:"-"`
	ID         string                 `json:"id,omitempty"`
	Payload    map[string]interface{} `json:"payload,omitempty"`
	Changes    map[string]interface{} `json:"changes,omitempty"`
	Previous   map[string]interface{} `json:"previous,omitempty"`
	Path       string                 `json:"-"`
	// Query narrows the listing that finds the ID of an existing resource.
	Query string `json:"-"`
	// Details are extra lines the plan shows below the action.
	Details []string `json:"details,omitempty"`
	// after runs once the action was applied (a statico website uploads its files).
	after func(client *apiclient.ApiClient) error
}

type Plan struct {
	Actions []Action `json:"actions"`
	// pending is the project the plan creates; Apply fills its ID once it exists.
	pending *pendingProject
	// renamedProjectID is the ID of the project that this plan renames: it is
	// not found by the new name yet.
	renamedProjectID string
	// Workspace and Project are the names of the workspace and project the plan
	// is for, to show instead of their IDs. Empty when not known.
	Workspace string `json:"-"`
	Project   string `json:"-"`
}

// pendingProject is a project that does not exist yet. The resources created
// with it need its ID, which the API only gives out when the project is created.
type pendingProject struct {
	id          string
	workspaceID string
}

type resourceSpec struct {
	resource string
	path     string
	nameKey  string
	items    func(*config.Config) interface{}
	// regional resources take a regionId, defaulted from the project's region.
	regional bool
}

var resources = []resourceSpec{
	{"network", "/v2/networks", "name", func(c *config.Config) interface{} { return c.Networks }, true},
	{"serverlet", "/v2/serverlets", "name", func(c *config.Config) interface{} { return c.Serverlets }, true},
	{"dns zone", "/v2/dns", "domain", func(c *config.Config) interface{} { return c.DNS }, false},
	{"proxy", "/v2/proxies", "domain", func(c *config.Config) interface{} { return c.Proxies }, true},
	{"storage", "/v2/storages", "name", func(c *config.Config) interface{} { return c.Storages }, true},
	{"cron", "/v2/crons", "name", func(c *config.Config) interface{} { return c.Crons }, true},
	{"statico", "/v2/staticos", "name", func(c *config.Config) interface{} { return c.Staticos }, true},
}

// planWorkspace is the workspace statico websites are listed in: the one of the
// config, else the default chosen at login. It is resolved once per plan.
type planWorkspace struct {
	client *apiclient.ApiClient
	cfg    *config.Config
	id     string
	done   bool
}

// get returns the workspace ID, or "" when there is none.
func (w *planWorkspace) get() (string, error) {
	if w.done {
		return w.id, nil
	}
	if w.cfg.Workspace != "" {
		id, err := w.cfg.ResolveWorkspaceID(w.client)
		if err != nil {
			return "", err
		}
		w.id = id
	} else if stored, err := cliconfig.Load(); err == nil {
		w.id = stored.DefaultWorkspaceFor(w.client.ApiUrl())
	}
	w.done = true
	return w.id, nil
}

// listWorkspaceResources lists a resource across a workspace: workspaceID, or
// the plan's workspace when it is empty. The API refuses a list that names
// neither a project nor a workspace.
func listWorkspaceResources(client *apiclient.ApiClient, path, workspaceID string, workspace *planWorkspace) ([]map[string]interface{}, error) {
	if workspaceID == "" {
		var err error
		if workspaceID, err = workspace.get(); err != nil {
			return nil, err
		}
	}
	if workspaceID != "" {
		path += "?workspaceId=" + url.QueryEscape(workspaceID)
	}
	var items []map[string]interface{}
	_, err := client.RequestInto("GET", path, nil, &items)
	return items, err
}

// inProject leaves out what belongs to another project or to none, so that a
// deploy never changes or deletes a resource outside its project because of its
// name. An item that does not say which project it is in stays.
func inProject(items []map[string]interface{}, projectID string) []map[string]interface{} {
	result := []map[string]interface{}{}
	for _, item := range items {
		if owner, reported := item["projectId"]; !reported || projectID == "" || owner == projectID {
			result = append(result, item)
		}
	}
	return result
}

// addScope puts the workspace and project of the pulled cloud project in the
// payload of a new resource (the API refuses a create without them); an ID the
// config already set stays.
func addScope(payload map[string]interface{}, pulled *config.Config) {
	workspaceID, projectID := pulled.Scope()
	if _, ok := payload["workspaceId"]; !ok && workspaceID != "" {
		payload["workspaceId"] = workspaceID
	}
	if _, ok := payload["projectId"]; !ok && projectID != "" {
		payload["projectId"] = projectID
	}
}

// BuildPlan compares every resource declared in cfg with the API. destroy
// plans deletion of only the resources declared in cfg; it never prunes
// unrelated remote infrastructure.
func BuildPlan(client *apiclient.ApiClient, cfg *config.Config, destroy bool) (*Plan, error) {
	workspace := &planWorkspace{client: client, cfg: cfg}
	var remoteConfig *config.Config
	plan := &Plan{Workspace: cfg.Workspace, Project: cfg.Project}
	if cfg.Project != "" {
		remoteConfig = &config.Config{Workspace: cfg.Workspace, Project: cfg.Project}
		if err := remoteConfig.Pull(client, ""); err != nil {
			var missing *config.ProjectNotFoundError
			if !errors.As(err, &missing) {
				return nil, pullError(cfg, err)
			}
			if destroy {
				return plan, nil // nothing to destroy
			}
			// A project the lock file knows under another name was renamed in the
			// config: it is renamed, not created again with everything in it.
			if renamed, err := cfg.FindLockedProject(client); err != nil {
				return nil, err
			} else if renamed != nil {
				remoteConfig = &config.Config{Workspace: cfg.Workspace, Project: cfg.Project}
				if err := remoteConfig.Pull(client, renamed.Id); err != nil {
					return nil, pullError(cfg, err)
				}
				plan.renamedProjectID = renamed.Id
				plan.Actions = append(plan.Actions, Action{Type: Update, Resource: "project", Name: cfg.Project, RemoteName: renamed.Name, ID: renamed.Id, Changes: map[string]interface{}{"name": cfg.Project}, Previous: map[string]interface{}{"name": renamed.Name}, Path: "/v2/projects"})
				return buildResourcePlan(client, cfg, destroy, workspace, remoteConfig, plan)
			}
			// A project that does not exist yet is created with the deploy.
			workspaceID, err := workspace.get()
			if err != nil {
				return nil, err
			}
			payload := map[string]interface{}{"name": cfg.Project}
			if workspaceID != "" {
				payload["workspaceId"] = workspaceID
			}
			plan.pending = &pendingProject{workspaceID: workspaceID}
			plan.Actions = append(plan.Actions, Action{Type: Create, Resource: "project", Name: cfg.Project, Payload: payload, Path: "/v2/projects"})
			remoteConfig = &config.Config{Workspace: cfg.Workspace, Project: cfg.Project}
		}
	}
	return buildResourcePlan(client, cfg, destroy, workspace, remoteConfig, plan)
}

// buildResourcePlan adds to plan the changes of the resources of cfg, compared
// with those of the project that remoteConfig pulled (nil without a project).
func buildResourcePlan(client *apiclient.ApiClient, cfg *config.Config, destroy bool, workspace *planWorkspace, remoteConfig *config.Config, plan *Plan) (*Plan, error) {
	if plan.Workspace == "" && remoteConfig != nil {
		plan.Workspace = remoteConfig.Workspace // the name the pulled project came with
	}
	regionID := ""
	if cfg.Region != "" {
		var err error
		if regionID, err = ResolveRegionID(client, cfg.Region); err != nil {
			return nil, err
		}
	}
	planner := &resourcePlanner{client: client, cfg: cfg, destroy: destroy, workspace: workspace, remoteConfig: remoteConfig, plan: plan}
	for _, spec := range resources {
		if err := planner.planResource(spec, regionID); err != nil {
			return nil, err
		}
	}
	if err := planner.addStaticoQueries(); err != nil {
		return nil, err
	}
	return plan, nil
}

// resourcePlanner adds the actions of one plan, a resource type at a time.
type resourcePlanner struct {
	client       *apiclient.ApiClient
	cfg          *config.Config
	destroy      bool
	workspace    *planWorkspace
	remoteConfig *config.Config // what Cloud has for the project; nil when it is not known
	plan         *Plan
}

// planResource compares the declared resources of one type with the remote ones.
func (p *resourcePlanner) planResource(spec resourceSpec, regionID string) error {
	desired, err := p.desiredItems(spec, regionID)
	if err != nil {
		return err
	}
	if p.remoteConfig == nil && len(desired) == 0 {
		return nil
	}
	remote, err := p.remoteItems(spec, desired)
	if err != nil {
		return err
	}
	usedRemote := map[string]bool{}
	for _, item := range desired {
		if err := p.planItem(spec, item, remote, usedRemote); err != nil {
			return err
		}
	}
	if !p.destroy {
		p.deleteUndeclared(spec, desired, remote, usedRemote)
	}
	return nil
}

// desiredItems are the resources of the config for spec, with the project's region
// and variables applied, in the order they are created (deleted: reversed).
func (p *resourcePlanner) desiredItems(spec resourceSpec, regionID string) ([]map[string]interface{}, error) {
	desired, err := itemsAsMaps(spec.items(p.cfg))
	if err != nil {
		return nil, fmt.Errorf("reading %s config: %w", spec.resource, err)
	}
	if spec.regional && regionID != "" {
		applyRegion(desired, regionID)
	}
	if spec.resource == "serverlet" {
		if err := applyProjectVariables(desired, p.cfg.Env, p.cfg.Secrets); err != nil {
			return nil, err
		}
		// Create what others wait for first; delete it last.
		desired = orderByNeeds(desired, p.destroy)
	}
	return desired, nil
}

// remoteItems are the resources Cloud has for spec.
func (p *resourcePlanner) remoteItems(spec resourceSpec, desired []map[string]interface{}) ([]map[string]interface{}, error) {
	if p.plan.pending != nil {
		return nil, nil // a new project has nothing yet
	}
	if p.remoteConfig == nil {
		remote, err := listWorkspaceResources(p.client, spec.path, "", p.workspace)
		if err != nil {
			return nil, fmt.Errorf("listing %ss: %w", spec.resource, err)
		}
		return remote, nil
	}
	remote, err := itemsAsMaps(spec.items(p.remoteConfig))
	if err != nil {
		return nil, fmt.Errorf("reading cloud %s config: %w", spec.resource, err)
	}
	// Some resource endpoints do not consistently honor projectId. Fall
	// back to the workspace's list so existing named resources are not
	// mistaken for creates.
	if len(remote) == 0 && len(desired) > 0 {
		workspaceID, projectID := p.remoteConfig.Scope()
		unscoped, err := listWorkspaceResources(p.client, spec.path, workspaceID, p.workspace)
		if err != nil {
			return nil, fmt.Errorf("listing %ss: %w", spec.resource, err)
		}
		remote = matchingResources(inProject(unscoped, projectID), desired, spec.nameKey)
	}
	return remote, nil
}

// planItem adds the action a declared resource needs: a delete when destroying,
// else a create, an update, or nothing when it already is as declared.
func (p *resourcePlanner) planItem(spec resourceSpec, item map[string]interface{}, remote []map[string]interface{}, usedRemote map[string]bool) error {
	name := itemName(item, spec.nameKey)
	match := findRemote(remote, item, spec.nameKey)
	if match == nil && p.remoteConfig != nil {
		match = findLockedRemote(remote, usedRemote, p.cfg.Locks, p.remoteConfig.Locks, lockGroup(spec.resource))
	}
	if match != nil {
		usedRemote[stringValue(match["id"])+itemName(match, spec.nameKey)] = true
	}
	if p.destroy {
		if match != nil {
			p.plan.Actions = append(p.plan.Actions, Action{Type: Delete, Resource: spec.resource, Name: name, ID: stringValue(match["id"]), Path: spec.path})
		}
		return nil
	}
	payload := writablePayload(item)
	var variables *serverletVariables
	if spec.resource == "serverlet" {
		// env and secrets are variables of the serverlet, not fields of it
		var err error
		if variables, err = takeVariables(payload, name, p.remoteConfig, p.plan.pending); err != nil {
			return err
		}
	}
	if match == nil && p.remoteConfig != nil && p.plan.pending == nil {
		addScope(payload, p.remoteConfig)
	}
	if spec.resource == "statico" {
		payload = onlyKeys(payload, staticoWebsiteKeys)
	}
	if match == nil {
		return p.planCreate(spec, item, name, payload, variables)
	}
	return p.planUpdate(spec, item, name, payload, match, variables)
}

func (p *resourcePlanner) planCreate(spec resourceSpec, item map[string]interface{}, name string, payload map[string]interface{}, variables *serverletVariables) error {
	action := Action{Type: Create, Resource: spec.resource, Name: name, Payload: payload, Path: spec.path}
	if variables != nil {
		variables.planCreate(&action)
	}
	if spec.resource == "statico" {
		if err := planStatico(p.client, p.cfg, p.workspace, p.plan.pending, p.plan.renamedProjectID, item, false, &action); err != nil {
			return err
		}
	}
	p.plan.Actions = append(p.plan.Actions, action)
	return nil
}

func (p *resourcePlanner) planUpdate(spec resourceSpec, item map[string]interface{}, name string, payload, match map[string]interface{}, variables *serverletVariables) error {
	changes := changedFields(payload, match)
	action := Action{Type: Update, Resource: spec.resource, Name: name, RemoteName: itemName(match, spec.nameKey), ID: stringValue(match["id"]), Changes: changes, Previous: previousFields(changes, match), Path: spec.path}
	switch spec.resource {
	case "statico":
		if err := planStatico(p.client, p.cfg, p.workspace, p.plan.pending, p.plan.renamedProjectID, item, true, &action); err != nil {
			return err
		}
	default:
		if variables != nil {
			if err := variables.planUpdate(p.client, &action); err != nil {
				return err
			}
		}
	}
	if len(changes) > 0 || action.after != nil {
		p.plan.Actions = append(p.plan.Actions, action)
	}
	if spec.resource == "dns zone" {
		zoneID, err := resolveDNSZoneID(p.client, item)
		if err != nil {
			return err
		}
		return planDNSRecords(p.client, p.plan, item, zoneID, p.cfg.Locks)
	}
	return nil
}

// deleteUndeclared deletes the remote resources of a type that the config does not declare.
func (p *resourcePlanner) deleteUndeclared(spec resourceSpec, desired, remote []map[string]interface{}, usedRemote map[string]bool) {
	for _, item := range remote {
		if usedRemote[stringValue(item["id"])+itemName(item, spec.nameKey)] {
			continue
		}
		managed := false
		for _, wanted := range desired {
			if findRemote([]map[string]interface{}{item}, wanted, spec.nameKey) != nil || itemName(item, spec.nameKey) == itemName(wanted, spec.nameKey) {
				managed = true
				break
			}
		}
		if !managed {
			p.plan.Actions = append(p.plan.Actions, Action{Type: Delete, Resource: spec.resource, Name: itemName(item, spec.nameKey), ID: stringValue(item["id"]), Path: spec.path})
		}
	}
}

// addStaticoQueries gives the update and delete of a website the workspace to
// list it in: the API refuses to list websites without one.
func (p *resourcePlanner) addStaticoQueries() error {
	for i := range p.plan.Actions {
		if p.plan.Actions[i].Resource == "statico" && p.plan.Actions[i].ID == "" && p.plan.Actions[i].Type != Create {
			id, err := p.workspace.get()
			if err != nil {
				return err
			}
			if id != "" {
				p.plan.Actions[i].Query = "?workspaceId=" + url.QueryEscape(id)
			}
		}
	}
	return nil
}

func matchingResources(remote, desired []map[string]interface{}, nameKey string) []map[string]interface{} {
	result := []map[string]interface{}{}
	for _, item := range remote {
		for _, wanted := range desired {
			if findRemote([]map[string]interface{}{item}, wanted, nameKey) != nil {
				result = append(result, item)
				break
			}
		}
	}
	return result
}

func lockGroup(resource string) string {
	switch resource {
	case "network":
		return "networks"
	case "serverlet":
		return "serverlets"
	case "dns zone":
		return "dns"
	case "proxy":
		return "proxies"
	case "storage":
		return "storages"
	case "cron":
		return "crons"
	case "statico":
		return "statico"
	}
	return ""
}

func findLockedRemote(remote []map[string]interface{}, used map[string]bool, localLocks, cloudLocks map[string]string, group string) map[string]interface{} {
	if group == "" {
		return nil
	}
	for cloudKey, fingerprint := range cloudLocks {
		if !strings.HasPrefix(cloudKey, group+".") {
			continue
		}
		found := false
		for localKey, localFingerprint := range localLocks {
			if strings.HasPrefix(localKey, group+".") && localFingerprint == fingerprint {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		name := strings.TrimPrefix(cloudKey, group+".")
		for _, item := range remote {
			if !used[stringValue(item["id"])+itemName(item, "name")] && (itemName(item, "name") == name || itemName(item, "domain") == name) {
				return item
			}
		}
	}
	return nil
}

// apiBody is the request body of a payload: the config maps a serverlet's mount
// path to a storage, the API takes storage ID -> path.
func apiBody(payload map[string]interface{}) map[string]interface{} {
	mounts, hasMounts := payload["mounts"].(map[string]interface{})
	if !hasMounts {
		return payload
	}
	body := make(map[string]interface{}, len(payload))
	for key, value := range payload {
		body[key] = value
	}
	inverted := make(map[string]interface{}, len(mounts))
	for path, storage := range mounts {
		inverted[fmt.Sprint(storage)] = path
	}
	body["mounts"] = inverted
	return body
}

func itemsAsMaps(items interface{}) ([]map[string]interface{}, error) {
	data, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	var result []map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func findRemote(remote []map[string]interface{}, desired map[string]interface{}, nameKey string) map[string]interface{} {
	id := stringValue(desired["id"])
	name := itemName(desired, nameKey)
	for _, item := range remote {
		if id != "" && id == stringValue(item["id"]) {
			return item
		}
		if id == "" && name != "" && name == itemName(item, nameKey) {
			return item
		}
		// DNS API responses have historically used both `name` and `domain`
		// for the zone identity. Treat either field as equivalent.
		if nameKey == "domain" && name != "" && (name == stringValue(item["name"]) || name == stringValue(item["domain"])) {
			return item
		}
	}
	return nil
}

func itemName(item map[string]interface{}, nameKey string) string {
	if value := stringValue(item[nameKey]); value != "" {
		return value
	}
	return stringValue(item["name"])
}

func stringValue(value interface{}) string {
	stringValue, _ := value.(string)
	return stringValue
}

func writablePayload(item map[string]interface{}) map[string]interface{} {
	payload := make(map[string]interface{}, len(item))
	for key, value := range item {
		switch key {
		case "id", "createdAt", "updatedAt", "instances", "state", "records", "commands":
			continue
		}
		payload[key] = value
	}
	// Cloud trims command lines before saving them; an untrimmed one (a YAML block
	// ends with a newline) would show as a change in every plan
	for _, key := range []string{"entrypoint", "healthcheck"} {
		if line, ok := payload[key].(string); ok {
			payload[key] = strings.TrimSpace(line)
		}
	}
	return payload
}

func changedFields(desired, remote map[string]interface{}) map[string]interface{} {
	changes := map[string]interface{}{}
	for key, value := range desired {
		if !reflect.DeepEqual(normalize(value), normalize(remote[key])) {
			changes[key] = value
		}
	}
	return changes
}

func normalize(value interface{}) interface{} {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return int(number)
	}
	return value
}

// SortedActions returns a stable display order without changing apply order.
func SortedActions(plan *Plan) []Action {
	actions := append([]Action(nil), plan.Actions...)
	sort.SliceStable(actions, func(i, j int) bool { return actions[i].Resource+actions[i].Name < actions[j].Resource+actions[j].Name })
	return actions
}

// includeHelp explains an include that selects nothing and what to do about it,
// as the lines below the error.
func includeHelp(cfg *config.Config, site config.StaticoConfig, include *statico.IncludeError) string {
	base := cfg.BaseDir()
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
	}
	var b strings.Builder
	if include.Missing {
		fmt.Fprintf(&b, "Nothing is at that path, looked for from %s (the folder of the config file).\n", base)
	} else {
		fmt.Fprintf(&b, "The path exists but holds no files to upload (hidden files and .map files are never uploaded).\n")
	}
	b.WriteString("What to do:\n")
	if build := cfg.Build(); build != "" {
		fmt.Fprintf(&b, "  - Build the website first: %s\n", build)
		b.WriteString("    `futrou up` runs it for you, unless you passed --skip-build.\n")
	} else {
		b.WriteString("  - Build the website first, so the folder exists. Set commands.build in the config\n")
		b.WriteString("    and `futrou up` runs it before every upload.\n")
	}
	fmt.Fprintf(&b, "  - Check the include of statico %q in the config: the path is relative to the config file.\n", site.Name)
	b.WriteString("  - Make sure your build writes its output to that folder.")
	return b.String()
}

// pullError is the error of reading the project from the cloud, with what to
// do about it below it when that is known.
func pullError(cfg *config.Config, err error) error {
	message := fmt.Sprintf("Failed to pull configuration from Futrou Cloud: %v", err)
	var missing *config.WorkspaceNotFoundError
	if errors.As(err, &missing) {
		if len(missing.Available) > 0 {
			message += "\nYour workspaces: " + strings.Join(missing.Available, ", ")
		}
		message += "\nSet \"workspace\" in the config to one of them, or remove it to use your current workspace (`futrou whoami` shows it, `futrou switch` changes it)."
	}
	return &wrappedError{message: message, err: err}
}

// wrappedError is an error with a message of its own that still unwraps to the error it is about.
type wrappedError struct {
	message string
	err     error
}

func (e *wrappedError) Error() string { return e.message }
func (e *wrappedError) Unwrap() error { return e.err }
