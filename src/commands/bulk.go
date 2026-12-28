package commands

import (
	"fmt"
	"net/url"
	"strings"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/cliconfig"
	projectconfig "futrou-cli/src/config"
	"futrou-cli/src/utils"

	"github.com/urfave/cli/v2"
)

// Bulk commands: create, update, rm, show and metrics of a resource take any
// number of names (or IDs), so `futrou serverlet rm 1 2` and
// `futrou serverlet update 1 2 --cpu 1` act on both, and
// `futrou serverlet create 1 2` makes two with the same configuration.

// refSpec describes a resource that is addressed by name or ID.
type refSpec struct {
	label         string                                    // "serverlet"
	collection    string                                    // "/v2/serverlets"
	nameKey       string                                    // the field that names it: "name", or "domain"
	projectScoped bool                                      // belongs to a project, so --project narrows a name
	idsOnly       bool                                      // addressed by ID only (a workspace), so a value is never looked up
	tidy          func(map[string]interface{})              // leaves out what a detail view does not show
	complete      func(*apiclient.ApiClient, []interface{}) // fills in what the answer itself does not tell
}

// refSpecs are the resources a name can be used for, by collection.
var refSpecs = map[string]refSpec{
	"/v2/serverlets": {"serverlet", "/v2/serverlets", "name", true, false, nil, withInstanceStatus},
	"/v2/proxies":    {"proxy", "/v2/proxies", "domain", true, false, tidyProxy, nil},
	"/v2/storages":   {"storage", "/v2/storages", "name", true, false, nil, nil},
	"/v2/dns":        {"DNS zone", "/v2/dns", "domain", true, false, nil, nil},
	"/v2/networks":   {"network", "/v2/networks", "name", true, false, tidyNetwork, nil},
	"/v2/crons":      {"cron", "/v2/crons", "name", true, false, nil, nil},
	"/v2/servers":    {"server", "/v2/servers", "name", false, false, nil, nil},
	"/v2/projects":   {"project", "/v2/projects", "name", false, false, nil, nil},
}

func specFor(label, collection string) refSpec {
	if spec, ok := refSpecs[collection]; ok {
		return spec
	}
	return refSpec{label: label, collection: collection, nameKey: "name", idsOnly: true}
}

// plural is the label of several resources: "serverlets", "proxies", "DNS zones".
func (s refSpec) plural(n int) string {
	if n == 1 {
		return s.label
	}
	if strings.HasSuffix(s.label, "y") {
		return strings.TrimSuffix(s.label, "y") + "ies"
	}
	return s.label + "s"
}

// missing is the error of a command that was given nothing to act on.
func (s refSpec) missing() error {
	if s.idsOnly {
		return usageErr("missing the %s to act on: pass its ID", s.label)
	}
	return usageErr("missing the %s to act on: pass its name or ID", s.label)
}

// target is a resource a command works on.
type target struct{ ID, Name string }

func (t target) String() string {
	if t.Name != "" {
		return t.Name
	}
	return t.ID
}

// lookupWorkspace is the workspace names are looked up in: --workspace, else
// futrou.json, else the default of the login, else the one the account has. The API
// refuses a list without a workspace, so without any the error says to pass --workspace.
func lookupWorkspace(c *cli.Context) (string, error) {
	if c.String("workspace") != "" {
		return resolveWorkspaceID(c)
	}
	name := ""
	if cfg, _, err := projectconfig.LoadConfig(".", ""); err == nil {
		name = cfg.Workspace
	}
	if name == "" {
		if stored, err := cliconfig.Load(); err == nil {
			name = stored.DefaultWorkspaceFor(globalApiUrl(c))
		}
	}
	if utils.IsUuid(name) {
		return name, nil
	}
	return resolveWorkspaceID(c)
}

