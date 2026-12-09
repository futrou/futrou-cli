package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"futrou-cli/src/statico"
	"futrou-cli/src/utils"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"futrou-cli/src/api"
	"futrou-cli/src/constants"
	"futrou-cli/src/logger"
)

func TestLoadConfigPrefersJSONAndValidates(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "futrou.json")
	if err := os.WriteFile(jsonPath, []byte(`{"serverlets":[{"name":"api","image":"example/api","cpu": 0.5}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "futrou.js"), []byte("throw new Error('must not run')"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, path, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if path != jsonPath || len(cfg.Serverlets) != 1 || cfg.Serverlets[0].Name != "api" {
		t.Fatalf("unexpected config: %#v (%s)", cfg, path)
	}

	if err := os.WriteFile(jsonPath, []byte(`{"serverlets":[{"name":"api","projectId":123}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	_, _, err = LoadConfig(dir, "")
	if err == nil || !strings.Contains(err.Error(), "must be a string") {
		t.Fatalf("expected string validation error, got %v", err)
	}
}

func TestLoadConfigEndToEndFromDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "futrou.json")
	data := `{
  "$schema": "https://futrou.com/futrou.schema.json",
  "workspace": "acme",
  "project": "website",
  "serverlets": [{"name":"web","image":"nginx:latest","cpu": 0.5}],
  "dns": [{"name":"example.com","domain":"example.com","ttl":300,"priority":10}],
  "proxies": [{"domain":"example.com","type":"http","target":"web:8080","port":443}],
  "storages": [{"name":"uploads"}],
  "crons": [{"name":"cleanup"}]
}`
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, loadedPath, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatalf("loading disk config: %v", err)
	}
	if loadedPath != path {
		t.Fatalf("loaded %s, want %s", loadedPath, path)
	}
	if cfg.Schema != "https://futrou.com/futrou.schema.json" || cfg.Workspace != "acme" || cfg.Project != "website" {
		t.Fatalf("unexpected selectors: %#v", cfg)
	}
	if len(cfg.Serverlets) != 1 || cfg.Serverlets[0].Name != "web" || cfg.Serverlets[0].Cpu != 0.5 {
		t.Fatalf("serverlets were not decoded: %#v", cfg.Serverlets)
	}
	if len(cfg.DNS) != 1 || cfg.DNS[0].Domain != "example.com" || cfg.DNS[0].TTL != 300 || cfg.DNS[0].Priority != 10 {
		t.Fatalf("dns was not decoded: %#v", cfg.DNS)
	}
	if len(cfg.Proxies) != 1 || cfg.Proxies[0].Port != 443 || len(cfg.Storages) != 1 || len(cfg.Crons) != 1 {
		t.Fatalf("resource collections were not decoded: %#v", cfg)
	}
}

func TestSaveConfig(t *testing.T) {
	dir := t.TempDir()
	path, err := SaveConfig(dir, "", &Config{Proxies: []ProxyConfig{{Domain: "example.com", Port: 443}}})
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "futrou.json") {
		t.Fatalf("saved to %s", path)
	}
	if _, _, err := LoadConfig(dir, ""); err != nil {
		t.Fatal(err)
	}
}

func TestConfigSerializers(t *testing.T) {
	cfg := &Config{Schema: "https://futrou.com/futrou.schema.json", Project: "website"}
	jsonData, err := cfg.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jsonData), `"project": "website"`) {
		t.Fatalf("unexpected JSON: %s", jsonData)
	}
	js, err := cfg.ToJS()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(js, "export default {") || !strings.Contains(js, `"project": "website"`) {
		t.Fatalf("unexpected JS: %s", js)
	}
	schema := cfg.ToJSONSchema()
	if schema["$id"] != "https://futrou.com/futrou.schema.json" {
		t.Fatalf("unexpected schema ID: %v", schema["$id"])
	}
}

func TestLoadConfigExecutesDefaultExportFunction(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not available")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "futrou.mjs")
	source := `export default async () => ({ serverlets: [{ name: "api", image: "example/api", cpu: 0.5 }] })`
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, loadedPath, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if loadedPath != path || len(cfg.Serverlets) != 1 || cfg.Serverlets[0].Image != "example/api" {
		t.Fatalf("unexpected config: %#v (%s)", cfg, loadedPath)
	}
}

func TestLoadConfigIncludesAllValidationErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "futrou.json")
	content := `{"workspace":123,"project":456,"serverlets":"invalid","proxies":[{"port":0}]}`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	_, _, err := LoadConfig(dir, "")
	if err == nil {
		t.Fatal("expected validation error")
	}
	for _, field := range []string{"workspace:", "project:", "serverlets:", "proxies:"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("expected %q in validation output: %v", field, err)
		}
	}
}

