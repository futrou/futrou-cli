package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"futrou-cli/src/utils"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"futrou-cli/src/api"
	"futrou-cli/src/constants"
	"futrou-cli/src/statico"
	"futrou-cli/src/validators"
)

// Config is the declarative project configuration stored in futrou.json
// (or futrou.yaml/yml, or exported by futrou.js/cjs/mjs/ts). It is built from the generated API
// resource types, with deployment-only fields added where the API response
// models do not expose them.
type Config struct {
	// pulledWorkspaceID and pulledProjectID are the IDs a Pull resolved; they are
	// not part of the file (see Scope).
	pulledWorkspaceID, pulledProjectID string
	// lockedWorkspace and lockedProject are the names the lock file was made
	// under; they are not part of the config file.
	lockedWorkspace, lockedProject string

	Schema    string `json:"$schema,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Project   string `json:"project,omitempty"`
	// InstallCommand runs once on a device, before a deploy, until it has run
	// there (again when the command changes). BuildCommand runs before every
	// deploy. Both run in the folder of the config file.
	// They are the older spelling of Commands.Install and Commands.Build,
	// which win when both are set.
	InstallCommand string `json:"installCommand,omitempty"`
	BuildCommand   string `json:"buildCommand,omitempty"`
	// Commands are the shell commands of the project: install and build run
	// before a deploy, dev and start are run by `futrou dev` and `futrou start`.
	Commands *ProjectCommands `json:"commands,omitempty"`
	// Region (a region name or ID) is the default region of every resource in
	// the project; a resource's own regionId takes precedence.
	Region string `json:"region,omitempty"`
	// Env and Secrets are variables of every serverlet of the project. A
	// serverlet's own env and secrets are merged on top: its value for a name
	// wins, and a name it declares as env or as a secret replaces the other kind.
	Env        map[string]string `json:"env,omitempty"`
	Secrets    map[string]string `json:"secrets,omitempty"`
	Networks   []NetworkConfig   `json:"networks,omitempty"`
	Serverlets []ServerletConfig `json:"serverlets,omitempty"`
	DNS        []DNSConfig       `json:"dns,omitempty"`
	Proxies    []ProxyConfig     `json:"proxies,omitempty"`
	Storages   []StorageConfig   `json:"storages,omitempty"`
	Crons      []CronConfig      `json:"crons,omitempty"`
	// Staticos are static websites; `futrou up` uploads their files.
	Staticos []StaticoConfig `json:"statico,omitempty"`
	// Template holds presentation metadata for the Futrou template store
	// (title, description, category, icon, ...). The CLI does not use it; it
	// is declared so a template's futrou.json validates without warnings.
	Template map[string]interface{} `json:"template,omitempty"`
	Locks    map[string]string      `json:"locks,omitempty"`
	// File is the path the config was loaded from; relative paths in it (a
	// statico website's include) are resolved against its folder. Not part of the file.
	File string `json:"-"`
}

// StaticoConfig is a static website (statico) and the files that are uploaded
// to it. Name, RegionId and Public are the website itself; the rest describes
// its next StaticoVersion and is never sent to the API as part of the website.
type StaticoConfig struct {
	Name        string `json:"name,omitempty"`
	WorkspaceId string `json:"workspaceId,omitempty"`
	ProjectId   string `json:"projectId,omitempty"`
	RegionId    string `json:"regionId,omitempty"`
	Public      *bool  `json:"public,omitempty"`
	// Include selects the files, as an object whose keys run in order: a file,
	// folder or glob (relative to the config file, or absolute) with true (keep
	// its path), a destination in the website, or false (exclude what it matches).
	// Without it the whole folder of the config is uploaded to the root.
	Include utils.GlobRules `json:"include,omitempty"`
	// HtmlToFolders (default true) also copies every page.html as page/index.html.
	HtmlToFolders *bool `json:"htmlToFolders,omitempty"`
	// How the website answers: the file of a folder, and the file for a path that is not found.
	DefaultFile    string `json:"defaultFile,omitempty"`
	DefaultStatus  int    `json:"defaultStatus,omitempty"`
	FallbackFile   string `json:"fallbackFile,omitempty"`
	FallbackStatus int    `json:"fallbackStatus,omitempty"`
	// Redirects come before those of a _redirects file in the uploaded folder.
	Redirects []statico.Redirect `json:"redirects,omitempty"`
	// Commands override the project's commands for this website, and Env and
	// Secrets are merged over those of the project for its dev and start
	// commands (see Config.CommandJobs). None of them is sent to the API.
	Commands *ProjectCommands  `json:"commands,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Secrets  map[string]string `json:"secrets,omitempty"`
}