// resolveTargets turns names and IDs into the resources they stand for. An ID
// (a UUID) is used as it is; a name is looked up among the resources of the
// workspace (and of --project when given) and must match exactly one. The same
// resource named twice is used once.
func resolveTargets(c *cli.Context, client *apiclient.ApiClient, spec refSpec, refs []string) ([]target, error) {
	var targets []target
	seen := map[string]bool{}
	var candidates []map[string]interface{}
	listed := false
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return nil, fmt.Errorf("an empty %s name", spec.label)
		}
		var found target
		if utils.IsUuid(ref) || spec.idsOnly {
			found = target{ID: ref}
		} else {
			if !listed {
				var err error
				if candidates, err = listCandidates(c, client, spec); err != nil {
					return nil, err
				}
				listed = true
			}
			var matches []target
			for _, item := range candidates {
				name := fmt.Sprint(item[spec.nameKey])
				if name == ref || (spec.nameKey == "domain" && strings.EqualFold(name, ref)) {
					matches = append(matches, target{ID: fmt.Sprint(item["id"]), Name: name})
				}
			}
			switch len(matches) {
			case 0:
				return nil, fmt.Errorf("no %s named %q found", spec.label, ref)
			case 1:
				found = matches[0]
			default:
				var ids []string
				for _, m := range matches {
					ids = append(ids, m.ID)
				}
				how := "pass the ID"
				if spec.projectScoped {
					how += " or --project"
				}
				return nil, fmt.Errorf("more than one %s is named %q (%s): %s", spec.label, ref, how, strings.Join(ids, ", "))
			}
		}
		if !seen[found.ID] {
			seen[found.ID] = true
			targets = append(targets, found)
		}
	}
	return targets, nil
}

func listCandidates(c *cli.Context, client *apiclient.ApiClient, spec refSpec) ([]map[string]interface{}, error) {
	workspaceID, err := lookupWorkspace(c)
	if err != nil {
		return nil, err
	}
	values := url.Values{}
	if workspaceID != "" {
		values.Set("workspaceId", workspaceID)
	}
	if spec.projectScoped && c.String("project") != "" {
		projectID, err := resolveProjectID(c, workspaceID)
		if err != nil {
			return nil, err
		}
		values.Set("projectId", projectID)
	}
	path := spec.collection
	if len(values) > 0 {
		path += "?" + values.Encode()
	}
	var items []map[string]interface{}
	if _, err := client.RequestInto("GET", path, nil, &items); err != nil {
		return nil, fmt.Errorf("looking up %s by name: %w", spec.plural(2), err)
	}
	return items, nil
}

// targetsOf is the resources named by the arguments of the command.
func targetsOf(c *cli.Context, spec refSpec) (*apiclient.ApiClient, []target, error) {
	if c.NArg() == 0 {
		return nil, nil, spec.missing()
	}
	client, err := requireAuth(c)
	if err != nil {
		return nil, nil, err
	}
	targets, err := resolveTargets(c, client, spec, c.Args().Slice())
	if err != nil {
		return nil, nil, err
	}
	return client, targets, nil
}

// eachResult is the outcome of an action on several resources.
type eachResult struct {
	results  []interface{}
	failures []string
	done     []string
}

// each runs do for every target; onTarget, when given, is called before each one. A single target returns its error as it is; with
// several, a failure does not stop the others, and the failures are reported
// together at the end.
func each(targets []target, onTarget func(i int, t target), do func(t target) (interface{}, error)) (eachResult, error) {
	var out eachResult
	for i, t := range targets {
		if onTarget != nil {
			onTarget(i, t)
		}
		result, err := do(t)
		if err != nil {
			if len(targets) == 1 {
				return out, err
			}
			out.failures = append(out.failures, fmt.Sprintf("%s: %v", t, err))
			continue
		}
		out.results = append(out.results, result)
		out.done = append(out.done, t.String())
	}
	return out, nil
}

// reportEach prints what happened to several resources and returns an error when
// some failed.
func reportEach(c *cli.Context, spec refSpec, verb string, total int, out eachResult) error {
	if isJSON(c) {
		if err := printJSON(out.results); err != nil {
			return err
		}
	} else if len(out.done) > 0 {
		fmt.Printf("✓ %d %s %s: %s\n", len(out.done), spec.plural(len(out.done)), verb, strings.Join(out.done, ", "))
	}
	if len(out.failures) > 0 {
		return fmt.Errorf("%d of %d %s could not be %s:\n  %s", len(out.failures), total, spec.plural(total), verb, strings.Join(out.failures, "\n  "))
	}
	return nil
}

