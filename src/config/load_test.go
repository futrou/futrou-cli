package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"futrou-cli/src/logger"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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

func TestLoadConfigYAMLRejectsNonStringKeys(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "futrou.yaml", "serverlets:\n  - name: web\n    env:\n      1: one\n")
	_, _, err := LoadConfig(dir, "")
	if err == nil || !strings.Contains(err.Error(), "futrou.yaml") {
		t.Fatalf("expected an error naming the file, got %v", err)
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