// StaticoSelection is the files a website uploads. The config file itself is never uploaded.
func (cfg *Config) StaticoSelection(site StaticoConfig) statico.Selection {
	sel := statico.Selection{Rules: site.Include, Confine: true, NoHTMLToFolders: site.HtmlToFolders != nil && !*site.HtmlToFolders}
	if cfg.File != "" {
		sel.Ignore = []string{cfg.File}
	}
	return sel
}

// ProjectCommands are the shell commands of a project, run in the folder of
// the config file.
type ProjectCommands struct {
	Install string `json:"install,omitempty"`
	Build   string `json:"build,omitempty"`
	Dev     string `json:"dev,omitempty"`
	Start   string `json:"start,omitempty"`
}

// Install is the command that installs what the build needs: commands.install,
// else the older installCommand.
func (cfg *Config) Install() string {
	if cfg.Commands != nil && cfg.Commands.Install != "" {
		return cfg.Commands.Install
	}
	return cfg.InstallCommand
}

// Build is the command that builds the project: commands.build, else the older buildCommand.
func (cfg *Config) Build() string {
	if cfg.Commands != nil && cfg.Commands.Build != "" {
		return cfg.Commands.Build
	}
	return cfg.BuildCommand
}

// Dev is the command that runs the project for development (`futrou dev`).
func (cfg *Config) Dev() string {
	if cfg.Commands == nil {
		return ""
	}
	return cfg.Commands.Dev
}

// Start is the command that runs the project (`futrou start`).
func (cfg *Config) Start() string {
	if cfg.Commands == nil {
		return ""
	}
	return cfg.Commands.Start
}

// CommandJob is one shell command of a project to run.
type CommandJob struct {
	// Name is the service the command belongs to; "" is the project's own command.
	Name    string
	Command string
	// Env are the variables ("NAME=value") added to the environment of the
	// command. Only dev and start get any.
	Env []string
}

// CommandJobs lists what to run for kind ("install", "build", "dev" or
// "start"). The command of the project runs once, first. A serverlet or
// statico website with its own commands.<kind> overrides it: that command runs
// for that service, with its name. The command of the project runs once for
// all the services without their own, and is left out when every service has
// its own (or only then, when there are services).
//
// The environment is like env in the config: the env and secrets of the project,
// with those of the service on top (a name the service sets wins). Only dev
// and start get it, install and build run with the environment of the shell.
func (cfg *Config) CommandJobs(kind string) []CommandJob {
	pick := func(c *ProjectCommands) string {
		if c == nil {
			return ""
		}
		switch kind {
		case "install":
			return c.Install
		case "build":
			return c.Build
		case "dev":
			return c.Dev
		}
		return c.Start
	}
	withEnv := kind == "dev" || kind == "start"
	envOf := func(env, secrets map[string]string) []string {
		if !withEnv {
			return nil
		}
		merged := map[string]string{}
		for _, layer := range []map[string]string{cfg.Env, cfg.Secrets, env, secrets} {
			for k, v := range layer {
				merged[k] = v
			}
		}
		out := make([]string, 0, len(merged))
		for k, v := range merged {
			out = append(out, k+"="+v)
		}
		sort.Strings(out)
		return out
	}
	type service struct {
		name     string
		commands *ProjectCommands
		env      map[string]string
		secrets  map[string]string
	}
	var services []service
	for _, s := range cfg.Serverlets {
		services = append(services, service{s.Name, s.Commands, s.Env, s.Secrets})
	}
	for _, s := range cfg.Staticos {
		services = append(services, service{s.Name, s.Commands, s.Env, s.Secrets})
	}
	var own []CommandJob
	shared := len(services) == 0
	for _, s := range services {
		if command := pick(s.commands); command != "" {
			own = append(own, CommandJob{Name: s.name, Command: command, Env: envOf(s.env, s.secrets)})
		} else {
			shared = true
		}
	}
	var jobs []CommandJob
	if command := cfg.top(kind); command != "" && shared {
		jobs = append(jobs, CommandJob{Command: command, Env: envOf(nil, nil)})
	}
	return append(jobs, own...)
}