// withScope adds the flags that narrow a name (--workspace, --project) to a
// command that does not have them yet.
func withScope(command *cli.Command, spec refSpec) *cli.Command {
	have := map[string]bool{}
	for _, flag := range command.Flags {
		for _, name := range flag.Names() {
			have[name] = true
		}
	}
	cloned := *command
	cloned.Flags = append([]cli.Flag{}, command.Flags...)
	if !have["workspace"] {
		cloned.Flags = append(cloned.Flags, workspaceFlag)
	}
	if spec.projectScoped && !have["project"] {
		cloned.Flags = append(cloned.Flags, projectFlag)
	}
	return &cloned
}

// bulkCommands makes the commands of a resource that take names accept the
// flags that narrow them. Only the direct subcommands named in verbs change;
// create takes the names to give, the others the names or IDs to act on.
func bulkCommands(group *cli.Command, spec refSpec, verbs ...string) *cli.Command {
	cloned := *group
	cloned.Subcommands = nil
	for _, sub := range group.Subcommands {
		for _, verb := range verbs {
			if sub.Name == verb {
				if verb == "create" {
					clone := *sub
					clone.ArgsUsage = "<" + spec.nameKey + ">..."
					sub = &clone
					continue
				}
				sub = withScope(sub, spec)
				if !strings.Contains(sub.ArgsUsage, "...") {
					sub.ArgsUsage = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(sub.ArgsUsage, "<id>"), "<name|id>") + " <name|id>...")
				}
			}
		}
		cloned.Subcommands = append(cloned.Subcommands, sub)
	}
	return &cloned
}

// createAction creates a resource for every name given (as arguments, or with
// nameFlag), all with the same configuration. build returns the fields shared
// by all of them; nameField is the field that holds the name.
func createAction(spec refSpec, nameField, nameFlag string, build func(c *cli.Context) (map[string]interface{}, error)) cli.ActionFunc {
	return func(c *cli.Context) error {
		var names []string
		if v := c.String(nameFlag); v != "" {
			names = append(names, v)
		}
		names = append(names, c.Args().Slice()...)
		seen := map[string]bool{}
		for _, name := range names {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("an empty %s name", spec.label)
			}
			if seen[strings.ToLower(name)] {
				return fmt.Errorf("%q is given twice", name)
			}
			seen[strings.ToLower(name)] = true
		}
		if len(names) == 0 {
			return fmt.Errorf("%s name required: futrou %s create <name>...", spec.label, commandWord(spec))
		}
		fields, err := build(c)
		if err != nil {
			return err
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		workspaceID, projectID, err := createScope(c, client)
		if err != nil {
			return err
		}
		var targets []target
		for _, name := range names {
			targets = append(targets, target{Name: name})
		}
		spin := startProgress(c, workMessage(spec, "Creating", len(targets), 0, targets[0]))
		defer spin.done()
		out, err := each(targets, func(i int, t target) { spin.update(workMessage(spec, "Creating", len(targets), i, t)) }, func(t target) (interface{}, error) {
			body := map[string]interface{}{nameField: t.Name}
			setScope(body, workspaceID, projectID)
			for key, value := range fields {
				body[key] = value
			}
			var result interface{}
			_, err := client.RequestInto("POST", spec.collection, body, &result)
			return result, err
		})
		spin.done()
		if err != nil {
			return err
		}
		if len(targets) == 1 {
			if isJSON(c) {
				return printJSON(out.results[0])
			}
			fmt.Printf("✓ %s created: %s\n", upperFirst(spec.label), createdName(out.results[0], nameField, targets[0].Name))
			return nil
		}
		return reportEach(c, spec, "created", len(targets), out)
	}
}

// commandWord is how the command of the resource is typed: "serverlet", "dns".
func commandWord(spec refSpec) string {
	return strings.ToLower(strings.TrimPrefix(spec.collection, "/v2/"))
}