func TestLoadConfigLogsUnexpectedKeysAsWarnings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"projec":"typo"}`), 0644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	logger.SetOutput(&output, &output)
	logger.SetLogFormat("text")
	logger.SetLogLevel("warn")
	t.Cleanup(func() {
		logger.SetOutput(os.Stdout, os.Stderr)
		logger.SetLogFormat("plain")
		logger.SetLogLevel("info")
	})

	if _, _, err := LoadConfig(dir, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "WARN") || !strings.Contains(output.String(), `found unexpected key "projec"`) {
		t.Fatalf("expected logger warning, got %q", output.String())
	}
}

func TestLoadConfigAcceptsServerletEntrypointAndTemplateMetadata(t *testing.T) {
	dir := t.TempDir()
	content := `{
  "template": {"title": "Node.js", "category": "Starters"},
  "serverlets": [
    {"name": "web", "image": "node:22-alpine", "entrypoint": ["node", "-e", "console.log(1)"], "cwd": "/app", "ports": [{"port": 3000}]}
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	logger.SetOutput(&output, &output)
	logger.SetLogFormat("text")
	logger.SetLogLevel("warn")
	t.Cleanup(func() {
		logger.SetOutput(os.Stdout, os.Stderr)
		logger.SetLogFormat("plain")
		logger.SetLogLevel("info")
	})

	cfg, _, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "unexpected key") {
		t.Fatalf("template metadata and entrypoint must not warn, got %q", output.String())
	}
	if len(cfg.Serverlets) != 1 || cfg.Serverlets[0].Entrypoint != "node -e console.log(1)" || cfg.Serverlets[0].Cwd != "/app" {
		t.Fatalf("entrypoint/cwd were not decoded: %#v", cfg.Serverlets)
	}
	if cfg.Template["title"] != "Node.js" {
		t.Fatalf("template metadata was not decoded: %#v", cfg.Template)
	}

	// Entrypoint must survive the round trip the deployer uses to build payloads.
	data, err := json.Marshal(cfg.Serverlets[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"entrypoint":"node -e console.log(1)"`) || !strings.Contains(string(data), `"cwd":"/app"`) {
		t.Fatalf("entrypoint/cwd missing from serialized serverlet: %s", data)
	}
}

func TestLoadConfigAcceptsNetworksAndServerletNetworks(t *testing.T) {
	dir := t.TempDir()
	data := `{
  "networks": [{"name":"backend","ipv4":"10.0.0.0/24","internal":true}],
  "serverlets": [{"name":"web","image":"nginx","networks":["backend"],"ports":[{"port":8080,"protocol":"tcp"}]}]
}`
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Networks) != 1 || cfg.Networks[0].Ipv4 != "10.0.0.0/24" || cfg.Networks[0].Internal == nil || !*cfg.Networks[0].Internal {
		t.Fatalf("unexpected networks: %#v", cfg.Networks)
	}
	if got := cfg.Serverlets[0].Networks; len(got) != 1 || got[0] != "backend" {
		t.Fatalf("unexpected serverlet networks: %#v", got)
	}
	out, err := cfg.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"networks"`) || !strings.Contains(string(out), `"backend"`) {
		t.Fatalf("networks must survive serialization: %s", out)
	}
}

func TestLoadConfigRejectsInvalidResources(t *testing.T) {
	for name, data := range map[string]string{
		"duplicate serverlet":    `{"serverlets":[{"name":"web"},{"name":"web"}]}`,
		"unnamed network":        `{"networks":[{"ipv4":"10.0.0.0/24"}]}`,
		"bad port":               `{"serverlets":[{"name":"web","ports":[{"port":0}]}]}`,
		"network list not names": `{"serverlets":[{"name":"web","networks":[7]}]}`,
		"bad env value":          `{"serverlets":[{"name":"web","env":{"A":1}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadConfig(dir, ""); err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}
}

func TestConfigValidate(t *testing.T) {
	valid := &Config{Serverlets: []ServerletConfig{{Serverlet: api.Serverlet{Name: "web", Image: "nginx"}}}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	invalid := &Config{Serverlets: []ServerletConfig{{Serverlet: api.Serverlet{Image: "nginx"}}}}
	if err := invalid.Validate(); err == nil {
		t.Fatal("expected an error for an unnamed serverlet")
	}
}

// fakeAPI answers GET requests from a path-to-response table.
type fakeAPI map[string]interface{}

func (f fakeAPI) RequestInto(method, path string, body interface{}, v interface{}) (int, error) {
	response, ok := f[strings.SplitN(path, "?", 2)[0]]
	if !ok {
		return 404, fmt.Errorf("not found: %s", path)
	}
	data, _ := json.Marshal(response)
	return 200, json.Unmarshal(data, v)
}

func TestResolveProject(t *testing.T) {
	client := fakeAPI{
		"/v2/workspaces": []map[string]interface{}{{"id": "ws-1", "name": "acme"}},
		"/v2/projects":   []map[string]interface{}{{"id": "proj-1", "name": "demo"}, {"id": "proj-2", "name": "other"}},
	}
	project, err := (&Config{Workspace: "acme", Project: "demo"}).ResolveProject(client)
	if err != nil || project.Id != "proj-1" {
		t.Fatalf("project = %#v, err = %v", project, err)
	}
	project, err = (&Config{Workspace: "acme", Project: "proj-2"}).ResolveProject(client)
	if err != nil || project.Name != "other" {
		t.Fatalf("lookup by ID: project = %#v, err = %v", project, err)
	}
	for name, cfg := range map[string]*Config{
		"no project":        {Workspace: "acme"},
		"no workspace":      {Project: "demo"},
		"unknown project":   {Workspace: "acme", Project: "missing"},
		"unknown workspace": {Workspace: "nope", Project: "demo"},
		"nil config":        nil,
	} {
		if _, err := cfg.ResolveProject(client); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestPullIncludesNetworksAndLocks(t *testing.T) {
	client := fakeAPI{
		"/v2/workspaces":      []map[string]interface{}{{"id": "ws-1", "name": "acme"}},
		"/v2/projects":        []map[string]interface{}{{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}},
		"/v2/workspaces/ws-1": map[string]interface{}{"id": "ws-1", "name": "acme"},
		"/v2/networks":        []map[string]interface{}{{"id": "net-1", "name": "backend", "ipv4": "10.0.0.0/24"}},
		"/v2/serverlets":      []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx", "networks": []string{"backend"}}},
		"/v2/dns":             []map[string]interface{}{},
		"/v2/proxies":         []map[string]interface{}{},
		"/v2/storages":        []map[string]interface{}{},
		"/v2/crons":           []map[string]interface{}{},
		"/v2/staticos":        []map[string]interface{}{},
	}
	cfg := &Config{Workspace: "acme", Project: "demo"}
	if err := cfg.Pull(client, ""); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Networks) != 1 || cfg.Networks[0].Name != "backend" {
		t.Fatalf("unexpected networks: %#v", cfg.Networks)
	}
	if cfg.Networks[0].Id != "" {
		t.Fatalf("IDs must not be persisted in the config: %#v", cfg.Networks[0])
	}
	if cfg.Locks["networks.backend"] != LockHash("net-1") || cfg.Locks["serverlets.web"] != LockHash("sl-1") {
		t.Fatalf("unexpected locks: %#v", cfg.Locks)
	}
	if got := cfg.Serverlets[0].Networks; len(got) != 1 || got[0] != "backend" {
		t.Fatalf("serverlet networks must round-trip: %#v", got)
	}
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfigReadsYAMLAndYML(t *testing.T) {
	const doc = `
workspace: acme
project: website
networks:
  - name: backend
    internal: true
serverlets:
  - name: web
    image: nginx:latest
    env:
      PORT: "8080"
    ports:
      - port: 8080
        protocol: tcp
    networks: [backend]
    entrypoint: [node, server.js] # an array is joined with spaces
dns:
  - domain: example.com
    records:
      - {name: "@", type: MX, value: mail.example.com, ttl: 3600, priority: 10}
`
	for _, name := range []string{"futrou.yaml", "futrou.yml"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeFile(t, dir, name, doc)
			cfg, loaded, err := LoadConfig(dir, "")
			if err != nil {
				t.Fatal(err)
			}
			if loaded != path || cfg.Workspace != "acme" || cfg.Project != "website" {
				t.Fatalf("unexpected config %#v from %s", cfg, loaded)
			}
			web := cfg.Serverlets[0]
			if web.Env["PORT"] != "8080" || web.Ports[0].Port != 8080 || web.Networks[0] != "backend" || web.Entrypoint != "node server.js" {
				t.Fatalf("unexpected serverlet: %#v", web)
			}
			if cfg.Networks[0].Internal == nil || !*cfg.Networks[0].Internal {
				t.Fatalf("unexpected network: %#v", cfg.Networks[0])
			}
			if record := cfg.DNS[0].Records[0]; record.Name != "@" || record.Priority != 10 || record.TTL != 3600 {
				t.Fatalf("unexpected record: %#v", record)
			}
		})
	}
}

func TestLoadConfigYAMLIsValidatedLikeJSON(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.yaml", "serverlets:\n  - name: web\n    ports:\n      - port: 70000\n    env:\n      PORT: 8080\n")
	_, _, err := LoadConfig(dir, "")
	if err == nil || !strings.Contains(err.Error(), "serverlets") {
		t.Fatalf("expected a validation error, got %v", err)
	}
}

func TestLoadConfigRejectsInvalidYAML(t *testing.T) {
	for name, content := range map[string]string{
		"empty file":         "",
		"only a comment":     "# nothing here\n",
		"top-level list":     "- name: web\n",
		"top-level scalar":   "just text\n",
		"multiple documents": "workspace: a\n---\nworkspace: b\n",
		"syntax error":       "serverlets: [unclosed\n",
		"duplicate key":      "workspace: a\nworkspace: b\n",
		"non-string key":     "serverlets:\n  - name: web\n    env:\n      ? [a]\n      : b\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "futrou.yml", content)
			_, _, err := LoadConfig(dir, "")
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), "futrou.yml") {
				t.Fatalf("the error should name the file: %v", err)
			}
		})
	}
}

func TestLoadConfigYAMLTimestampsBecomeStrings(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.yaml", "crons:\n  - name: nightly\n    createdAt: 2026-01-02T03:04:05Z\n")
	cfg, _, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Crons[0].CreatedAt.UTC().Format("2006-01-02T15:04:05Z"); got != "2026-01-02T03:04:05Z" {
		t.Fatalf("createdAt = %s", got)
	}
}

func TestLoadConfigDiscoveryOrder(t *testing.T) {
	order := []string{"futrou.json", "futrou.js", "futrou.cjs", "futrou.mjs", "futrou.ts", "futrou.yaml", "futrou.yml", "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}
	dir := t.TempDir()
	for _, name := range order {
		writeFile(t, dir, name, "")
	}
	for _, want := range order {
		path, err := findConfig(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(path) != want {
			t.Fatalf("found %s, want %s", filepath.Base(path), want)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := findConfig(dir, ""); !errors.Is(err, ErrNoFutrouConfig) {
		t.Fatalf("expected ErrNoFutrouConfig, got %v", err)
	}
}

func TestLoadConfigJSONWinsOverYAML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.yaml", "project: from-yaml\n")
	writeFile(t, dir, "futrou.json", `{"project":"from-json"}`)
	cfg, _, err := LoadConfig(dir, "")
	if err != nil || cfg.Project != "from-json" {
		t.Fatalf("project = %v, err = %v", cfg, err)
	}
	cfg, _, err = LoadConfig(dir, "futrou.yaml")
	if err != nil || cfg.Project != "from-yaml" {
		t.Fatalf("an explicit file must be honored: %v, err = %v", cfg, err)
	}
}

// loadExample loads one of the files in the examples folder.
func loadExample(t *testing.T, name string) map[string]interface{} {
	t.Helper()
	cfg, _, err := LoadConfig("../../examples", name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	object, err := toObject(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return object
}

func TestExamplesAreValidAndEquivalent(t *testing.T) {
	jsonExample := loadExample(t, "futrou.json")
	for _, resource := range []string{"networks", "storages", "serverlets", "proxies", "dns", "crons"} {
		if items, _ := jsonExample[resource].([]interface{}); len(items) == 0 {
			t.Errorf("the example should demonstrate %s", resource)
		}
	}
	if !reflect.DeepEqual(loadExample(t, "futrou.yaml"), jsonExample) {
		t.Error("examples/futrou.yaml must be equivalent to examples/futrou.json")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Log("node not found; skipping examples/futrou.mjs")
		return
	}
	if !reflect.DeepEqual(loadExample(t, "futrou.mjs"), jsonExample) {
		t.Error("examples/futrou.mjs must be equivalent to examples/futrou.json")
	}
}

func TestExamplesUseEveryServerletOption(t *testing.T) {
	serverlet := map[string]interface{}{}
	for _, item := range loadExample(t, "futrou.json")["serverlets"].([]interface{}) {
		if item.(map[string]interface{})["name"] == "web" {
			serverlet = item.(map[string]interface{})
		}
	}
	for _, key := range []string{"name", "image", "cpu", "ram", "regionId", "env", "mounts", "ports", "networks", "entrypoint", "cwd",
		"user", "needs", "healthcheck", "healthcheckInterval", "healthcheckTimeout", "healthcheckRetries", "startTimeout", "stopTimeout",
		"minInstances", "maxInstances", "scaling", "strategy", "secrets"} {
		if _, ok := serverlet[key]; !ok {
			t.Errorf("examples/futrou.json should set serverlet option %q", key)
		}
	}
}

func TestEntrypointAcceptsStringOrArray(t *testing.T) {
	for name, tc := range map[string]struct{ json, want string }{
		"string":          {`"node server.js"`, "node server.js"},
		"path":            {`"/usr/local/bin/start"`, "/usr/local/bin/start"},
		"array is joined": {`["node", "-e", "console.log(1)"]`, "node -e console.log(1)"},
		"single item":     {`["/app/start.sh"]`, "/app/start.sh"},
		"empty array":     {`[]`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var e Entrypoint
			if err := json.Unmarshal([]byte(tc.json), &e); err != nil {
				t.Fatal(err)
			}
			if string(e) != tc.want {
				t.Fatalf("got %q, want %q", e, tc.want)
			}
		})
	}
	var e Entrypoint
	for _, bad := range []string{`1`, `{"a":1}`, `[1]`, `true`} {
		if err := json.Unmarshal([]byte(bad), &e); err == nil {
			t.Errorf("%s should be rejected", bad)
		}
	}
}

func TestEntrypointFromAPIArrayIsStoredAsOneString(t *testing.T) {
	client := fakeAPI{
		"/v2/workspaces":      []map[string]interface{}{{"id": "ws-1", "name": "acme"}},
		"/v2/projects":        []map[string]interface{}{{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}},
		"/v2/workspaces/ws-1": map[string]interface{}{"id": "ws-1", "name": "acme"},
		"/v2/networks":        []map[string]interface{}{},
		"/v2/serverlets":      []map[string]interface{}{{"id": "sl-1", "name": "web", "entrypoint": []string{"node", "server.js"}}},
		"/v2/dns":             []map[string]interface{}{},
		"/v2/proxies":         []map[string]interface{}{},
		"/v2/storages":        []map[string]interface{}{},
		"/v2/crons":           []map[string]interface{}{},
		"/v2/staticos":        []map[string]interface{}{},
	}
	cfg := &Config{Workspace: "acme", Project: "demo"}
	if err := cfg.Pull(client, ""); err != nil {
		t.Fatal(err)
	}
	if cfg.Serverlets[0].Entrypoint != "node server.js" {
		t.Fatalf("entrypoint = %q", cfg.Serverlets[0].Entrypoint)
	}
}

func TestConfigLoadDispatchesByExtension(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.json", `{"project":"json"}`)
	writeFile(t, dir, "b.yaml", "project: yaml\n")
	writeFile(t, dir, "c.yml", "project: yml\n")
	writeFile(t, dir, "d.txt", "project: x\n")
	for file, want := range map[string]string{"a.json": "json", "b.yaml": "yaml", "c.yml": "yml"} {
		cfg := &Config{}
		path, err := cfg.Load(dir, file)
		if err != nil || cfg.Project != want || filepath.Base(path) != file {
			t.Errorf("%s: project = %q, path = %s, err = %v", file, cfg.Project, path, err)
		}
	}
	if _, err := (&Config{}).Load(dir, "d.txt"); err == nil {
		t.Error("an unknown extension must be rejected")
	}
	if _, err := (&Config{}).Load(dir, "missing.json"); err == nil {
		t.Error("a missing file must be an error")
	}
}

func TestConfigLoadKeepsExistingConfigOnFailure(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.json", `{"serverlets":[{"name":"web"},{"name":"web"}]}`)
	cfg := &Config{Project: "keep-me"}
	if _, err := cfg.Load(dir, ""); err == nil {
		t.Fatal("expected a validation error")
	}
	if cfg.Project != "keep-me" {
		t.Fatalf("a failed load must not modify the config: %#v", cfg)
	}
}

func TestConfigLoadFormats(t *testing.T) {
	dir := t.TempDir()
	jsonPath := writeFile(t, dir, "futrou.json", `{"project":"json"}`)
	yamlPath := writeFile(t, dir, "futrou.yaml", "project: yaml\n")
	cfg := &Config{}
	if err := cfg.LoadJSON(jsonPath); err != nil || cfg.Project != "json" {
		t.Fatalf("LoadJSON: %v, %v", cfg.Project, err)
	}
	if err := cfg.LoadYAML(yamlPath); err != nil || cfg.Project != "yaml" {
		t.Fatalf("LoadYAML: %v, %v", cfg.Project, err)
	}
	if err := cfg.LoadJSON(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("LoadJSON of a missing file must fail")
	}
	if err := cfg.LoadYAML(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Error("LoadYAML of a missing file must fail")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not found; skipping LoadJS")
	}
	mjs := writeFile(t, dir, "futrou.mjs", `export default async () => ({ project: "mjs" });`)
	if err := cfg.LoadJS(mjs); err != nil || cfg.Project != "mjs" {
		t.Fatalf("LoadJS: %v, %v", cfg.Project, err)
	}
	if err := cfg.LoadJS(jsonPath); err == nil {
		t.Error("LoadJS must reject a non-JavaScript file")
	}
}

func sampleConfig(t *testing.T) *Config {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "futrou.json", `{
  "$schema": "https://futrou.com/futrou.schema.json",
  "workspace": "acme",
  "project": "demo",
  "networks": [{"name": "backend", "internal": true}],
  "serverlets": [{"name": "web", "image": "nginx:latest", "env": {"PORT": "8080", "DEBUG": "true"}, "ports": [{"port": 8080}], "networks": ["backend"], "entrypoint": "node server.js"}],
  "dns": [{"domain": "example.com", "name": "example.com", "records": [{"name": "@", "type": "MX", "value": "mail.example.com", "ttl": 3600, "priority": 10}]}]
}`)
	cfg, _, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestConfigSaveKeepsTheFormat(t *testing.T) {
	cfg := sampleConfig(t)
	dir := t.TempDir()
	for _, name := range []string{"futrou.json", "futrou.yaml", "futrou.yml", "nested/futrou.yaml"} {
		t.Run(name, func(t *testing.T) {
			path, err := cfg.Save(dir, name)
			if err != nil {
				t.Fatal(err)
			}
			if path != filepath.Join(dir, name) {
				t.Fatalf("path = %s", path)
			}
			reloaded := &Config{}
			if _, err := reloaded.Load(dir, name); err != nil {
				t.Fatalf("the saved file must load again: %v", err)
			}
			want, _ := toObject(cfg)
			got, _ := toObject(reloaded)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip changed the config:\n got %v\nwant %v", got, want)
			}
		})
	}
	data, _ := os.ReadFile(filepath.Join(dir, "futrou.json"))
	if !strings.HasPrefix(string(data), "{") {
		t.Fatalf("a .json file must hold JSON: %s", data)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "futrou.yaml"))
	if strings.HasPrefix(string(data), "{") || !strings.Contains(string(data), "\nserverlets:\n  - name: web\n") {
		t.Fatalf("a .yaml file must hold block-style YAML: %s", data)
	}
}

func TestConfigSaveDefaultsToJSON(t *testing.T) {
	dir := t.TempDir()
	path, err := sampleConfig(t).Save(dir, "")
	if err != nil || path != filepath.Join(dir, "futrou.json") {
		t.Fatalf("path = %s, err = %v", path, err)
	}
	if _, err := (*Config)(nil).Save(dir, ""); err == nil {
		t.Fatal("saving a nil config must fail")
	}
}

func TestConfigSaveYAMLQuotesAmbiguousStringsAndKeepsKeyOrder(t *testing.T) {
	data, err := sampleConfig(t).ToYAML()
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{`PORT: "8080"`, `DEBUG: "true"`, "ttl: 3600", "entrypoint: node server.js"} {
		if !strings.Contains(text, want) {
			t.Errorf("YAML should contain %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, `name: '@'`) && !strings.Contains(text, `name: "@"`) {
		t.Errorf("@ must be quoted:\n%s", text)
	}
	if strings.Index(text, "workspace:") > strings.Index(text, "serverlets:") || strings.Index(text, "name: web") > strings.Index(text, "image: nginx") {
		t.Errorf("keys should keep the JSON order:\n%s", text)
	}
}

func TestConfigSaveJSRefused(t *testing.T) {
	dir := t.TempDir()
	cfg := sampleConfig(t)
	for _, name := range []string{"futrou.js", "futrou.cjs", "futrou.mjs", "futrou.ts"} {
		path := writeFile(t, dir, name, "export default {}")
		if _, err := cfg.Save(dir, name); err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Errorf("%s: expected a not-supported error, got %v", name, err)
		}
		if err := cfg.SaveJS(path); err == nil {
			t.Errorf("SaveJS(%s) must fail", name)
		}
		if data, _ := os.ReadFile(path); string(data) != "export default {}" {
			t.Errorf("%s must not be modified, got %q", name, data)
		}
	}
}

func TestConfigSaveRejectsInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	invalid := &Config{Serverlets: []ServerletConfig{{}}}
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		if _, err := invalid.Save(dir, name); err == nil {
			t.Errorf("%s: an invalid config must not be written", name)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s must not exist", name)
		}
	}
}

func TestCanSave(t *testing.T) {
	for path, want := range map[string]bool{
		"futrou.json": true, "futrou.yaml": true, "futrou.YML": true,
		"futrou.js": false, "futrou.cjs": false, "futrou.mjs": false, "futrou.ts": false,
	} {
		if got := CanSave(path); got != want {
			t.Errorf("CanSave(%s) = %v, want %v", path, got, want)
		}
	}
}

func TestConfigRegionLoadsFromEveryFormatAndRoundTrips(t *testing.T) {
	for name, content := range map[string]string{
		"futrou.json": `{"region":"europe"}`,
		"futrou.yaml": "region: europe\n",
		"futrou.yml":  "region: europe\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, name, content)
			cfg, _, err := LoadConfig(dir, "")
			if err != nil || cfg.Region != "europe" {
				t.Fatalf("region = %q, err = %v", cfg.Region, err)
			}
			saved := t.TempDir()
			if _, err := cfg.Save(saved, name); err != nil {
				t.Fatal(err)
			}
			reloaded, _, err := LoadConfig(saved, "")
			if err != nil || reloaded.Region != "europe" {
				t.Fatalf("region after save = %q, err = %v", reloaded.Region, err)
			}
		})
	}
	dir := t.TempDir()
	writeFile(t, dir, "futrou.json", `{"region":5}`)
	if _, _, err := LoadConfig(dir, ""); err == nil {
		t.Error("a non-string region must be rejected")
	}
}

func TestPullKeepsTheConfiguredRegion(t *testing.T) {
	client := fakeAPI{
		"/v2/workspaces":      []map[string]interface{}{{"id": "ws-1", "name": "acme"}},
		"/v2/projects":        []map[string]interface{}{{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}},
		"/v2/workspaces/ws-1": map[string]interface{}{"id": "ws-1", "name": "acme"},
		"/v2/networks":        []map[string]interface{}{},
		"/v2/serverlets":      []map[string]interface{}{},
		"/v2/dns":             []map[string]interface{}{},
		"/v2/proxies":         []map[string]interface{}{},
		"/v2/storages":        []map[string]interface{}{},
		"/v2/crons":           []map[string]interface{}{},
		"/v2/staticos":        []map[string]interface{}{},
	}
	cfg := &Config{Workspace: "acme", Project: "demo", Region: "europe"}
	if err := cfg.Pull(client, ""); err != nil {
		t.Fatal(err)
	}
	if cfg.Region != "europe" {
		t.Fatalf("a pull refreshes the resources but must keep the project region, got %q", cfg.Region)
	}
}

func TestExampleSetsProjectRegion(t *testing.T) {
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		if loadExample(t, name)["region"] == "" || loadExample(t, name)["region"] == nil {
			t.Errorf("examples/%s should set the project region", name)
		}
	}
}

func TestLoadConfigYAMLRejectsNonStringKeys(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.yaml", "serverlets:\n  - name: web\n    env:\n      1: one\n")
	_, _, err := LoadConfig(dir, "")
	if err == nil || !strings.Contains(err.Error(), "futrou.yaml") {
		t.Fatalf("expected an error naming the file, got %v", err)
	}
}

func TestConfigSaveFailsWhenTheDirectoryCannotBeCreated(t *testing.T) {
	dir := t.TempDir()
	blocker := writeFile(t, dir, "blocker", "a file, not a directory")
	cfg := sampleConfig(t)
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		if _, err := cfg.Save(blocker, name); err == nil {
			t.Errorf("%s: saving below a file must fail", name)
		}
	}
}

func TestConfigSaveYAMLKeepsAllServerletRuntimeOptions(t *testing.T) {
	cfg := loadExampleConfig(t, "futrou.json")
	dir := t.TempDir()
	if _, err := cfg.Save(dir, "out.yaml"); err != nil {
		t.Fatal(err)
	}
	reloaded := &Config{}
	if _, err := reloaded.Load(dir, "out.yaml"); err != nil {
		t.Fatal(err)
	}
	want, _ := toObject(cfg)
	got, _ := toObject(reloaded)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("saving the full example as YAML changed it:\n got %v\nwant %v", got, want)
	}
	web := reloaded.Serverlets[1]
	if web.Entrypoint != "node server.js" || web.MinInstances != 1 || web.HealthcheckRetries != 3 || web.Strategy != "rolling" || web.Needs[0] != "db:healthy" {
		t.Fatalf("serverlet options were lost: %#v", web)
	}
}

func loadExampleConfig(t *testing.T, name string) *Config {
	t.Helper()
	cfg, _, err := LoadConfig("../../examples", name)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestProxyKeepsApiDefaultsWhenSettingsAreOmitted(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"proxies":[{"domain":"a.com","target":"web"}]}`), &cfg); err != nil {
		t.Fatal(err)
	}
	p := cfg.Proxies[0]
	if !p.PreserveHeaders || !p.PreserveHost || !p.PreservePath || !p.PreserveQuery || !p.VerifyTls || p.EnforceHttps || p.FollowRedirects {
		t.Fatalf("omitted settings must keep the API defaults: %#v", p)
	}
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"domain":"a.com","target":"web"}` {
		t.Fatalf("a proxy with only defaults must serialize without them: %s", out)
	}
}

func TestProxyExplicitSettingsSurviveARoundTrip(t *testing.T) {
	var cfg Config
	doc := `{"proxies":[{"domain":"a.com","preserveHost":false,"verifyTls":false,"enforceHttps":true,"followRedirects":true}]}`
	if err := json.Unmarshal([]byte(doc), &cfg); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(cfg.Proxies[0])
	var again ProxyConfig
	if err := json.Unmarshal(out, &again); err != nil {
		t.Fatal(err)
	}
	if again.PreserveHost || again.VerifyTls || !again.EnforceHttps || !again.FollowRedirects || !again.PreserveHeaders {
		t.Fatalf("round trip changed the proxy: %#v (%s)", again, out)
	}
}

func TestNeedsLoadFromEveryFormat(t *testing.T) {
	for name, content := range map[string]string{
		"futrou.json": `{"serverlets":[{"name":"db"},{"name":"web","needs":["db:healthy"]}]}`,
		"futrou.yaml": "serverlets:\n  - name: db\n  - name: web\n    needs:\n      - db:healthy\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, name, content)
			cfg, _, err := LoadConfig(dir, "")
			if err != nil || len(cfg.Serverlets[1].Needs) != 1 || cfg.Serverlets[1].Needs[0] != "db:healthy" {
				t.Fatalf("needs = %v, err = %v", cfg.Serverlets[1].Needs, err)
			}
		})
	}
	dir := t.TempDir()
	writeFile(t, dir, "futrou.yaml", "serverlets:\n  - name: web\n    needs: [db]\n")
	if _, _, err := LoadConfig(dir, ""); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("an undeclared need must be rejected, got %v", err)
	}
}

func TestNormalizeKeyedCollections(t *testing.T) {
	object := map[string]interface{}{
		"serverlets": map[string]interface{}{
			"web":     map[string]interface{}{"image": "nginx"},
			"api":     map[string]interface{}{"name": "renamed", "image": "x"},
			"nothing": nil,
		},
		"proxies":  map[string]interface{}{"example.com": map[string]interface{}{"target": "web"}, "other.com": map[string]interface{}{"domain": "set.com"}},
		"dns":      map[string]interface{}{"example.com": map[string]interface{}{"ttl": 300}},
		"networks": []interface{}{map[string]interface{}{"name": "list"}},
		"storages": map[string]interface{}{"data": "not an object"},
		"crons":    "also not a collection",
	}
	normalizeKeyedCollections(object)

	serverlets := object["serverlets"].([]interface{})
	var names []string
	for _, item := range serverlets {
		names = append(names, item.(map[string]interface{})["name"].(string))
	}
	if strings.Join(names, ",") != "renamed,nothing,web" { // ordered by key (api, nothing, web); a name inside the item wins
		t.Errorf("serverlet names = %v", names)
	}
	proxies := object["proxies"].([]interface{})
	if proxies[0].(map[string]interface{})["domain"] != "example.com" || proxies[1].(map[string]interface{})["domain"] != "set.com" {
		t.Errorf("proxies = %v (the key fills the domain unless the item sets one)", proxies)
	}
	if dns := object["dns"].([]interface{})[0].(map[string]interface{}); dns["domain"] != "example.com" || dns["name"] != "example.com" {
		t.Errorf("a keyed dns zone gets both its domain and its name: %v", dns)
	}
	if !reflect.DeepEqual(object["networks"], []interface{}{map[string]interface{}{"name": "list"}}) {
		t.Errorf("a list must be left alone: %v", object["networks"])
	}
	if !reflect.DeepEqual(object["storages"], []interface{}{"not an object"}) || object["crons"] != "also not a collection" {
		t.Errorf("non-objects are left for the validators: %v / %v", object["storages"], object["crons"])
	}
	// The key must not leak into the original value.
	if _, present := serverlets[2].(map[string]interface{})["name"]; !present {
		t.Error("items need a name")
	}
}

func TestKeyedCollectionsLoadLikeLists(t *testing.T) {
	keyed := `
