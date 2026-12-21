package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"futrou-cli/src/constants"
	"futrou-cli/src/logger"
	"futrou-cli/src/utils"
	"futrou-cli/src/validators"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Load replaces cfg with the configuration found in dir, or with file when it
// is given. Without a file the first match in constants.ProjectConfigFiles
// wins (JSON, then JavaScript/TypeScript, then YAML); the format is chosen by
// the extension and read by LoadJSON, LoadJS or LoadYAML. It returns the path
// that was loaded.
func (cfg *Config) Load(dir, file string) (string, error) {
	return cfg.LoadProject(dir, file, "")
}

// LoadProject is Load for a named project. Without a file it first looks for
// futrou.<project>.json (and the other formats, in the usual order), so one
// directory can hold several projects (futrou.dev.json, futrou.prod.json).
// When no such file exists it falls back to the default config and the config
// is renamed to the project; a project file that names no project of its own
// is named after the project too. With an empty project the default
// discovery applies: futrou.* and then a Docker Compose file.
func (cfg *Config) LoadProject(dir, file, project string) (string, error) {
	if project != "" {
		if err := ValidateProjectFileName(project); err != nil {
			return "", err
		}
	}
	path, projectFile, err := findProjectConfig(dir, file, project)
	if err != nil {
		return "", err
	}
	loaded := &Config{}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		err = loaded.LoadJSON(path)
	case ".js", ".cjs", ".mjs", ".ts":
		err = loaded.LoadJS(path)
	case ".yaml", ".yml":
		if IsComposeFile(path) {
			err = loaded.LoadCompose(path)
		} else {
			err = loaded.LoadYAML(path)
		}
	default:
		err = fmt.Errorf("unsupported config file %s", path)
	}
	if err != nil {
		return "", err
	}
	if project != "" && (!projectFile || loaded.Project == "") {
		loaded.Project = project
	}
	// The locks live next to the config, in <config>.lock; one still written
	// into the config itself by an older CLI is used until there is such a file.
	if lock, ok, err := ReadLock(path); err != nil {
		return "", err
	} else if ok {
		loaded.Locks = lock.Locks
		loaded.lockedWorkspace, loaded.lockedProject = lock.Workspace, lock.Project
	}
	*cfg = *loaded
	return path, nil
}