// updateAction updates every resource named in the arguments with the same
// fields. uniqueFlags are flags that can only be applied to one resource (a new
// name).
func updateAction(spec refSpec, uniqueFlags []string, build func(c *cli.Context) (map[string]interface{}, error)) cli.ActionFunc {
	return updateActionSaying("updated", spec, uniqueFlags, build)
}

// updateActionSaying is updateAction that confirms with done instead of "updated".
func updateActionSaying(done string, spec refSpec, uniqueFlags []string, build func(c *cli.Context) (map[string]interface{}, error)) cli.ActionFunc {
	return func(c *cli.Context) error {
		if c.NArg() == 0 {
			return spec.missing()
		}
		body, err := build(c)
		if err != nil {
			return err
		}
		if len(body) == 0 {
			return fmt.Errorf("no fields to update")
		}
		client, targets, err := targetsOf(c, spec)
		if err != nil {
			return err
		}
		if len(targets) > 1 {
			for _, flag := range uniqueFlags {
				if c.IsSet(flag) {
					return fmt.Errorf("--%s gives one %s a new value, so it cannot be used for %d of them", flag, spec.label, len(targets))
				}
			}
		}
		spin := startProgress(c, workMessage(spec, "Updating", len(targets), 0, targets[0]))
		defer spin.done()
		out, err := each(targets, func(i int, t target) { spin.update(workMessage(spec, "Updating", len(targets), i, t)) }, func(t target) (interface{}, error) {
			var result interface{}
			_, err := client.RequestInto("PATCH", spec.collection+"/"+url.PathEscape(t.ID), body, &result)
			return result, err
		})
		spin.done()
		if err != nil {
			return err
		}
		if len(targets) == 1 {
			if isJSON(c) {
				return printJSON(out.results[0])
			}
			fmt.Printf("✓ %s %s: %s\n", upperFirst(spec.label), done, targets[0])
			return nil
		}
		return reportEach(c, spec, done, len(targets), out)
	}
}

// defaultProjectName is the project resources are created in when --project
// does not name another.
const defaultProjectName = "default"

// createScope is where a new resource goes: the workspace of givenWorkspaceID and
// the project named by --project. What is empty is left out of the request: Cloud
// uses the caller's workspace and its "default" project, creating the project when
// needed. A project named by --project that does not exist yet is created.
func createScope(c *cli.Context, client *apiclient.ApiClient) (workspaceID, projectID string, err error) {
	if workspaceID, err = givenWorkspaceID(c); err != nil {
		return "", "", err
	}
	name := c.String("project")
	if name == "" || utils.IsUuid(name) {
		return workspaceID, name, nil
	}
	if workspaceID == "" {
		if workspaceID, err = defaultWorkspaceFromAccount(c); err != nil {
			return "", "", err
		}
	}
	var projects []map[string]interface{}
	query := url.Values{"workspaceId": {workspaceID}, "name": {name}}
	if _, err = client.RequestInto("GET", "/v2/projects?"+query.Encode(), nil, &projects); err != nil {
		return "", "", fmt.Errorf("looking up project %q: %w", name, err)
	}
	for _, project := range projects {
		if fmt.Sprint(project["name"]) == name && fmt.Sprint(project["id"]) != "" {
			return workspaceID, fmt.Sprint(project["id"]), nil
		}
	}
	var created map[string]interface{}
	if _, err = client.RequestInto("POST", "/v2/projects", map[string]interface{}{"name": name, "workspaceId": workspaceID}, &created); err != nil {
		return "", "", fmt.Errorf("creating project %q: %w", name, err)
	}
	id := fmt.Sprint(created["id"])
	if created["id"] == nil || id == "" {
		return "", "", fmt.Errorf("creating project %q: the API returned no ID", name)
	}
	if !isJSON(c) {
		fmt.Printf("✓ Created project %s\n", name)
	}
	return workspaceID, id, nil
}