// top is the command of the project itself for kind.
func (cfg *Config) top(kind string) string {
	switch kind {
	case "install":
		return cfg.Install()
	case "build":
		return cfg.Build()
	case "dev":
		return cfg.Dev()
	}
	return cfg.Start()
}

// BaseDir is the folder include paths are relative to: the one holding the config file.
func (cfg *Config) BaseDir() string {
	if cfg.File == "" {
		return "."
	}
	return filepath.Dir(cfg.File)
}

// VersionOptions is how the uploaded StaticoVersion answers.
func (s StaticoConfig) VersionOptions() (statico.VersionOptions, error) {
	rules, err := statico.RedirectRules(s.Redirects)
	if err != nil {
		return statico.VersionOptions{}, fmt.Errorf("statico %q: %w", s.Name, err)
	}
	return statico.VersionOptions{
		DefaultFile: s.DefaultFile, DefaultStatus: s.DefaultStatus,
		FallbackFile: s.FallbackFile, FallbackStatus: s.FallbackStatus,
		Redirects: rules,
	}, nil
}

// ServerletConfig exposes the Serverlet API model plus creation/deployment
// fields that are not part of a Serverlet response. Sizing is Cpu (cores) and
// Ram (MB). The embedded API model also carries Mounts
// (mountPath -> storageId) and Scaling as response/config fields.
type ServerletConfig struct {
	api.Serverlet
	WorkspaceId string            `json:"workspaceId,omitempty"`
	ProjectId   string            `json:"projectId,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	// Secrets are environment variables whose values Cloud never returns: they
	// are written, shown only as a mask, and compared by that mask.
	Secrets map[string]string `json:"secrets,omitempty"`
	Ports   []ServerletPort   `json:"ports,omitempty"`
	// Cpu and Ram shadow the API fields so a file may also write them as text.
	Cpu CPU    `json:"cpu,omitempty"`
	Ram Memory `json:"ram,omitempty"`
	// Strategy is how a new version replaces the running one: rolling or
	// replace. It shadows the API field, so it is a string whatever the
	// generated type of the API says.
	Strategy string `json:"strategy,omitempty"`
	// Entrypoint and Cwd override the image's start command and working
	// directory, so an official image can run without building a new one.
	Entrypoint Entrypoint `json:"entrypoint,omitempty"`
	Cwd        string     `json:"cwd,omitempty"`
	// Commands override the project's commands for this serverlet (see Config.CommandJobs).
	Commands *ProjectCommands `json:"commands,omitempty"`
}

// MarshalJSON keeps declarative serverlet files stable and human-readable:
// identity and image are emitted before sizing and generated API fields.
func (s ServerletConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name                string             `json:"name,omitempty"`
		Image               string             `json:"image,omitempty"`
		Cpu                 CPU                `json:"cpu,omitempty"`
		Ram                 Memory             `json:"ram,omitempty"`
		WorkspaceId         string             `json:"workspaceId,omitempty"`
		ProjectId           string             `json:"projectId,omitempty"`
		RegionId            string             `json:"regionId,omitempty"`
		Env                 map[string]string  `json:"env,omitempty"`
		Secrets             map[string]string  `json:"secrets,omitempty"`
		Mounts              map[string]string  `json:"mounts,omitempty"`
		Scaling             map[string]float64 `json:"scaling,omitempty"`
		MinInstances        float64            `json:"minInstances,omitempty"`
		MaxInstances        float64            `json:"maxInstances,omitempty"`
		Ports               []ServerletPort    `json:"ports,omitempty"`
		Entrypoint          Entrypoint         `json:"entrypoint,omitempty"`
		Cwd                 string             `json:"cwd,omitempty"`
		User                string             `json:"user,omitempty"`
		Networks            []string           `json:"networks,omitempty"`
		Needs               []string           `json:"needs,omitempty"`
		Healthcheck         string             `json:"healthcheck,omitempty"`
		HealthcheckInterval float64            `json:"healthcheckInterval,omitempty"`
		HealthcheckTimeout  float64            `json:"healthcheckTimeout,omitempty"`
		HealthcheckRetries  float64            `json:"healthcheckRetries,omitempty"`
		StartTimeout        float64            `json:"startTimeout,omitempty"`
		StopTimeout         float64            `json:"stopTimeout,omitempty"`
		Strategy            string             `json:"strategy,omitempty"`
		Commands            *ProjectCommands   `json:"commands,omitempty"`
	}{s.Name, s.Image, s.Cpu, s.Ram, s.WorkspaceId, s.ProjectId, s.RegionId, s.Env, s.Secrets, s.Mounts, s.Scaling, s.MinInstances, s.MaxInstances, s.Ports, s.Entrypoint, s.Cwd, s.User, s.Networks, s.Needs, s.Healthcheck, s.HealthcheckInterval, s.HealthcheckTimeout, s.HealthcheckRetries, s.StartTimeout, s.StopTimeout, s.Strategy, s.Commands})
}

// CPU is the CPU cores of a serverlet instance: a number or a string ("0.5").
type CPU float64

// UnmarshalJSON accepts a number or a string holding one.
func (c *CPU) UnmarshalJSON(data []byte) error {
	return unmarshalSize(data, (*float64)(c), utils.ParseCPU)
}

// Memory is the memory of a serverlet instance in MB: a number of MB, or a
// string with an optional unit ("512", "512M", "1.5GiB"), see utils.ParseMemoryMB.
type Memory float64

// UnmarshalJSON accepts a number of MB or a size as a string.
func (m *Memory) UnmarshalJSON(data []byte) error {
	return unmarshalSize(data, (*float64)(m), func(text string) (float64, error) {
		mb, err := utils.ParseMemoryMB(text)
		return float64(mb), err
	})
}

// unmarshalSize reads a JSON number as it is and a JSON string with parse.
func unmarshalSize(data []byte, target *float64, parse func(string) (float64, error)) error {
	var text string
	if len(data) == 0 || data[0] != '"' {
		return json.Unmarshal(data, target)
	}
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	value, err := parse(text)
	if err != nil {
		return err
	}
	*target = value
	return nil
}

// Entrypoint is the command or path that replaces the image's default start
// command. It is one command line, sent to Cloud as written (trimmed). A
// JSON/YAML array is accepted too and joined with spaces, so ["node", "server.js"]
// means "node server.js"; an item with spaces or quotes is quoted.
type Entrypoint string

// UnmarshalJSON accepts a string or an array of strings.
func (e *Entrypoint) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*e = Entrypoint(strings.TrimSpace(text))
		return nil
	}
	var parts []string
	if err := json.Unmarshal(data, &parts); err != nil {
		return fmt.Errorf("entrypoint must be a string or an array of strings")
	}
	*e = Entrypoint(utils.JoinCommand(parts))
	return nil
}

type ServerletPort struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol,omitempty"`
}

