package config

import (
	"encoding/json"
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
)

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

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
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

func TestExampleSetsProjectRegion(t *testing.T) {
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		if loadExample(t, name)["region"] == "" || loadExample(t, name)["region"] == nil {
			t.Errorf("examples/%s should set the project region", name)
		}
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
	if !sel.Confine || !sel.NoHTMLToFolders || len(sel.Ignore) != 1 || sel.Ignore[0] != cfg.File {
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

// schemaOptionNames are the names of every option the JSON Schema of futrou.json knows, at any depth.
func schemaOptionNames(t *testing.T) map[string]bool {
	t.Helper()
	var schema map[string]interface{}
	data, err := json.Marshal((&Config{}).ToJSONSchema())
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	var walk func(node interface{})
	walk = func(node interface{}) {
		switch v := node.(type) {
		case map[string]interface{}:
			if properties, ok := v["properties"].(map[string]interface{}); ok {
				for name := range properties {
					names[name] = true
				}
			}
			for _, child := range v {
				walk(child)
			}
		case []interface{}:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(schema)
	return names
}

// exampleKeys are the keys used anywhere in an example, in objects and in the items of lists.
func exampleKeys(node interface{}, keys map[string]bool) map[string]bool {
	switch v := node.(type) {
	case map[string]interface{}:
		for key, child := range v {
			keys[key] = true
			exampleKeys(child, keys)
		}
	case []interface{}:
		for _, child := range v {
			exampleKeys(child, keys)
		}
	}
	return keys
}

// A new option of the model must be shown in the examples, which are what people copy: this fails until it is.
func TestExamplesSetEveryOptionOfTheSchema(t *testing.T) {
	notSet := map[string]string{
		"id": "set by Cloud", "createdAt": "set by Cloud", "updatedAt": "set by Cloud", "startedAt": "set by Cloud", "status": "set by Cloud",
		"arch": "set by Cloud", "isVerified": "set by Cloud", "displayName": "set by Cloud", "workspaceId": "taken from workspace and project",
		"projectId": "taken from workspace and project", "locks": "kept in the lock file",
		"installCommand": "older spelling of commands.install", "buildCommand": "older spelling of commands.build",
		"template": "metadata of the template store, not used by the CLI",
		"domain":   "the key of a proxy or a DNS zone in the keyed form the examples use",
	}
	raw, err := os.ReadFile("../../examples/futrou.json")
	if err != nil {
		t.Fatal(err)
	}
	var example interface{}
	if err := json.Unmarshal(raw, &example); err != nil {
		t.Fatal(err)
	}
	used := exampleKeys(example, map[string]bool{}) // the file as written: loading drops options that equal their defaults
	for name := range schemaOptionNames(t) {
		if _, skipped := notSet[name]; !skipped && !used[name] {
			t.Errorf("examples/futrou.json (and the yaml and mjs) should set the option %q", name)
		}
	}
	for name := range notSet {
		if !schemaOptionNames(t)[name] {
			t.Errorf("%q is no option of the schema any more: take it out of the list of options the examples leave out", name)
		}
	}
}