// setScope puts the workspace and project of a new resource in its request body,
// leaving out what is not known (see createScope).
func setScope(body map[string]interface{}, workspaceID, projectID string) {
	if workspaceID != "" {
		body["workspaceId"] = workspaceID
	}
	if projectID != "" {
		body["projectId"] = projectID
	}
}

// createdName is how a created resource is named in the confirmation: its name
// and ID, "web (01a2...)".
func createdName(result interface{}, nameField, fallback string) string {
	object, _ := result.(map[string]interface{})
	name := fallback
	if v, ok := object[nameField].(string); ok && v != "" {
		name = v
	}
	if id, ok := object["id"].(string); ok && id != "" {
		return name + " (" + id + ")"
	}
	return name
}

// withProjectNames adds "project", the name of the project, to every row of a
// listing, so a table can show it instead of an ID. query is the query string the
// listing was made with, which names the workspace. A project whose name cannot be
// read stays shown by its ID.
func withProjectNames(client *apiclient.ApiClient, query string, rows interface{}) {
	values, _ := url.ParseQuery(strings.TrimPrefix(query, "?"))
	lookup := url.Values{"limit": {"500"}}
	if workspaceID := values.Get("workspaceId"); workspaceID != "" {
		lookup.Set("workspaceId", workspaceID)
	}
	var projects []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if _, err := client.RequestInto("GET", "/v2/projects?"+lookup.Encode(), nil, &projects); err != nil {
		projects = nil
	}
	names := map[string]string{}
	for _, project := range projects {
		names[project.ID] = project.Name
	}
	set := func(row map[string]interface{}) {
		id, _ := row["projectId"].(string)
		if id == "" {
			return
		}
		if name := names[id]; name != "" {
			row["project"] = name
		} else {
			row["project"] = id
		}
	}
	switch list := rows.(type) {
	case []interface{}:
		for _, row := range list {
			if object, ok := row.(map[string]interface{}); ok {
				set(object)
			}
		}
	case []map[string]interface{}:
		for _, row := range list {
			set(row)
		}
	}
}

// workMessage is what the spinner says while a command works on targets: "Deleting
// serverlet web...", or "Deleting 3 serverlets (2/3)..." once it is the second of three.
func workMessage(spec refSpec, verb string, total, index int, t target) string {
	if total <= 1 {
		if t.Name != "" {
			return fmt.Sprintf("%s %s %s...", verb, spec.label, t.Name)
		}
		return fmt.Sprintf("%s %s...", verb, spec.label)
	}
	return fmt.Sprintf("%s %d %s (%d/%d)...", verb, total, spec.plural(total), index+1, total)
}

// resolveRef is the client and the ID of the resource a command was given as ref.
func resolveRef(c *cli.Context, spec refSpec, ref string) (*apiclient.ApiClient, string, error) {
	if ref == "" {
		return nil, "", spec.missing()
	}
	client, err := requireAuth(c)
	if err != nil {
		return nil, "", err
	}
	id, err := resolveOne(c, client, spec, ref)
	return client, id, err
}

// resolveOne is the ID of the one resource a name or ID stands for.
func resolveOne(c *cli.Context, client *apiclient.ApiClient, spec refSpec, ref string) (string, error) {
	targets, err := resolveTargets(c, client, spec, []string{ref})
	if err != nil {
		return "", err
	}
	return targets[0].ID, nil
}

// serverletSpec is how serverlets are addressed.
var serverletSpec = refSpecs["/v2/serverlets"]

// scopeAll adds the flags that narrow a name (--workspace, --project) to every
// command below command that does not have them, so a name that two projects share
// can always be told apart.
func scopeAll(command *cli.Command, spec refSpec) *cli.Command {
	cloned := *command
	if len(command.Subcommands) == 0 {
		return withScope(&cloned, spec)
	}
	if command.Action != nil { // "logs <name>" beside "logs tail <name>"
		cloned = *withScope(&cloned, spec)
	}
	cloned.Subcommands = make([]*cli.Command, len(command.Subcommands))
	for i, sub := range command.Subcommands {
		cloned.Subcommands[i] = scopeAll(sub, spec)
	}
	return &cloned
}