// DNSConfig represents a DNS zone and its records. DNS resources are not in
// the generated client model, so they are defined here using the API payload.
type DNSConfig struct {
	Id          string            `json:"id,omitempty"`
	WorkspaceId string            `json:"workspaceId,omitempty"`
	ProjectId   string            `json:"projectId,omitempty"`
	Name        string            `json:"name,omitempty"`
	Domain      string            `json:"domain,omitempty"`
	TTL         int               `json:"ttl,omitempty"`
	Priority    int               `json:"priority,omitempty"`
	Records     []DNSRecordConfig `json:"records,omitempty"`
}

type DNSRecordConfig struct {
	Id       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	TTL      int    `json:"ttl"`
	Priority int    `json:"priority,omitempty"`
}

func (d DNSConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Domain   string            `json:"domain,omitempty"`
		Name     string            `json:"name,omitempty"`
		TTL      int               `json:"ttl"`
		Priority int               `json:"priority"`
		Records  []DNSRecordConfig `json:"records,omitempty"`
	}{d.Domain, d.Name, d.TTL, d.Priority, d.Records})
}

func (d DNSRecordConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Value    string `json:"value"`
		TTL      int    `json:"ttl"`
		Priority int    `json:"priority"`
	}{d.Name, d.Type, d.Value, d.TTL, d.Priority})
}