networks:
  backend: {internal: true}
storages:
  data: {size: 10}
serverlets:
  web:
    image: nginx
    needs: [db:healthy]
    networks: [backend]
  db:
    image: postgres
proxies:
  example.com: {target: web, port: 8080}
dns:
  example.com:
    ttl: 300
crons:
  nightly: {schedule: "0 0 * * *"}
`
	listed := `
networks: [{name: backend, internal: true}]
storages: [{name: data, size: 10}]
serverlets:
  - {name: db, image: postgres}
  - {name: web, image: nginx, needs: ["db:healthy"], networks: [backend]}
proxies: [{domain: example.com, target: web, port: 8080}]
dns: [{domain: example.com, name: example.com, ttl: 300}]
crons: [{name: nightly, schedule: "0 0 * * *"}]
`
	dir := t.TempDir()
	keyedPath := writeFile(t, dir, "keyed.yaml", keyed)
	listPath := writeFile(t, dir, "listed.yaml", listed)
	a, b := &Config{}, &Config{}
	if err := a.LoadYAML(keyedPath); err != nil {
		t.Fatal(err)
	}
	if err := b.LoadYAML(listPath); err != nil {
		t.Fatal(err)
	}
	ao, _ := toObject(a)
	bo, _ := toObject(b)
	if !reflect.DeepEqual(ao, bo) {
		t.Fatalf("the keyed form must load as the list form:\n%v\n%v", ao, bo)
	}

	// JSON takes the keyed form too, and validation still applies to it.
	jsonPath := writeFile(t, dir, "futrou.json", `{"serverlets":{"web":{"image":"nginx"}}}`)
	c := &Config{}
	if err := c.LoadJSON(jsonPath); err != nil || c.Serverlets[0].Name != "web" {
		t.Fatalf("keyed JSON: %v, %v", c.Serverlets, err)
	}
	bad := writeFile(t, dir, "bad.json", `{"serverlets":{"web":{"ports":[{"port":0}]}}}`)
	if err := (&Config{}).LoadJSON(bad); err == nil {
		t.Fatal("keyed items must be validated")
	}
	needs := writeFile(t, dir, "needs.json", `{"serverlets":{"web":{"needs":["ghost"]}}}`)
	if err := (&Config{}).LoadJSON(needs); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("needs are validated across keyed serverlets: %v", err)
	}
}

func TestKeyedCollectionsRejectBadShapes(t *testing.T) {
	for name, doc := range map[string]string{
		"item is a string":  `{"serverlets":{"web":"nginx"}}`,
		"item is a number":  `{"networks":{"backend":5}}`,
		"collection string": `{"proxies":"example.com"}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := writeFile(t, t.TempDir(), "futrou.json", doc)
			if err := (&Config{}).LoadJSON(path); err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}
}

