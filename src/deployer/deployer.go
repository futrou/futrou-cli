// Package deployer plans and applies declarative Futrou project resources.
package deployer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"futrou-cli/src/cliconfig"
	"futrou-cli/src/config"
	"futrou-cli/src/services"
	"futrou-cli/src/statico"
	"futrou-cli/src/utils"
	"futrou-cli/src/validators"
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
	after func(client *services.ApiClient) error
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

// BuildPlan compares every resource declared in cfg with the API. destroy
// plans deletion of only the resources declared in cfg; it never prunes
// unrelated remote infrastructure.
// planWorkspace is the workspace statico websites are listed in: the one of the
// config, else the default chosen at login. It is resolved once per plan.
type planWorkspace struct {
	client *services.ApiClient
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
func listWorkspaceResources(client *services.ApiClient, path, workspaceID string, workspace *planWorkspace) ([]map[string]interface{}, error) {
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

func BuildPlan(client *services.ApiClient, cfg *config.Config, destroy bool) (*Plan, error) {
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
func buildResourcePlan(client *services.ApiClient, cfg *config.Config, destroy bool, workspace *planWorkspace, remoteConfig *config.Config, plan *Plan) (*Plan, error) {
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
	for _, spec := range resources {
		desired, err := itemsAsMaps(spec.items(cfg))
		if err != nil {
			return nil, fmt.Errorf("reading %s config: %w", spec.resource, err)
		}
		if spec.regional && regionID != "" {
			applyRegion(desired, regionID)
		}
		if spec.resource == "serverlet" {
			if err := applyProjectVariables(desired, cfg.Env, cfg.Secrets); err != nil {
				return nil, err
			}
			// Create what others wait for first; delete it last.
			desired = orderByNeeds(desired, destroy)
		}
		if remoteConfig == nil && len(desired) == 0 {
			continue
		}
		var remote []map[string]interface{}
		if plan.pending != nil {
			remote = nil // a new project has nothing yet
		} else if remoteConfig != nil {
			remote, err = itemsAsMaps(spec.items(remoteConfig))
			if err != nil {
				return nil, fmt.Errorf("reading cloud %s config: %w", spec.resource, err)
			}
			// Some resource endpoints do not consistently honor projectId. Fall
			// back to the workspace's list so existing named resources are not
			// mistaken for creates.
			if len(remote) == 0 && len(desired) > 0 {
				workspaceID, projectID := remoteConfig.Scope()
				unscoped, err := listWorkspaceResources(client, spec.path, workspaceID, workspace)
				if err != nil {
					return nil, fmt.Errorf("listing %ss: %w", spec.resource, err)
				}
				remote = matchingResources(inProject(unscoped, projectID), desired, spec.nameKey)
			}
		} else {
			if remote, err = listWorkspaceResources(client, spec.path, "", workspace); err != nil {
				return nil, fmt.Errorf("listing %ss: %w", spec.resource, err)
			}
		}
		usedRemote := map[string]bool{}
		for _, item := range desired {
			name := itemName(item, spec.nameKey)
			match := findRemote(remote, item, spec.nameKey)
			if match == nil && remoteConfig != nil {
				match = findLockedRemote(remote, usedRemote, cfg.Locks, remoteConfig.Locks, lockGroup(spec.resource))
			}
			if match != nil {
				usedRemote[stringValue(match["id"])+itemName(match, spec.nameKey)] = true
			}
			if destroy {
				if match != nil {
					plan.Actions = append(plan.Actions, Action{Type: Delete, Resource: spec.resource, Name: name, ID: stringValue(match["id"]), Path: spec.path})
				}
				continue
			}
			payload := writablePayload(item)
			var variables *serverletVariables
			if spec.resource == "serverlet" {
				// env and secrets are variables of the serverlet, not fields of it
				var err error
				if variables, err = takeVariables(payload, name, remoteConfig, plan.pending); err != nil {
					return nil, err
				}
			}
			if match == nil && remoteConfig != nil && plan.pending == nil {
				addScope(payload, remoteConfig)
			}
			if spec.resource == "statico" {
				payload = onlyKeys(payload, staticoWebsiteKeys)
			}
			if match == nil {
				action := Action{Type: Create, Resource: spec.resource, Name: name, Payload: payload, Path: spec.path}
				if variables != nil {
					variables.planCreate(&action)
				}
				if spec.resource == "statico" {
					if err := planStatico(client, cfg, workspace, plan.pending, plan.renamedProjectID, item, false, &action); err != nil {
						return nil, err
					}
				}
				plan.Actions = append(plan.Actions, action)
				continue
			}
			changes := changedFields(payload, match)
			if spec.resource == "statico" {
				action := Action{Type: Update, Resource: spec.resource, Name: name, RemoteName: itemName(match, spec.nameKey), ID: stringValue(match["id"]), Changes: changes, Previous: previousFields(changes, match), Path: spec.path}
				if err := planStatico(client, cfg, workspace, plan.pending, plan.renamedProjectID, item, true, &action); err != nil {
					return nil, err
				}
				if len(changes) > 0 || action.after != nil {
					plan.Actions = append(plan.Actions, action)
				}
				continue
			}
			action := Action{Type: Update, Resource: spec.resource, Name: name, RemoteName: itemName(match, spec.nameKey), ID: stringValue(match["id"]), Changes: changes, Previous: previousFields(changes, match), Path: spec.path}
			if variables != nil {
				if err := variables.planUpdate(client, &action); err != nil {
					return nil, err
				}
			}
			if len(changes) > 0 || action.after != nil {
				plan.Actions = append(plan.Actions, action)
			}
			if spec.resource == "dns zone" {
				zoneID, err := resolveDNSZoneID(client, item)
				if err != nil {
					return nil, err
				}
				if err := planDNSRecords(client, plan, item, zoneID, cfg.Locks); err != nil {
					return nil, err
				}
			}
		}
		if !destroy {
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
					plan.Actions = append(plan.Actions, Action{Type: Delete, Resource: spec.resource, Name: itemName(item, spec.nameKey), ID: stringValue(item["id"]), Path: spec.path})
				}
			}
		}
	}
	// The API refuses to list websites without a workspace.
	for i := range plan.Actions {
		if plan.Actions[i].Resource == "statico" && plan.Actions[i].ID == "" && plan.Actions[i].Type != Create {
			id, err := workspace.get()
			if err != nil {
				return nil, err
			}
			if id != "" {
				plan.Actions[i].Query = "?workspaceId=" + url.QueryEscape(id)
			}
		}
	}
	return plan, nil
}

// staticoWebsiteKeys are the fields of a statico website; the rest of its config
// describes its next StaticoVersion and is not sent with the website.
var staticoWebsiteKeys = []string{"name", "workspaceId", "projectId", "regionId", "public"}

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
func planStatico(client *services.ApiClient, cfg *config.Config, workspace *planWorkspace, pending *pendingProject, renamedProjectID string, item map[string]interface{}, exists bool, action *Action) error {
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
	action.after = func(client *services.ApiClient) error {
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

// orderByNeeds sorts serverlets so that every serverlet comes after the ones
// it needs ("db" or "db:healthy" entries); with reverse it comes before them,
// which is the order for deleting. Serverlets that do not depend on each
// other keep their relative order, and unknown or cyclic needs are ignored
// (the config validator rejects them before a deploy gets here).
func orderByNeeds(items []map[string]interface{}, reverse bool) []map[string]interface{} {
	byName := map[string]int{}
	for i, item := range items {
		byName[stringValue(item["name"])] = i
	}
	ordered := make([]map[string]interface{}, 0, len(items))
	state := make([]int, len(items)) // 1 = visiting, 2 = done
	var visit func(i int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		needs, _ := items[i]["needs"].([]interface{})
		for _, entry := range needs {
			text, _ := entry.(string)
			name, _, err := validators.ParseNeed(text)
			if err != nil {
				continue
			}
			if j, ok := byName[name]; ok {
				visit(j)
			}
		}
		state[i] = 2
		ordered = append(ordered, items[i])
	}
	for i := range items {
		visit(i)
	}
	if reverse {
		for l, r := 0, len(ordered)-1; l < r; l, r = l+1, r-1 {
			ordered[l], ordered[r] = ordered[r], ordered[l]
		}
	}
	return ordered
}

// ResolveRegionID returns the ID of the region whose ID, name or display name
// equals region (names are matched case-insensitively).
func ResolveRegionID(client *services.ApiClient, region string) (string, error) {
	var regions []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/regions", nil, &regions); err != nil {
		return "", fmt.Errorf("listing regions: %w", err)
	}
	var names []string
	for _, item := range regions {
		id := stringValue(item["id"])
		if id == region {
			return id, nil
		}
		for _, key := range []string{"name", "displayName"} {
			if name := stringValue(item[key]); name != "" {
				if strings.EqualFold(name, region) {
					return id, nil
				}
			}
		}
		if name := stringValue(item["name"]); name != "" {
			names = append(names, name)
		}
	}
	return "", fmt.Errorf("region %q not found (available: %s)", region, strings.Join(names, ", "))
}

// applyRegion sets regionId on every item that does not choose its own.
func applyRegion(items []map[string]interface{}, regionID string) {
	for _, item := range items {
		if stringValue(item["regionId"]) == "" {
			item["regionId"] = regionID
		}
	}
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

// planDNSRecords reconciles records separately from their zone. Records are
// intentionally not sent to the zone endpoint, because the API exposes them
// through /v2/dns/<zone>/records.
func resolveDNSZoneID(client *services.ApiClient, desired map[string]interface{}) (string, error) {
	var zones []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/dns", nil, &zones); err != nil {
		return "", fmt.Errorf("listing DNS zones: %w", err)
	}
	zone := findRemote(zones, desired, "domain")
	if zone == nil || stringValue(zone["id"]) == "" {
		return "", fmt.Errorf("DNS zone %q not found", itemName(desired, "domain"))
	}
	return stringValue(zone["id"]), nil
}

func planDNSRecords(client *services.ApiClient, plan *Plan, desiredZone map[string]interface{}, zoneID string, locks map[string]string) error {
	desired, err := arrayMaps(desiredZone["records"])
	if err != nil {
		return fmt.Errorf("reading DNS records: %w", err)
	}
	var remote []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/dns/"+zoneID+"/records", nil, &remote); err != nil {
		return fmt.Errorf("listing DNS records: %w", err)
	}
	matchedRemote := map[string]bool{}
	seen := map[string]int{}
	for index, record := range desired {
		name := itemName(desiredZone, "domain") + " / " + itemName(record, "name") + " " + stringValue(record["type"])
		lockKey := dnsRecordLockKey(itemName(desiredZone, "domain"), record, seen)
		available := make([]map[string]interface{}, 0, len(remote))
		for _, candidate := range remote {
			if !matchedRemote[stringValue(candidate["id"])] {
				available = append(available, candidate)
			}
		}
		var match map[string]interface{}
		if fingerprint := locks[lockKey]; fingerprint != "" {
			for _, candidate := range available {
				if config.LockHash(stringValue(candidate["id"])) == fingerprint {
					match = candidate
					break
				}
			}
		}
		if match == nil && len(locks) == 0 {
			match = findDNSRecord(available, desired, index, record)
		}
		if match == nil && len(locks) == 0 && index < len(remote) {
			match = remote[index]
		}
		if match != nil {
			matchedRemote[stringValue(match["id"])] = true
		}
		path := "/v2/dns/" + zoneID + "/records"
		payload := writablePayload(record)
		if match == nil {
			plan.Actions = append(plan.Actions, Action{Type: Create, Resource: "dns record", Name: name, Payload: payload, Path: path})
			continue
		}
		if changes := changedFields(payload, match); len(changes) > 0 {
			if stringValue(record["type"]) == "SOA" {
				delete(changes, "value")
			}
			if len(changes) == 0 {
				continue
			}
			plan.Actions = append(plan.Actions, Action{Type: Update, Resource: "dns record", Name: name, ID: stringValue(match["id"]), Changes: changes, Previous: previousFields(changes, match), Path: path})
		}
	}
	for _, record := range remote {
		if !matchedRemote[stringValue(record["id"])] && stringValue(record["id"]) != "" {
			name := itemName(desiredZone, "domain") + " / " + itemName(record, "name") + " " + stringValue(record["type"])
			plan.Actions = append(plan.Actions, Action{Type: Delete, Resource: "dns record", Name: name, ID: stringValue(record["id"]), Path: "/v2/dns/" + zoneID + "/records"})
		}
	}
	return nil
}

func dnsRecordLockKey(zone string, record map[string]interface{}, seen map[string]int) string {
	escape := func(value string) string { return strings.NewReplacer("\\", "\\\\", ".", "\\.").Replace(value) }
	key := "dns." + escape(zone) + ".records." + escape(stringValue(record["name"])) + "." + escape(stringValue(record["type"]))
	seen[key]++
	if seen[key] > 1 {
		key += fmt.Sprintf("[%d]", seen[key]-1)
	}
	return key
}

func previousFields(changes, remote map[string]interface{}) map[string]interface{} {
	previous := map[string]interface{}{}
	for key := range changes {
		previous[key] = remote[key]
	}
	return previous
}

func arrayMaps(value interface{}) ([]map[string]interface{}, error) {
	if value == nil {
		return nil, nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var result []map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func findDNSRecord(remote, desiredRecords []map[string]interface{}, index int, desired map[string]interface{}) map[string]interface{} {
	if id := stringValue(desired["id"]); id != "" {
		for _, item := range remote {
			if id == stringValue(item["id"]) {
				return item
			}
		}
	}
	// DNS allows duplicate name/type records (for example multiple A values).
	// Their declaration order is therefore the stable fallback identity.
	duplicates := 0
	for _, record := range desiredRecords {
		if itemName(record, "name") == itemName(desired, "name") && stringValue(record["type"]) == stringValue(desired["type"]) {
			duplicates++
		}
	}
	if duplicates > 1 && index < len(remote) {
		return remote[index]
	}
	for _, item := range remote {
		if itemName(item, "name") == itemName(desired, "name") && stringValue(item["type"]) == stringValue(desired["type"]) {
			return item
		}
	}
	return nil
}

// teardownOrder lists the resources removed by BuildTeardownPlan, dependents
// first: workloads before the storages and networks they use.
var teardownOrder = []string{"cron", "proxy", "statico", "serverlet", "storage", "network", "dns zone"}

// BuildTeardownPlan plans the deletion of every resource in the project
// selected by cfg, followed by the project itself.
func BuildTeardownPlan(client *services.ApiClient, cfg *config.Config) (*Plan, error) {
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

// Apply executes every action in order.
// Reporter is told while a plan is applied: Start when an action begins, and
// Done once its API call is made, before the files of a website are uploaded.
type Reporter interface {
	Start(action Action)
	Done(action Action)
}

// Report receives the progress of Apply; nil reports nothing.
var Report Reporter

func Apply(client *services.ApiClient, plan *Plan) error {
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

func resolveActionID(client *services.ApiClient, action Action) (string, error) {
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