// ValidateProjectFileName rejects project names that cannot be part of a
// config file name.
func ValidateProjectFileName(project string) error {
	if project == "" || strings.ContainsAny(project, `/\`) || strings.Contains(project, "..") || strings.HasPrefix(project, ".") {
		return fmt.Errorf("invalid project name %q for a config file name", project)
	}
	return nil
}

// LoadJSON replaces cfg with the configuration in the JSON file at path,
// validating it first.
func (cfg *Config) LoadJSON(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return cfg.loadDocument(path, raw)
}

// LoadJS replaces cfg with the configuration exported by the .js, .cjs, .mjs
// or .ts file at path, which is evaluated with node, bun or deno.
func (cfg *Config) LoadJS(path string) error {
	raw, err := evaluateJSConfig(path)
	if err != nil {
		return err
	}
	return cfg.loadDocument(path, raw)
}

// LoadYAML replaces cfg with the configuration in the YAML file at path. The
// document is converted to its JSON equivalent and then validated and loaded
// exactly like a JSON config.
func (cfg *Config) LoadYAML(path string) error {
	raw, err := yamlFileToJSON(path)
	if err != nil {
		return err
	}
	return cfg.loadDocument(path, raw)
}

// normalizeKeyedCollections turns every collection written as an object into
// the equivalent list: each key becomes the item's name (or domain), unless
// the item sets it itself (a dns zone also gets its name). Items are ordered by key. Anything that is not an
// object is left for the validators to reject.
func normalizeKeyedCollections(object map[string]interface{}) {
	for collection, field := range keyedCollections {
		keyed, ok := object[collection].(map[string]interface{})
		if !ok {
			continue
		}
		keys := make([]string, 0, len(keyed))
		for key := range keyed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		items := make([]interface{}, 0, len(keys))
		for _, key := range keys {
			switch value := keyed[key].(type) {
			case nil:
				item := map[string]interface{}{field: key}
				if collection == "dns" {
					item["name"] = key
				}
				items = append(items, item)
			case map[string]interface{}:
				item := make(map[string]interface{}, len(value)+1)
				for k, v := range value {
					item[k] = v
				}
				if text, _ := item[field].(string); text == "" {
					item[field] = key
				}
				if collection == "dns" {
					// A zone has both a domain and a name; fill in the one that is missing.
					if text, _ := item["name"].(string); text == "" {
						item["name"] = item["domain"]
					}
				}
				items = append(items, item)
			default:
				items = append(items, value) // not an object: the validators report it
			}
		}
		object[collection] = items
	}
}

// loadDocument validates a JSON document and decodes it into cfg. path is
// only used in error messages.
func (cfg *Config) loadDocument(path string, raw []byte) error {
	var object map[string]interface{}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	normalizeStaticoInclude(object, includeOrders(path, raw))
	normalizeKeyedCollections(object)
	// Validators work with float64; normalize JSON numbers after preserving the
	// strict decode above, so 1.2 cannot silently become an integer.
	plain, err := json.Marshal(object)
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	if err := json.Unmarshal(plain, &object); err != nil {
		return err
	}
	if _, validationErrors, warnings := validators.ConfigValidator.ValidateWithWarnings(object); len(validationErrors) > 0 {
		return formatValidationErrors(path, validationErrors)
	} else {
		emitValidationWarnings(warnings)
	}
	var loaded Config
	if err := json.Unmarshal(plain, &loaded); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	*cfg = loaded
	return nil
}

// includeOrders reads the order of the keys of every statico "include" object
// straight from the file: decoding into a map forgets it, and the order is what
// the rules mean. A website is identified by its key (keyed form) or "#<index>"
// (list form). YAML is read from the file itself, JSON and JS from raw.
func includeOrders(path string, raw []byte) map[string][]string {
	if ext := strings.ToLower(filepath.Ext(path)); ext == ".yaml" || ext == ".yml" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		return yamlIncludeOrders(data)
	}
	return jsonIncludeOrders(raw)
}

func jsonIncludeOrders(raw []byte) map[string][]string {
	orders := map[string][]string{}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return orders
	}
	section := bytes.TrimSpace(top["statico"])
	includeKeys := func(item json.RawMessage) []string {
		var fields map[string]json.RawMessage
		if json.Unmarshal(item, &fields) != nil {
			return nil
		}
		keys, _ := utils.OrderedKeys(bytes.TrimSpace(fields["include"]))
		return keys
	}
	switch {
	case len(section) > 0 && section[0] == '{':
		var items map[string]json.RawMessage
		if json.Unmarshal(section, &items) == nil {
			for key, item := range items {
				orders[key] = includeKeys(item)
			}
		}
	case len(section) > 0 && section[0] == '[':
		var items []json.RawMessage
		if json.Unmarshal(section, &items) == nil {
			for i, item := range items {
				orders[fmt.Sprintf("#%d", i)] = includeKeys(item)
			}
		}
	}
	return orders
}

func yamlIncludeOrders(data []byte) map[string][]string {
	orders := map[string][]string{}
	var document yaml.Node
	if yaml.Unmarshal(data, &document) != nil || len(document.Content) == 0 {
		return orders
	}
	field := func(mapping *yaml.Node, name string) *yaml.Node {
		if mapping == nil || mapping.Kind != yaml.MappingNode {
			return nil
		}
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value == name {
				return mapping.Content[i+1]
			}
		}
		return nil
	}
	includeKeys := func(item *yaml.Node) []string {
		include := field(item, "include")
		if include == nil || include.Kind != yaml.MappingNode {
			return nil
		}
		var keys []string
		for i := 0; i+1 < len(include.Content); i += 2 {
			keys = append(keys, include.Content[i].Value)
		}
		return keys
	}
	section := field(document.Content[0], "statico")
	if section == nil {
		return orders
	}
	switch section.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(section.Content); i += 2 {
			orders[section.Content[i].Value] = includeKeys(section.Content[i+1])
		}
	case yaml.SequenceNode:
		for i, item := range section.Content {
			orders[fmt.Sprintf("#%d", i)] = includeKeys(item)
		}
	}
	return orders
}

// normalizeStaticoInclude turns every include written as an object into the
// equivalent array of one-key objects, in the order of the file, so the order
// survives the unordered maps the document goes through. A key the order lacks
// (it should not happen) goes last, sorted.
func normalizeStaticoInclude(object map[string]interface{}, orders map[string][]string) {
	convert := func(id string, item interface{}) {
		site, ok := item.(map[string]interface{})
		if !ok {
			return
		}
		include, ok := site["include"].(map[string]interface{})
		if !ok {
			return
		}
		var keys []string
		seen := map[string]bool{}
		for _, key := range orders[id] {
			if _, present := include[key]; present && !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
		var rest []string
		for key := range include {
			if !seen[key] {
				rest = append(rest, key)
			}
		}
		sort.Strings(rest)
		rules := make([]interface{}, 0, len(include))
		for _, key := range append(keys, rest...) {
			rules = append(rules, map[string]interface{}{key: include[key]})
		}
		site["include"] = rules
	}
	switch section := object["statico"].(type) {
	case map[string]interface{}:
		for key, item := range section {
			convert(key, item)
		}
	case []interface{}:
		for i, item := range section {
			convert(fmt.Sprintf("#%d", i), item)
		}
	}
}

// LoadConfig returns the configuration found by Config.Load and its path.
func LoadConfig(dir, file string) (*Config, string, error) {
	return LoadProjectConfig(dir, file, "")
}

// LoadProjectConfig returns the configuration found by Config.LoadProject and
// its path.
func LoadProjectConfig(dir, file, project string) (*Config, string, error) {
	cfg := &Config{}
	path, err := cfg.LoadProject(dir, file, project)
	if err != nil {
		return nil, "", err
	}
	// the commands resolve relative paths in the config (include) against its folder
	if abs, err := filepath.Abs(path); err == nil {
		cfg.File = abs
	}
	return cfg, path, nil
}

// findProjectConfig resolves the file to load. It reports whether the file is
// specific to the project (futrou.<project>.*), as opposed to the default
// config used as a fallback.
func findProjectConfig(dir, file, project string) (path string, projectFile bool, err error) {
	if file == "" && project != "" {
		for _, name := range constants.ProjectConfigFilesFor(project) {
			candidate := filepath.Join(dir, name)
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate, true, nil
			}
		}
	}
	path, err = findConfig(dir, file)
	return path, false, err
}

func findConfig(dir, file string) (string, error) {
	if file != "" {
		if !filepath.IsAbs(file) {
			file = filepath.Join(dir, file)
		}
		if _, err := os.Stat(file); err != nil {
			return "", fmt.Errorf("config file %s: %w", file, err)
		}
		return file, nil
	}
	for _, name := range constants.ProjectConfigFiles {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("%w (looked for: %s)", ErrNoFutrouConfig, strings.Join(constants.ProjectConfigFiles, ", "))
}

// evaluateJSConfig runs a .js, .cjs, .mjs or .ts config and returns the
// JSON document it exports.
func evaluateJSConfig(path string) ([]byte, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".js" && ext != ".cjs" && ext != ".mjs" && ext != ".ts" {
		return nil, fmt.Errorf("unsupported config file %s", path)
	}
	runtime, err := findRuntime(ext)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolving config path: %w", err)
	}
	fileURL := (&url.URL{Scheme: "file", Path: absolutePath}).String()
	// Dynamic import works for ESM and CommonJS. The config may default-export
	// an object or a sync/async function; Promise.resolve handles both forms.
	var script string
	var args []string
	if runtime.name == "deno" {
		script = `try { let m = await import(Deno.args[0]); let v = m.default; if (v === undefined) v = m; if (typeof v === 'function') v = await v(); if (v === null || typeof v !== 'object' || Array.isArray(v)) throw new Error('default export must be an object or function returning an object'); console.log(JSON.stringify(v)); } catch (e) { console.error(e.stack || e); Deno.exit(1); }`
		args = []string{"eval", "--quiet", script, fileURL}
	} else {
		script = `import(process.argv[1]).then(async m=>{let v=m.default; if(v===undefined) v=m; if(typeof v==='function') v=await v(); if(v===null||typeof v!=='object'||Array.isArray(v)) throw new Error('default export must be an object or function returning an object'); process.stdout.write(JSON.stringify(v));}).catch(e=>{console.error(e.stack||e);process.exit(1)})`
		args = []string{"-e", script, fileURL}
	}
	cmd := exec.CommandContext(ctx, runtime.path, args...)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("evaluating timed out")
	}
	if err != nil {
		return nil, fmt.Errorf("evaluating with %s: %w", runtime.name, err)
	}
	return out, nil
}

// yamlFileToJSON parses a futrou.yaml/futrou.yml file and returns the JSON
// document with the same content, so it is validated and loaded exactly like
// futrou.json.
func yamlFileToJSON(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var value interface{}
	if err := decoder.Decode(&value); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("parsing %s: file is empty", path)
		}
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	var extra interface{}
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parsing %s: multiple YAML documents are not supported", path)
	}
	converted, err := yamlToJSONValue(value)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if _, ok := converted.(map[string]interface{}); !ok {
		return nil, fmt.Errorf("parsing %s: the top level must be a mapping", path)
	}
	data, err := json.Marshal(converted)
	if err != nil {
		return nil, fmt.Errorf("converting %s to JSON: %w", path, err)
	}
	return data, nil
}

// yamlToJSONValue makes a decoded YAML value JSON-compatible: mapping keys
// must be strings, and timestamps become RFC 3339 strings.
func yamlToJSONValue(value interface{}) (interface{}, error) {
	switch v := value.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for key, item := range v {
			converted, err := yamlToJSONValue(item)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			out[key] = converted
		}
		return out, nil
	case map[interface{}]interface{}:
		for key := range v {
			return nil, fmt.Errorf("mapping key %v must be a string", key)
		}
		return map[string]interface{}{}, nil
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, item := range v {
			converted, err := yamlToJSONValue(item)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			out[i] = converted
		}
		return out, nil
	case time.Time:
		return v.Format(time.RFC3339), nil
	default:
		return v, nil
	}
}

type jsRuntime struct {
	name string
	path string
}

func findRuntime(extension string) (jsRuntime, error) {
	if extension == ".ts" {
		if bun, err := exec.LookPath("bun"); err == nil {
			return jsRuntime{name: "bun", path: bun}, nil
		}
		if deno, err := exec.LookPath("deno"); err == nil {
			return jsRuntime{name: "deno", path: deno}, nil
		}
		return jsRuntime{}, fmt.Errorf("requires bun or deno to evaluate TypeScript config (neither found in PATH)")
	}
	if node, err := exec.LookPath("node"); err == nil {
		return jsRuntime{name: "node", path: node}, nil
	}
	if bun, err := exec.LookPath("bun"); err == nil {
		return jsRuntime{name: "bun", path: bun}, nil
	}
	if deno, err := exec.LookPath("deno"); err == nil {
		return jsRuntime{name: "deno", path: deno}, nil
	}
	return jsRuntime{}, fmt.Errorf("requires node, bun, or deno to evaluate executable config (none found in PATH)")
}

func toObject(cfg *Config) (map[string]interface{}, error) {
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	var object map[string]interface{}
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	return object, nil
}

// formatValidationErrors retains every error returned by ConfigValidator and
// sorts fields so CLI output is stable and easy to act on.
func formatValidationErrors(path string, validationErrors map[string]string) error {
	fields := make([]string, 0, len(validationErrors))
	for field := range validationErrors {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	lines := make([]string, 0, len(fields))
	for _, field := range fields {
		lines = append(lines, fmt.Sprintf("  %s: %s", field, validationErrors[field]))
	}
	return fmt.Errorf("validating %s:\n%s", path, strings.Join(lines, "\n"))
}

func emitValidationWarnings(warnings []string) {
	for _, warning := range warnings {
		logger.Warn("%s", warning)
	}
}