// ProxyConfig and CronConfig are the generated API models. They need no
// project-config-specific adjustment, so aliases retain every API field
// without duplicating the generated definitions.
type ProxyConfig api.Proxy

const (
	defaultProxyPort     = 80
	defaultProxyType     = api.ProxyTypeHttp
	defaultProxyStrategy = api.ProxyStrategyRoundRobin
)

// UnmarshalJSON starts from the API defaults, so a proxy that leaves out a
// setting that defaults to true (preserveHeaders, preserveHost, preservePath,
// preserveQuery, verifyTls) keeps it instead of silently turning it off.
func (p *ProxyConfig) UnmarshalJSON(data []byte) error {
	type plain api.Proxy
	proxy := plain{PreserveHeaders: true, PreserveHost: true, PreservePath: true, PreserveQuery: true, VerifyTls: true}
	if err := json.Unmarshal(data, &proxy); err != nil {
		return err
	}
	*p = ProxyConfig(proxy)
	return nil
}

// MarshalJSON omits API defaults while retaining explicit overrides.
func (p ProxyConfig) MarshalJSON() ([]byte, error) {
	differentBool := func(value, defaultValue bool) *bool {
		if value == defaultValue {
			return nil
		}
		return &value
	}
	port := p.Port
	if port == defaultProxyPort {
		port = 0
	}
	var typeName api.ProxyType
	if p.Type != nil && *p.Type != defaultProxyType {
		typeName = *p.Type
	}
	var strategy api.ProxyStrategy
	if p.Strategy != nil && *p.Strategy != defaultProxyStrategy {
		strategy = *p.Strategy
	}
	return json.Marshal(struct {
		Domain          string            `json:"domain,omitempty"`
		Type            api.ProxyType     `json:"type,omitempty"`
		Target          string            `json:"target,omitempty"`
		Port            float64           `json:"port,omitempty"`
		EnforceHttps    *bool             `json:"enforceHttps,omitempty"`
		FollowRedirects *bool             `json:"followRedirects,omitempty"`
		PreserveHeaders *bool             `json:"preserveHeaders,omitempty"`
		PreserveHost    *bool             `json:"preserveHost,omitempty"`
		PreservePath    *bool             `json:"preservePath,omitempty"`
		PreserveQuery   *bool             `json:"preserveQuery,omitempty"`
		VerifyTls       *bool             `json:"verifyTls,omitempty"`
		Strategy        api.ProxyStrategy `json:"strategy,omitempty"`
		Variant         *api.ProxyVariant `json:"variant,omitempty"`
		RegionId        string            `json:"regionId,omitempty"`
		Rules           []api.Rule        `json:"rules,omitempty"`
	}{p.Domain, typeName, p.Target, port, differentBool(p.EnforceHttps, false), differentBool(p.FollowRedirects, false), differentBool(p.PreserveHeaders, true), differentBool(p.PreserveHost, true), differentBool(p.PreservePath, true), differentBool(p.PreserveQuery, true), differentBool(p.VerifyTls, true), strategy, p.Variant, p.RegionId, p.Rules})
}