func TestSaveWritesCollectionsAsLists(t *testing.T) {
	path := writeFile(t, t.TempDir(), "in.yaml", "serverlets:\n  web: {image: nginx}\n")
	cfg := &Config{}
	if err := cfg.LoadYAML(path); err != nil {
		t.Fatal(err)
	}
	data, err := cfg.ToYAML()
	if err != nil || !strings.Contains(string(data), "serverlets:\n  - name: web") {
		t.Fatalf("saved configs use the list form: %s (%v)", data, err)
	}
}

func TestSchemaAcceptsListsAndKeyedObjects(t *testing.T) {
	schema := (&Config{}).ToJSONSchema()
	properties := schema["properties"].(map[string]interface{})
	for collection := range keyedCollections {
		property := properties[collection].(map[string]interface{})
		options, ok := property["oneOf"].([]interface{})
		if !ok || len(options) != 2 {
			t.Fatalf("%s should accept a list or an object: %v", collection, property)
		}
		if options[0].(map[string]interface{})["type"] != "array" || options[1].(map[string]interface{})["type"] != "object" {
			t.Errorf("%s options = %v", collection, options)
		}
		if _, ok := options[1].(map[string]interface{})["additionalProperties"].(map[string]interface{}); !ok {
			t.Errorf("%s keyed form must describe its items", collection)
		}
		if property["description"] == "" || property["description"] == nil {
			t.Errorf("%s lost its description", collection)
		}
	}
}

func TestKeyedCollectionsAlwaysLoadAsListsWithNames(t *testing.T) {
	path := writeFile(t, t.TempDir(), "futrou.yaml", `
networks: {backend: {}}
storages: {data: {}}
serverlets: {web: {image: nginx}}
crons: {nightly: {}}
proxies: {example.com: {target: web}}
dns:
  example.com: {}
  other.com: {name: custom}
`)
	cfg := &Config{}
	if err := cfg.LoadYAML(path); err != nil {
		t.Fatal(err)
	}
	if cfg.Networks[0].Name != "backend" || cfg.Storages[0].Name != "data" || cfg.Serverlets[0].Name != "web" || cfg.Crons[0].Name != "nightly" {
		t.Errorf("every item carries its name: %#v", cfg)
	}
	if cfg.Proxies[0].Domain != "example.com" {
		t.Errorf("proxy = %#v", cfg.Proxies[0])
	}
	if cfg.DNS[0].Domain != "example.com" || cfg.DNS[0].Name != "example.com" || cfg.DNS[1].Domain != "other.com" || cfg.DNS[1].Name != "custom" {
		t.Errorf("dns = %#v", cfg.DNS)
	}
}