// NetworkConfig is a private network that serverlets can join through their
// "networks" field. The generated API types do not include the Network
// model, so it is defined here using the API payload.
type NetworkConfig struct {
	Id          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	WorkspaceId string `json:"workspaceId,omitempty"`
	ProjectId   string `json:"projectId,omitempty"`
	RegionId    string `json:"regionId,omitempty"`
	Ipv4        string `json:"ipv4,omitempty"`
	Ipv6        string `json:"ipv6,omitempty"`
	Internal    *bool  `json:"internal,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// StorageConfig and CronConfig are the generated API models. Their timestamps
// are not pointers, which encoding/json cannot omit; MarshalJSON drops the zero ones so a pulled config does not
// fill up with "0001-01-01T00:00:00Z" and a deploy never sends them.
type StorageConfig api.Storage
type CronConfig api.Cron

func (s StorageConfig) MarshalJSON() ([]byte, error) { return marshalWithoutZeroTimes(api.Storage(s)) }
func (c CronConfig) MarshalJSON() ([]byte, error)    { return marshalWithoutZeroTimes(api.Cron(c)) }

var timestampFields = []string{"createdAt", "updatedAt", "startedAt"}

func marshalWithoutZeroTimes(value interface{}) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	for _, field := range timestampFields {
		var stamp time.Time
		if raw, ok := object[field]; ok && json.Unmarshal(raw, &stamp) == nil && stamp.IsZero() {
			delete(object, field)
		}
	}
	return json.Marshal(object)
}

// ToJSON serializes this project config as indented futrou.json content.
func (cfg *Config) ToJSON() ([]byte, error) {
	return json.MarshalIndent(cfg, "", "  ")
}

// ToJS serializes this project config as an ESM default export suitable for a
// futrou.mjs or futrou.ts config file.
func (cfg *Config) ToJS() (string, error) {
	data, err := cfg.ToJSON()
	if err != nil {
		return "", err
	}
	return "export default " + string(data) + ";\n", nil
}

// ToJSONSchema returns the generated project JSON Schema with its public ID.
func (cfg *Config) ToJSONSchema() map[string]interface{} {
	schema := validators.ConfigValidator.ToJSONSchema()
	schema["$id"] = constants.ProjectConfigSchemaURL
	if properties, ok := schema["properties"].(map[string]interface{}); ok {
		// Each collection is a list, or an object keyed by name.
		for collection := range keyedCollections {
			list, ok := properties[collection].(map[string]interface{})
			if !ok {
				continue
			}
			item, _ := list["items"].(map[string]interface{})
			keyed := map[string]interface{}{
				"type":                 "object",
				"description":          "The same items as an object whose keys are the " + keyedCollections[collection] + "s.",
				"additionalProperties": item,
			}
			properties[collection] = map[string]interface{}{
				"description": list["description"],
				"oneOf":       []interface{}{list, keyed},
			}
			delete(list, "description")
		}
		properties["locks"] = map[string]interface{}{
			"description":          "CLI-maintained opaque resource lock fingerprints.",
			"type":                 "object",
			"additionalProperties": map[string]interface{}{"type": "string"},
		}
	}
	return schema
}

// Scope is the workspace and project IDs the last Pull resolved, "" before one.
// New resources are created in them: the API refuses a create without one.
func (cfg *Config) Scope() (workspaceID, projectID string) {
	return cfg.pulledWorkspaceID, cfg.pulledProjectID
}

// expandedRelations are the objects the API embeds next to the ID of a related resource.
var expandedRelations = []string{"cronPlan", "region", "project", "workspace"}

// Validate checks this project configuration using the shared declarative
// config validator.
func (cfg *Config) Validate() error {
	object, err := toObject(cfg)
	if err != nil {
		return err
	}
	if _, validationErrors, _ := validators.ConfigValidator.ValidateWithWarnings(object); len(validationErrors) > 0 {
		return formatValidationErrors("config", validationErrors)
	}
	return nil
}

// ErrNoFutrouConfig reports that no supported project config exists in the
// selected directory. Callers can use it to provide an empty configuration.
var ErrNoFutrouConfig = errors.New("no Futrou config found")

// keyedCollections are the collections that can be written as an object keyed
// by the resource's name instead of a list, like services in Docker Compose.
// The value is the field the key fills in: the name, or the domain for
// resources that are identified by their domain.
var keyedCollections = map[string]string{
	"networks":   "name",
	"storages":   "name",
	"serverlets": "name",
	"crons":      "name",
	"statico":    "name",
	"proxies":    "domain",
	"dns":        "domain",
}

// lockFileComment is the explanation at the top of every lock file (JSON has
// no comments, so it is a "$comment" key).
const lockFileComment = "Futrou lock file. It holds the state of this project that Futrou needs to detect renames and deletions of its services correctly, and is written by `futrou up`. Commit it together with the config file and do not edit it."