func TestDefaultDiscoveryOrderCoversEveryFormatThenCompose(t *testing.T) {
	order := []string{
		"futrou.json", "futrou.js", "futrou.cjs", "futrou.mjs", "futrou.ts", "futrou.yaml", "futrou.yml",
		"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml",
	}
	dir := t.TempDir()
	for _, name := range order {
		writeFile(t, dir, name, "")
	}
	for _, want := range order {
		path, err := findConfig(dir, "")
		if err != nil || filepath.Base(path) != want {
			t.Fatalf("found %s (%v), want %s", path, err, want)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadProjectPrefersTheProjectFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.json", `{"project":"main","region":"default-region"}`)
	writeFile(t, dir, "futrou.prod.json", `{"project":"shop-prod","region":"eu"}`)
	writeFile(t, dir, "futrou.prod.yaml", "project: ignored\n")
	writeFile(t, dir, "futrou.dev.yaml", "region: dev-region\n")

	cases := map[string]struct{ project, wantFile, wantProject, wantRegion string }{
		"no project uses futrou.json": {"", "futrou.json", "main", "default-region"},
		"a project file wins":         {"prod", "futrou.prod.json", "shop-prod", "eu"},
		"formats keep their order":    {"dev", "futrou.dev.yaml", "dev", "dev-region"}, // no project inside: named after the flag
		"unknown project falls back":  {"staging", "futrou.json", "staging", "default-region"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, path, err := LoadProjectConfig(dir, "", tc.project)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(path) != tc.wantFile || cfg.Project != tc.wantProject || cfg.Region != tc.wantRegion {
				t.Fatalf("loaded %s with project %q and region %q; want %s, %q, %q", filepath.Base(path), cfg.Project, cfg.Region, tc.wantFile, tc.wantProject, tc.wantRegion)
			}
		})
	}
}

func TestLoadProjectFallsBackToFutrouJSONAndComposeAndRenamesTheProject(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.json", `{"project":"main"}`)
	cfg, path, err := LoadProjectConfig(dir, "", "qa")
	if err != nil || filepath.Base(path) != "futrou.json" || cfg.Project != "qa" {
		t.Fatalf("fallback: %s %v %v", path, cfg, err)
	}

	compose := t.TempDir()
	writeFile(t, compose, "compose.yaml", "services:\n  web:\n    image: x\n")
	cfg, path, err = LoadProjectConfig(compose, "", "qa")
	if err != nil || filepath.Base(path) != "compose.yaml" || cfg.Project != "qa" {
		t.Fatalf("compose fallback: %s %v %v", path, cfg, err)
	}
	if _, _, err := LoadProjectConfig(t.TempDir(), "", "qa"); !errors.Is(err, ErrNoFutrouConfig) {
		t.Fatalf("expected ErrNoFutrouConfig, got %v", err)
	}
}

func TestLoadProjectExplicitFileWinsAndNamesAreValidated(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.prod.json", `{"project":"prod-project"}`)
	writeFile(t, dir, "custom.json", `{}`)
	cfg, path, err := LoadProjectConfig(dir, "custom.json", "prod")
	if err != nil || filepath.Base(path) != "custom.json" || cfg.Project != "prod" {
		t.Fatalf("an explicit file is used as given: %s %v %v", path, cfg, err)
	}
	for _, bad := range []string{"../x", "a/b", `a\b`, ".hidden", "a..b"} {
		if _, _, err := LoadProjectConfig(dir, "", bad); err == nil {
			t.Errorf("project name %q must be rejected", bad)
		}
	}
	for _, good := range []string{"prod", "dev-1", "team_a", "v1.2"} {
		if err := ValidateProjectFileName(good); err != nil {
			t.Errorf("project name %q must be accepted: %v", good, err)
		}
	}
}

func TestProjectConfigFilesFor(t *testing.T) {
	got := strings.Join(constantsProjectFiles("prod"), ",")
	want := "futrou.prod.json,futrou.prod.js,futrou.prod.cjs,futrou.prod.mjs,futrou.prod.ts,futrou.prod.yaml,futrou.prod.yml"
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func constantsProjectFiles(project string) []string { return constants.ProjectConfigFilesFor(project) }

// failingAPI answers like fakeAPI but fails the listed paths.
type failingAPI struct {
	fakeAPI
	fail map[string]bool
}

func (f failingAPI) RequestInto(method, path string, body interface{}, v interface{}) (int, error) {
	if f.fail[strings.SplitN(path, "?", 2)[0]] {
		return 500, fmt.Errorf("boom %s", path)
	}
	return f.fakeAPI.RequestInto(method, path, body, v)
}

func pullFixture() fakeAPI {
	return fakeAPI{
		"/v2/workspaces":      []map[string]interface{}{{"id": "ws-1", "name": "acme"}},
		"/v2/projects":        []map[string]interface{}{{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}},
		"/v2/workspaces/ws-1": map[string]interface{}{"id": "ws-1", "name": "acme"},
		"/v2/networks":        []map[string]interface{}{{"id": "net-1", "name": "backend", "projectId": "proj-1", "createdAt": "x"}},
		"/v2/serverlets":      []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx", "status": "ready", "instances": []string{"i"}}},
		"/v2/dns":             []map[string]interface{}{{"id": "dz-1", "domain": "example.com", "name": "example.com"}},
		"/v2/dns/dz-1/records": []map[string]interface{}{
			{"id": "r-1", "dnsId": "dz-1", "name": "@", "type": "A", "value": "192.0.2.1", "ttl": 300},
			{"id": "r-2", "dnsId": "dz-1", "name": "@", "type": "A", "value": "192.0.2.2", "ttl": 300},
			{"id": "r-3", "dnsId": "dz-1", "name": "a.b", "type": "TXT", "value": "v", "ttl": 300},
		},
		"/v2/proxies":  []map[string]interface{}{{"id": "px-1", "domain": "app.example.com", "target": "web", "port": 8080}},
		"/v2/storages": []map[string]interface{}{{"id": "st-1", "name": "data"}},
		"/v2/crons":    []map[string]interface{}{{"id": "cr-1", "name": "nightly"}},
		"/v2/staticos": []map[string]interface{}{{"id": "sc-1", "name": "docs", "regionId": "reg-1", "public": true, "storage": "statico-sc-1", "activeVersion": "v1", "maxSize": 1000}},
	}
}

func TestPullBuildsAPortableSnapshotWithLocksForEveryResource(t *testing.T) {
	cfg := &Config{Workspace: "acme", Project: "demo", Region: "europe"}
	if err := cfg.Pull(pullFixture(), ""); err != nil {
		t.Fatal(err)
	}
	if cfg.Region != "europe" || cfg.Workspace != "acme" || cfg.Project != "demo" {
		t.Fatalf("identity = %q %q %q", cfg.Workspace, cfg.Project, cfg.Region)
	}
	if len(cfg.Networks) != 1 || len(cfg.Serverlets) != 1 || len(cfg.DNS) != 1 || len(cfg.Proxies) != 1 || len(cfg.Storages) != 1 || len(cfg.Crons) != 1 {
		t.Fatalf("pulled resources: %#v", cfg)
	}
	data, _ := cfg.ToJSON()
	for _, leaked := range []string{`"id"`, "createdAt", "status", "instances", "dnsId", "projectId"} {
		if strings.Contains(string(data), leaked) {
			t.Errorf("pulled config must not contain %s:\n%s", leaked, data)
		}
	}
	wantLocks := map[string]string{
		"workspace":                         LockHash("ws-1"),
		"project":                           LockHash("proj-1"),
		"networks.backend":                  LockHash("net-1"),
		"serverlets.web":                    LockHash("sl-1"),
		"dns.example.com":                   LockHash("dz-1"),
		`dns.example\.com.records.@.A`:      LockHash("r-1"),
		`dns.example\.com.records.@.A[1]`:   LockHash("r-2"),
		`dns.example\.com.records.a\.b.TXT`: LockHash("r-3"),
		"proxies.app.example.com":           LockHash("px-1"),
		"storages.data":                     LockHash("st-1"),
		"crons.nightly":                     LockHash("cr-1"),
		"statico.docs":                      LockHash("sc-1"),
	}
	if len(cfg.Staticos) != 1 || cfg.Staticos[0].Name != "docs" || cfg.Staticos[0].RegionId != "reg-1" || cfg.Staticos[0].Public == nil || !*cfg.Staticos[0].Public {
		t.Fatalf("a pulled website keeps only its name, region and visibility: %#v", cfg.Staticos)
	}
	if !reflect.DeepEqual(cfg.Locks, wantLocks) {
		t.Fatalf("locks = %v\nwant %v", cfg.Locks, wantLocks)
	}
	// a pull replaces the previous state instead of merging into it
	cfg.Locks["stale"] = "x"
	cfg.Serverlets = append(cfg.Serverlets, ServerletConfig{})
	if err := cfg.Pull(pullFixture(), ""); err != nil || len(cfg.Serverlets) != 1 || cfg.Locks["stale"] != "" {
		t.Fatalf("a second pull must be a clean snapshot: %v %#v", err, cfg.Locks)
	}
}

func TestPullSnapshotSavesAndLoadsBack(t *testing.T) {
	cfg := &Config{Workspace: "acme", Project: "demo"}
	if err := cfg.Pull(pullFixture(), ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		dir := t.TempDir()
		if _, err := cfg.Save(dir, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// Save does not make the lock file, a deploy or a pull does
		if _, err := os.Stat(filepath.Join(dir, name+".lock")); err == nil {
			t.Fatalf("%s: Save must not create the lock file", name)
		}
		if err := WriteLockFile(filepath.Join(dir, name), cfg.Locks, LockMeta{}); err != nil {
			t.Fatal(err)
		}
		loaded := &Config{}
		if _, err := loaded.Load(dir, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(loaded.Locks, cfg.Locks) || len(loaded.DNS[0].Records) != 3 {
			t.Fatalf("%s did not round-trip the locks or records", name)
		}
	}
}

func TestPullErrors(t *testing.T) {
	var nilCfg *Config
	if err := nilCfg.Pull(pullFixture(), "demo"); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("nil config: %v", err)
	}
	if err := (&Config{Workspace: "acme"}).Pull(pullFixture(), ""); err == nil || !strings.Contains(err.Error(), "project name or ID") {
		t.Fatalf("no project: %v", err)
	}
	if err := (&Config{Project: "demo"}).Pull(pullFixture(), ""); err == nil || !strings.Contains(err.Error(), "workspace") {
		t.Fatalf("no workspace: %v", err)
	}
	if err := (&Config{Workspace: "acme"}).Pull(pullFixture(), "ghost"); err == nil || !strings.Contains(err.Error(), `project "ghost" not found`) {
		t.Fatalf("unknown project: %v", err)
	}
	if err := (&Config{Workspace: "nobody", Project: "demo"}).Pull(pullFixture(), ""); err == nil || !strings.Contains(err.Error(), `workspace "nobody" not found`) {
		t.Fatalf("unknown workspace: %v", err)
	}
	for _, path := range []string{"/v2/workspaces", "/v2/projects", "/v2/workspaces/ws-1", "/v2/networks", "/v2/serverlets", "/v2/dns", "/v2/dns/dz-1/records", "/v2/proxies", "/v2/storages", "/v2/crons", "/v2/staticos"} {
		t.Run("fails on "+path, func(t *testing.T) {
			cfg := &Config{Workspace: "acme", Project: "demo"}
			err := cfg.Pull(failingAPI{pullFixture(), map[string]bool{path: true}}, "")
			if err == nil || !strings.Contains(err.Error(), "boom") && !strings.Contains(err.Error(), "listing") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestPullWorkspaceName(t *testing.T) {
	embedded := &api.Project{Workspace: &api.Workspace{Name: "embedded"}, WorkspaceId: "ws-1"}
	if got, err := pullWorkspaceName(pullFixture(), embedded); err != nil || got != "embedded" {
		t.Fatalf("embedded workspace: %q, %v", got, err)
	}
	if got, err := pullWorkspaceName(pullFixture(), &api.Project{}); err != nil || got != "" {
		t.Fatalf("no workspace: %q, %v", got, err)
	}
	if got, err := pullWorkspaceName(pullFixture(), &api.Project{WorkspaceId: "ws-1"}); err != nil || got != "acme" {
		t.Fatalf("fetched workspace: %q, %v", got, err)
	}
	nameless := fakeAPI{"/v2/workspaces/ws-2": map[string]interface{}{"id": "ws-2"}}
	if _, err := pullWorkspaceName(nameless, &api.Project{WorkspaceId: "ws-2"}); err == nil || !strings.Contains(err.Error(), "has no name") {
		t.Fatalf("nameless workspace: %v", err)
	}
	if _, err := pullWorkspaceName(fakeAPI{}, &api.Project{WorkspaceId: "ws-3"}); err == nil || !strings.Contains(err.Error(), "fetching workspace") {
		t.Fatalf("unreachable workspace: %v", err)
	}
}

func TestResolveCloudWorkspaceIDAcceptsAnID(t *testing.T) {
	id := "11111111-1111-1111-1111-111111111111"
	if got, err := resolveCloudWorkspaceID(fakeAPI{}, id); err != nil || got != id {
		t.Fatalf("a UUID is used as is without a lookup: %q, %v", got, err)
	}
	if looksLikeResourceID("acme") || looksLikeResourceID(strings.Repeat("x", 36)) {
		t.Fatal("names are not IDs")
	}
}

func TestEscapeLockPart(t *testing.T) {
	for in, want := range map[string]string{"plain": "plain", "a.b": `a\.b`, `a\b`: `a\\b`, `a\.b`: `a\\\.b`, "": ""} {
		if got := escapeLockPart(in); got != want {
			t.Errorf("escapeLockPart(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProxyMarshalOmitsApiDefaults(t *testing.T) {
	var proxy ProxyConfig
	if err := json.Unmarshal([]byte(`{"domain":"a.example.com","port":80,"type":"http","strategy":"round-robin"}`), &proxy); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(proxy)
	if err != nil {
		t.Fatal(err)
	}
	for _, redundant := range []string{`"port"`, `"type"`, `"strategy"`, "preserve", "verifyTls"} {
		if strings.Contains(string(data), redundant) {
			t.Errorf("defaults must not be written back: %s", data)
		}
	}
	custom := `{"domain":"b.example.com","port":8443,"type":"tcp","strategy":"least-connections","preserveHost":false}`
	if err := json.Unmarshal([]byte(custom), &proxy); err != nil {
		t.Fatal(err)
	}
	data, _ = json.Marshal(proxy)
	for _, kept := range []string{`"port":8443`, `"type":"tcp"`, `"strategy":"least-connections"`, `"preserveHost":false`} {
		if !strings.Contains(string(data), kept) {
			t.Errorf("%s must survive: %s", kept, data)
		}
	}
	if err := json.Unmarshal([]byte(`{"domain": 5}`), &proxy); err == nil {
		t.Fatal("a mistyped proxy must be rejected")
	}
}

func TestResourceLocksSkipsItemsWithoutIDsAndNames(t *testing.T) {
	project := &api.Project{Id: "p", Name: "demo", WorkspaceId: "w"}
	locks := resourceLocks(project, "acme",
		[]map[string]interface{}{{"name": "no-id"}},
		[]map[string]interface{}{{"id": "s", "name": "web"}},
		[]map[string]interface{}{{"id": "z", "name": "fallback.example"}},
		nil, nil, nil)
	if _, ok := locks["networks.no-id"]; ok {
		t.Fatalf("an item without an ID cannot be locked: %v", locks)
	}
	if locks["serverlets.web"] != LockHash("s") || locks["dns.fallback.example"] != LockHash("z") {
		t.Fatalf("locks = %v", locks)
	}
	if got := resourceLocks(&api.Project{}, "", nil, nil, nil, nil, nil, nil); len(got) != 0 {
		t.Fatalf("an empty project has no locks: %v", got)
	}
}

func TestConfigValidateAndSaveRejectUnmarshalableState(t *testing.T) {
	cfg := &Config{Template: map[string]interface{}{"bad": make(chan int)}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate must report an unserializable config")
	}
	if _, err := cfg.ToJS(); err == nil {
		t.Fatal("ToJS must fail")
	}
	if _, err := cfg.ToYAML(); err == nil {
		t.Fatal("ToYAML must fail")
	}
	dir := t.TempDir()
	if err := cfg.SaveJSON(filepath.Join(dir, "a.json")); err == nil {
		t.Fatal("SaveJSON must fail")
	}
	if err := cfg.SaveYAML(filepath.Join(dir, "a.yaml")); err == nil {
		t.Fatal("SaveYAML must fail")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.json")); err == nil {
		t.Fatal("nothing must be written for an invalid config")
	}
}

func TestStorageAndCronMarshalOmitZeroTimestamps(t *testing.T) {
	storage, _ := json.Marshal(StorageConfig{Name: "data"})
	cron, _ := json.Marshal(CronConfig{Name: "nightly", Schedule: "* * * * *"})
	for _, data := range []string{string(storage), string(cron)} {
		if strings.Contains(data, "0001-01-01") || strings.Contains(data, "At") {
			t.Fatalf("zero timestamps must not be written: %s", data)
		}
	}
	if string(storage) != `{"name":"data"}` || !strings.Contains(string(cron), `"schedule":"* * * * *"`) {
		t.Fatalf("storage = %s, cron = %s", storage, cron)
	}
	// a real timestamp is kept, and the value still loads back
	var loaded CronConfig
	if err := json.Unmarshal([]byte(`{"name":"n","startedAt":"2026-01-02T03:04:05Z"}`), &loaded); err != nil {
		t.Fatal(err)
	}
	if data, _ := json.Marshal(loaded); !strings.Contains(string(data), "2026-01-02T03:04:05Z") {
		t.Fatalf("a set timestamp must be kept: %s", data)
	}
	if _, err := json.Marshal(StorageConfig{Name: "x"}); err != nil {
		t.Fatal(err)
	}
}

func includeSources(rules []utils.GlobRule) []string {
	var out []string
	for _, r := range rules {
		out = append(out, r.Source)
	}
	return out
}

func loadStaticoDoc(t *testing.T, name, content string) *Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{}
	if _, err := cfg.Load(dir, name); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return cfg
}

func TestStaticoIncludeKeepsTheOrderOfItsKeysInEveryFormat(t *testing.T) {
	want := []string{"./z", "./a/*.{js,css}", "./m", "./b/images/*.{jpg,webp}", "./a"}
	for name, doc := range map[string]string{
		"keyed.json": `{"statico": {"docs": {"include": {"./z": true, "./a/*.{js,css}": false, "./m": "./", "./b/images/*.{jpg,webp}": true, "./a": "static/"}}}}`,
		"list.json":  `{"statico": [{"name": "docs", "include": {"./z": true, "./a/*.{js,css}": false, "./m": "./", "./b/images/*.{jpg,webp}": true, "./a": "static/"}}]}`,
		"keyed.yaml": "statico:\n  docs:\n    include:\n      ./z: true\n      ./a/*.{js,css}: false\n      ./m: ./\n      ./b/images/*.{jpg,webp}: true\n      ./a: static/\n",
		"list.yaml":  "statico:\n  - name: docs\n    include:\n      ./z: true\n      ./a/*.{js,css}: false\n      ./m: ./\n      ./b/images/*.{jpg,webp}: true\n      ./a: static/\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg := loadStaticoDoc(t, name, doc)
			if len(cfg.Staticos) != 1 {
				t.Fatalf("staticos = %#v", cfg.Staticos)
			}
			rules := cfg.Staticos[0].Include
			if got := includeSources(rules); !reflect.DeepEqual(got, want) {
				t.Fatalf("order = %v, want %v", got, want)
			}
			if !rules[1].Exclude || rules[2].Dest != "./" || rules[0].Dest != "" || rules[0].Exclude || rules[4].Dest != "static/" {
				t.Fatalf("rules = %#v", rules)
			}
		})
	}
}

func TestStaticoIncludeOrderIsNotTheAlphabeticalOrder(t *testing.T) {
	// keys that would sort differently from how they are written, in several websites
	cfg := loadStaticoDoc(t, "futrou.json", `{"statico": {
		"b": {"include": {"z": true, "y": false, "x": "./", "a": true}},
		"a": {"include": {"3": true, "2": false, "1": true}}}}`)
	got := map[string][]string{}
	for _, site := range cfg.Staticos {
		got[site.Name] = includeSources(site.Include)
	}
	if !reflect.DeepEqual(got["b"], []string{"z", "y", "x", "a"}) || !reflect.DeepEqual(got["a"], []string{"3", "2", "1"}) {
		t.Fatalf("orders = %v", got)
	}
}

func TestStaticoIncludeArrayFormAndDuplicateSources(t *testing.T) {
	cfg := loadStaticoDoc(t, "futrou.json", `{"statico": {"docs": {"include": ["./dist", {"./dist/*.map": false}, {"./extra": "x/"}, "./dist"]}}}`)
	rules := cfg.Staticos[0].Include
	if len(rules) != 4 || rules[0].Source != "./dist" || !rules[1].Exclude || rules[2].Dest != "x/" || rules[3].Source != "./dist" {
		t.Fatalf("rules = %#v", rules)
	}
}

func TestStaticoConfigFileSavedAndLoadedAgainKeepsTheOrder(t *testing.T) {
	cfg := &Config{Workspace: "acme", Project: "demo", Staticos: []StaticoConfig{{
		Name:    "docs",
		Include: utils.GlobRules{{Source: "./z"}, {Source: "./a/*.map", Exclude: true}, {Source: "./m", Dest: "./"}, {Source: "./b"}},
	}}}
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		dir := t.TempDir()
		if _, err := cfg.Save(dir, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		loaded := &Config{}
		if _, err := loaded.Load(dir, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := includeSources(loaded.Staticos[0].Include); !reflect.DeepEqual(got, []string{"./z", "./a/*.map", "./m", "./b"}) {
			t.Fatalf("%s: order = %v", name, got)
		}
		if !loaded.Staticos[0].Include[1].Exclude || loaded.Staticos[0].Include[2].Dest != "./" {
			t.Fatalf("%s: rules = %#v", name, loaded.Staticos[0].Include)
		}
	}
}

func TestStaticoConfigWithRepeatedSourcesIsSavedAsAnArray(t *testing.T) {
	cfg := &Config{Project: "demo", Staticos: []StaticoConfig{{Name: "docs", Include: utils.GlobRules{{Source: "./dist"}, {Source: "./dist/*.map", Exclude: true}, {Source: "./dist/*.map"}}}}}
	dir := t.TempDir()
	if _, err := cfg.Save(dir, "futrou.yaml"); err != nil {
		t.Fatal(err)
	}
	loaded := &Config{}
	if _, err := loaded.Load(dir, "futrou.yaml"); err != nil {
		t.Fatal(err)
	}
	if len(loaded.Staticos[0].Include) != 3 || !loaded.Staticos[0].Include[1].Exclude || loaded.Staticos[0].Include[2].Exclude {
		t.Fatalf("rules = %#v", loaded.Staticos[0].Include)
	}
}

func TestStaticoConfigOtherOptionsAndTheConfigFilePath(t *testing.T) {
	dir := t.TempDir()
	content := `{"statico": {"docs": {"public": false, "regionId": "r", "htmlToFolders": false, "defaultFile": "/d.html", "defaultStatus": 200,
		"fallbackFile": "/index.html", "fallbackStatus": 200,
		"redirects": [{"from": "/old", "to": "/new", "statusCode": 301}, {"to": "https://example.com/:splat"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, path, err := LoadConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	site := cfg.Staticos[0]
	if site.Public == nil || *site.Public || site.HtmlToFolders == nil || *site.HtmlToFolders || site.FallbackFile != "/index.html" || len(site.Redirects) != 2 {
		t.Fatalf("site = %#v", site)
	}
	if abs, _ := filepath.Abs(path); cfg.File != abs || cfg.BaseDir() != filepath.Dir(abs) {
		t.Fatalf("File = %q BaseDir = %q, want the folder of %q", cfg.File, cfg.BaseDir(), abs)
	}
	sel := cfg.StaticoSelection(site)
	if !sel.NoHTMLToFolders || len(sel.Ignore) != 1 || sel.Ignore[0] != cfg.File {
		t.Fatalf("selection = %#v", sel)
	}
	options, err := site.VersionOptions()
	if err != nil || options.DefaultFile != "/d.html" || options.FallbackStatus != 200 || len(options.Redirects) != 2 {
		t.Fatalf("options = %#v err = %v", options, err)
	}
	if (&Config{}).BaseDir() != "." {
		t.Fatal("a config that was not loaded from a file is relative to the current folder")
	}
}

func TestStaticoConfigHtmlToFoldersDefaultsToOn(t *testing.T) {
	cfg := &Config{}
	if cfg.StaticoSelection(StaticoConfig{}).NoHTMLToFolders {
		t.Fatal("htmlToFolders is on by default")
	}
	yes := true
	if cfg.StaticoSelection(StaticoConfig{HtmlToFolders: &yes}).NoHTMLToFolders {
		t.Fatal("htmlToFolders: true keeps them on")
	}
}

func TestStaticoConfigVersionOptionsReportABadRedirect(t *testing.T) {
	_, err := StaticoConfig{Name: "docs", Redirects: []statico.Redirect{{From: "/a"}}}.VersionOptions()
	if err == nil || !strings.Contains(err.Error(), `statico "docs"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestStaticoConfigRejectsInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"status":             `{"statico": {"docs": {"defaultStatus": 204}}}`,
		"dup":                `{"statico": [{"name": "a"}, {"name": "a"}]}`,
		"scalar":             `{"statico": {"docs": 5}}`,
		"include number":     `{"statico": {"docs": {"include": {"./a": 5}}}}`,
		"include empty dest": `{"statico": {"docs": {"include": {"./a": ""}}}}`,
		"include escape":     `{"statico": {"docs": {"include": {"./a": "../x"}}}}`,
		"include string":     `{"statico": {"docs": {"include": "./a"}}}`,
		"redirect no to":     `{"statico": {"docs": {"redirects": [{"from": "/a"}]}}}`,
		"redirect from":      `{"statico": {"docs": {"redirects": [{"from": "a", "to": "/b"}]}}}`,
		"redirect status":    `{"statico": {"docs": {"redirects": [{"from": "/a", "to": "/b", "statusCode": 200}]}}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := (&Config{}).Load(dir, "futrou.json"); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestStaticoIncludeOrdersFromJSONAndYAML(t *testing.T) {
	json := jsonIncludeOrders([]byte(`{"statico": {"a": {"include": {"y": 1, "x": 2}}, "b": {"name": "b"}}}`))
	if !reflect.DeepEqual(json["a"], []string{"y", "x"}) || len(json["b"]) != 0 {
		t.Fatalf("orders = %v", json)
	}
	list := jsonIncludeOrders([]byte(`{"statico": [{"include": {"q": 1, "p": 2}}, {"include": []}]}`))
	if !reflect.DeepEqual(list["#0"], []string{"q", "p"}) || len(list["#1"]) != 0 {
		t.Fatalf("orders = %v", list)
	}
	yamlKeyed := yamlIncludeOrders([]byte("statico:\n  a:\n    include:\n      y: 1\n      x: 2\n"))
	if !reflect.DeepEqual(yamlKeyed["a"], []string{"y", "x"}) {
		t.Fatalf("orders = %v", yamlKeyed)
	}
	yamlList := yamlIncludeOrders([]byte("statico:\n  - include:\n      q: 1\n      p: 2\n"))
	if !reflect.DeepEqual(yamlList["#0"], []string{"q", "p"}) {
		t.Fatalf("orders = %v", yamlList)
	}
	for _, bad := range []string{"", "{", "[]", `{"statico": 5}`} {
		if got := jsonIncludeOrders([]byte(bad)); len(got) != 0 {
			t.Errorf("jsonIncludeOrders(%q) = %v", bad, got)
		}
	}
	if got := yamlIncludeOrders([]byte("")); len(got) != 0 {
		t.Errorf("yaml orders = %v", got)
	}
}

func TestStaticoIncludeIsNormalizedToArraysInKeyOrder(t *testing.T) {
	object := map[string]interface{}{"statico": map[string]interface{}{"docs": map[string]interface{}{
		"include": map[string]interface{}{"b": true, "a": false, "c": "./"},
	}}}
	normalizeStaticoInclude(object, map[string][]string{"docs": {"c", "b", "a"}})
	rules := object["statico"].(map[string]interface{})["docs"].(map[string]interface{})["include"].([]interface{})
	if len(rules) != 3 {
		t.Fatalf("rules = %v", rules)
	}
	for i, want := range []string{"c", "b", "a"} {
		if _, ok := rules[i].(map[string]interface{})[want]; !ok {
			t.Errorf("rule %d = %v, want key %s", i, rules[i], want)
		}
	}
	// keys the order does not know come last, sorted
	object = map[string]interface{}{"statico": []interface{}{map[string]interface{}{"include": map[string]interface{}{"z": true, "a": true, "m": true}}}}
	normalizeStaticoInclude(object, map[string][]string{"#0": {"m"}})
	got := object["statico"].([]interface{})[0].(map[string]interface{})["include"].([]interface{})
	var keys []string
	for _, r := range got {
		for k := range r.(map[string]interface{}) {
			keys = append(keys, k)
		}
	}
	if !reflect.DeepEqual(keys, []string{"m", "a", "z"}) {
		t.Fatalf("keys = %v", keys)
	}
	// arrays and other shapes are left alone
	object = map[string]interface{}{"statico": []interface{}{map[string]interface{}{"include": []interface{}{"x"}}, "not an object", 5}}
	normalizeStaticoInclude(object, nil)
}

func TestPullToleratesAnAPIWithoutStatico(t *testing.T) {
	routes := pullFixture()
	delete(routes, "/v2/staticos")
	cfg := &Config{Workspace: "acme", Project: "demo"}
	if err := cfg.Pull(routes, ""); err != nil {
		t.Fatalf("a missing /v2/staticos must mean none: %v", err)
	}
	if len(cfg.Staticos) != 0 {
		t.Fatalf("staticos = %#v", cfg.Staticos)
	}
}

func TestProjectCommandsAreLoadedSavedAndKeptByAPull(t *testing.T) {
	cfg := loadStaticoDoc(t, "futrou.json", `{"workspace": "acme", "project": "demo", "installCommand": "npm ci", "buildCommand": "npx astro build"}`)
	if cfg.InstallCommand != "npm ci" || cfg.BuildCommand != "npx astro build" {
		t.Fatalf("cfg = %#v", cfg)
	}
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		dir := t.TempDir()
		if _, err := cfg.Save(dir, name); err != nil {
			t.Fatal(err)
		}
		again := &Config{}
		if _, err := again.Load(dir, name); err != nil || again.InstallCommand != "npm ci" || again.BuildCommand != "npx astro build" {
			t.Fatalf("%s: %#v %v", name, again, err)
		}
	}
	// a pull is a snapshot of the cloud, which knows nothing about these commands
	if err := cfg.Pull(pullFixture(), ""); err != nil {
		t.Fatal(err)
	}
	if cfg.InstallCommand != "npm ci" || cfg.BuildCommand != "npx astro build" {
		t.Fatalf("a pull must keep the commands: %#v", cfg)
	}
}

// The API expands relations in its list responses (a region next to regionId, a cron plan next to cronPlanId);
// the pulled config only needs the ID, so expanded relations are dropped. A serverlet keeps its own cpu and ram.
func TestPullIgnoresExpandedRelationsOfTheAPI(t *testing.T) {
	api := pullFixture()
	api["/v2/serverlets"] = []map[string]interface{}{{
		"id": "sl-1", "name": "web", "image": "nginx", "cpu": 0.5, "ram": 512,
		"region": map[string]interface{}{"id": "reg-1", "name": "europe"},
	}}
	api["/v2/networks"] = []map[string]interface{}{{
		"id": "net-1", "name": "backend", "regionId": "reg-1",
		"region": map[string]interface{}{"id": "reg-1", "name": "europe"},
	}}
	cfg := &Config{Workspace: "acme", Project: "demo"}
	if err := cfg.Pull(api, ""); err != nil {
		t.Fatalf("pull must accept the API's expanded relations: %v", err)
	}
	if len(cfg.Serverlets) != 1 || cfg.Serverlets[0].Cpu != 0.5 || cfg.Serverlets[0].Ram != 512 {
		t.Fatalf("cpu and ram must survive: %#v", cfg.Serverlets)
	}
	data, _ := cfg.ToJSON()
	for _, leaked := range []string{`"serverletPlan"`, `"region":`} {
		if strings.Contains(string(data), leaked) {
			t.Errorf("pulled config must not contain %s:\n%s", leaked, data)
		}
	}
}

// The API stores a serverlet's networks as IDs; the config names them.
func TestPullNamesTheNetworksOfAServerlet(t *testing.T) {
	api := pullFixture()
	api["/v2/serverlets"] = []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx", "networks": []interface{}{"net-1", "unknown-net"}}}
	cfg := &Config{Workspace: "acme", Project: "demo"}
	if err := cfg.Pull(api, ""); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Serverlets[0].Networks; !reflect.DeepEqual(got, []string{"backend", "unknown-net"}) {
		t.Fatalf("networks = %v, want the name of a known network and an unknown ID left as it is", got)
	}
}

// The API maps a storage ID to the path; the config maps the path to the storage.
func TestPullMapsMountsToPathAndStorage(t *testing.T) {
	api := pullFixture()
	api["/v2/serverlets"] = []map[string]interface{}{{"id": "sl-1", "name": "web", "image": "nginx", "mounts": map[string]interface{}{"st-1": "/data"}}}
	cfg := &Config{Workspace: "acme", Project: "demo"}
	if err := cfg.Pull(api, ""); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Serverlets[0].Mounts; !reflect.DeepEqual(got, map[string]string{"/data": "st-1"}) {
		t.Fatalf("mounts = %v, want {/data: st-1}", got)
	}
}

func TestLoadReadsCpuAndRamAsNumbersOrStrings(t *testing.T) {
	for name, content := range map[string]string{
		"futrou.json": `{"serverlets":[{"name":"a","image":"x","cpu":"0.5","ram":"1.5GiB"},{"name":"b","image":"x","cpu":2,"ram":512},{"name":"c","image":"x","ram":"512"}]}`,
		"futrou.yaml": "serverlets:\n  - {name: a, image: x, cpu: '0.5', ram: 1.5GiB}\n  - {name: b, image: x, cpu: 2, ram: 512}\n  - {name: c, image: x, ram: '512'}\n",
		"futrou.mjs":  `export default {serverlets: [{name: "a", image: "x", cpu: "0.5", ram: "1.5GiB"}, {name: "b", image: "x", cpu: 2, ram: 512}, {name: "c", image: "x", ram: "512"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if strings.HasSuffix(name, ".mjs") {
				if _, err := exec.LookPath("node"); err != nil {
					t.Skip("node is not installed")
				}
			}
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			cfg := &Config{}
			if _, err := cfg.Load("", path); err != nil {
				t.Fatal(err)
			}
			a, b, c := cfg.Serverlets[0], cfg.Serverlets[1], cfg.Serverlets[2]
			if a.Cpu != 0.5 || a.Ram != 1536 || b.Cpu != 2 || b.Ram != 512 || c.Cpu != 0 || c.Ram != 512 {
				t.Fatalf("sizes = %v/%v %v/%v %v/%v", a.Cpu, a.Ram, b.Cpu, b.Ram, c.Cpu, c.Ram)
			}
			data, err := cfg.ToJSON()
			if err != nil || !strings.Contains(string(data), `"ram": 1536`) || !strings.Contains(string(data), `"cpu": 0.5`) {
				t.Fatalf("sizes are saved as numbers: %v\n%s", err, data)
			}
		})
	}
}

func TestLoadRejectsBadCpuAndRam(t *testing.T) {
	for _, field := range []string{`"ram":"lots"`, `"ram":1.5`, `"ram":true`, `"cpu":"half"`, `"cpu":"0.1234"`, `"cpu":[1]`} {
		path := filepath.Join(t.TempDir(), "futrou.json")
		if err := os.WriteFile(path, []byte(`{"serverlets":[{"name":"a","image":"x",`+field+`}]}`), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := (&Config{}).Load("", path); err == nil {
			t.Errorf("%s must be rejected", field)
		}
	}
}

func TestCpuAndMemoryUnmarshalErrors(t *testing.T) {
	var cpu CPU
	var memory Memory
	for _, data := range []string{`"x"`, `true`} {
		if json.Unmarshal([]byte(data), &cpu) == nil || json.Unmarshal([]byte(data), &memory) == nil {
			t.Errorf("%s must fail", data)
		}
	}
	if err := json.Unmarshal([]byte(`null`), &memory); err != nil || memory != 0 {
		t.Errorf("null leaves the default: %v %v", err, memory)
	}
}

func TestServerletStrategyIsAStringFromAndToTheAPI(t *testing.T) {
	var serverlet ServerletConfig
	if err := json.Unmarshal([]byte(`{"name":"web","strategy":"replace"}`), &serverlet); err != nil {
		t.Fatal(err)
	}
	if serverlet.Strategy != "replace" {
		t.Fatalf("strategy = %q", serverlet.Strategy)
	}
	data, err := json.Marshal(serverlet)
	if err != nil || !strings.Contains(string(data), `"strategy":"replace"`) {
		t.Fatalf("encoded = %s, %v", data, err)
	}
	var unset ServerletConfig
	if err := json.Unmarshal([]byte(`{"name":"web","strategy":null}`), &unset); err != nil {
		t.Fatal(err)
	}
	if data, err = json.Marshal(unset); err != nil || strings.Contains(string(data), "strategy") {
		t.Fatalf("an unset strategy must not be sent: %s, %v", data, err)
	}
}

func TestPullKeepsProjectEnvAndSecrets(t *testing.T) {
	cfg := &Config{Workspace: "acme", Project: "demo", Env: map[string]string{"TZ": "UTC"}, Secrets: map[string]string{"KEY": "v"}}
	if err := cfg.Pull(pullFixture(), ""); err != nil {
		t.Fatal(err)
	}
	if cfg.Env["TZ"] != "UTC" || cfg.Secrets["KEY"] != "v" {
		t.Fatalf("env = %v, secrets = %v", cfg.Env, cfg.Secrets)
	}
}

func TestCommandJobsRunTheProjectCommandOnceAndOverridePerService(t *testing.T) {
	cfg := &Config{
		Env:      map[string]string{"A": "top", "B": "top"},
		Secrets:  map[string]string{"S": "top"},
		Commands: &ProjectCommands{Install: "npm ci", Build: "npm run build", Dev: "npm run dev", Start: "npm start"},
		Serverlets: []ServerletConfig{
			{Serverlet: api.Serverlet{Name: "api"}, Env: map[string]string{"B": "api"}, Commands: &ProjectCommands{Build: "make api", Dev: "go run ."}},
			{Serverlet: api.Serverlet{Name: "worker"}},
		},
		Staticos: []StaticoConfig{{Name: "docs", Commands: &ProjectCommands{Build: "make docs"}, Env: map[string]string{"A": "docs"}}},
	}
	names := func(kind string) []string {
		var out []string
		for _, j := range cfg.CommandJobs(kind) {
			out = append(out, j.Name+":"+j.Command)
		}
		return out
	}
	// the project's command runs once for the services without their own, then each service's own
	if got := strings.Join(names("build"), "|"); got != ":npm run build|api:make api|docs:make docs" {
		t.Fatalf("build = %s", got)
	}
	if got := strings.Join(names("install"), "|"); got != ":npm ci" {
		t.Fatalf("install = %s", got)
	}
	if got := strings.Join(names("dev"), "|"); got != ":npm run dev|api:go run ." {
		t.Fatalf("dev = %s", got)
	}
	// only dev and start get the env: the project's, with the service's on top
	dev := cfg.CommandJobs("dev")
	if strings.Join(dev[0].Env, ",") != "A=top,B=top,S=top" || strings.Join(dev[1].Env, ",") != "A=top,B=api,S=top" {
		t.Fatalf("dev env = %v / %v", dev[0].Env, dev[1].Env)
	}
	if env := cfg.CommandJobs("build")[0].Env; env != nil {
		t.Fatalf("build must get no env, got %v", env)
	}
	// start: only the project's command, for worker and docs
	if got := strings.Join(names("start"), "|"); got != ":npm start" {
		t.Fatalf("start = %s", got)
	}
	// the project's command is left out when every service has its own
	cfg.Serverlets = cfg.Serverlets[:1]
	cfg.Staticos = nil
	if got := strings.Join(names("dev"), "|"); got != "api:go run ." {
		t.Fatalf("dev = %s", got)
	}
	// without services it is the project's alone
	cfg.Serverlets = nil
	if got := strings.Join(names("dev"), "|"); got != ":npm run dev" {
		t.Fatalf("dev = %s", got)
	}
}

func TestLocksLiveInTheLockFileNextToTheConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "futrou.yml")
	if err := os.WriteFile(path, []byte("project: demo\nlocks:\n  networks.old: legacy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// a lock written into the config by an older CLI is still read
	cfg, _, err := LoadProjectConfig(dir, "futrou.yml", "")
	if err != nil || cfg.Locks["networks.old"] != "legacy" {
		t.Fatalf("legacy locks = %v, %v", cfg.Locks, err)
	}
	// nothing locked yet: the file is {}
	if err := WriteLockFile(path, nil, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path + ".lock")
	for _, want := range []string{`"$comment": "Futrou lock file.`, "renames and deletions", "Commit it together with the config", `"serial": 1`, `"locks": {}`, `"cliVersion": "`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("empty lock file lacks %q:\n%s", want, data)
		}
	}
	// a plain object of locks, as the first CLI wrote it, still reads
	if err := os.WriteFile(path+".lock", []byte(`{"networks.old": "plain"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if locks, ok, err := ReadLockFile(path); err != nil || !ok || locks["networks.old"] != "plain" {
		t.Fatalf("plain lock file = %v %v %v", locks, ok, err)
	}
	// the lock file wins over the locks in the config, and the config is not rewritten
	if err := WriteLockFile(path, map[string]string{"serverlets.web": "h1", "networks.backend": "h2"}, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	cfg, _, err = LoadProjectConfig(dir, "futrou.yml", "")
	if err != nil || len(cfg.Locks) != 2 || cfg.Locks["serverlets.web"] != "h1" {
		t.Fatalf("locks = %v, %v", cfg.Locks, err)
	}
	if data, _ := os.ReadFile(path + ".lock"); strings.Index(string(data), "networks.backend") > strings.Index(string(data), "serverlets.web") || !strings.Contains(string(data), "networks.backend") {
		t.Fatalf("the keys must be sorted: %q", data)
	}
	// saving the config moves the locks out of it
	if _, err := cfg.Save(dir, "futrou.yml"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "locks") {
		t.Fatalf("the config must not hold the locks:\n%s", data)
	}
	if locks, ok, err := ReadLockFile(path); err != nil || !ok || locks["serverlets.web"] != "h1" {
		t.Fatalf("lock file = %v %v %v", locks, ok, err)
	}
}

func TestLockFileKeepsTheCLIVersionThatLastChangedTheLocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "futrou.yml")
	old := constants.Version
	t.Cleanup(func() { constants.Version = old })
	constants.Version = "1.0.0"
	if err := WriteLockFile(path, map[string]string{"a": "1"}, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	constants.Version = "2.0.0"
	if err := WriteLockFile(path, map[string]string{"a": "1"}, LockMeta{}); err != nil { // unchanged
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); !strings.Contains(string(data), `"cliVersion": "1.0.0"`) {
		t.Fatalf("an unchanged lock file must keep its version:\n%s", data)
	}
	if err := WriteLockFile(path, map[string]string{"a": "2"}, LockMeta{}); err != nil { // changed
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); !strings.Contains(string(data), `"cliVersion": "2.0.0"`) {
		t.Fatalf("a changed lock file records the CLI that changed it:\n%s", data)
	}
}

func TestLockFileKeepsItsLineageAndCountsItsChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "futrou.yml")
	read := func() lockFile {
		var file lockFile
		data, _ := os.ReadFile(path + ".lock")
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		return file
	}
	must := func(locks map[string]string) {
		if err := WriteLockFile(path, locks, LockMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	must(map[string]string{"a": "1"})
	first := read()
	if first.Serial != 1 || len(first.Lineage) != 36 {
		t.Fatalf("first = %+v", first)
	}
	must(map[string]string{"a": "1"}) // nothing changed
	if again := read(); again.Serial != 1 || again.Lineage != first.Lineage {
		t.Fatalf("an unchanged lock file must stay as it is: %+v", again)
	}
	must(map[string]string{"a": "1", "b": "2"})
	if next := read(); next.Serial != 2 || next.Lineage != first.Lineage {
		t.Fatalf("a change keeps the lineage and raises the serial: %+v", next)
	}
	// an older file without a lineage gets one, and keeps counting
	if err := os.WriteFile(path+".lock", []byte(`{"version": 1, "cliVersion": "2.0.0", "locks": {"a": "1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	must(map[string]string{"a": "1"})
	if up := read(); up.Lineage == "" || up.Serial != 1 {
		t.Fatalf("upgraded = %+v", up)
	}
}

func TestLockFileRecordsTheNamesOfTheWorkspaceAndTheProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "futrou.yml")
	locks := map[string]string{"project": "h"}
	if err := WriteLockFile(path, locks, LockMeta{Workspace: "acme", Project: "old-name"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path + ".lock")
	if strings.Contains(string(data), `"version"`) || !strings.Contains(string(data), `"workspace": "acme"`) || !strings.Contains(string(data), `"project": "old-name"`) {
		t.Fatalf("lock file:\n%s", data)
	}
	// the names are on top, before the locks
	if strings.Index(string(data), `"workspace"`) > strings.Index(string(data), `"locks"`) || strings.Index(string(data), `"serial"`) > strings.Index(string(data), `"workspace"`) {
		t.Fatalf("order:\n%s", data)
	}
	cfg, _, err := func() (*Config, string, error) {
		os.WriteFile(filepath.Join(filepath.Dir(path), "futrou.yml"), []byte("project: new-name\n"), 0o644)
		return LoadProjectConfig(filepath.Dir(path), "futrou.yml", "")
	}()
	if err != nil || cfg.LockedProjectName() != "old-name" || cfg.Project != "new-name" {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
	// a rename changes the names, so the file is written again
	if err := WriteLockFile(path, locks, LockMeta{Workspace: "acme", Project: "new-name"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); !strings.Contains(string(data), `"project": "new-name"`) || !strings.Contains(string(data), `"serial": 2`) {
		t.Fatalf("lock file:\n%s", data)
	}
	// a file of the first format with a version is written again, without it
	os.WriteFile(path+".lock", []byte(`{"version": 1, "cliVersion": "2.0.0", "lineage": "x", "serial": 4, "locks": {"project": "h"}}`), 0o644)
	if err := WriteLockFile(path, locks, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); strings.Contains(string(data), `"version"`) || !strings.Contains(string(data), `"serial": 5`) {
		t.Fatalf("lock file:\n%s", data)
	}
}
