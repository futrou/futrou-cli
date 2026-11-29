package commands

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v2"
)

func TestConfigCommandPrintsEmptyObjectWhenNoConfigExists(t *testing.T) {
	dir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalDir) })

	out, err := captureRun([]string{"futrou", "config"})
	assertNoError(t, err)
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected {}, got %q", out)
	}
}

func TestConfigCommandPrintsLoadedConfig(t *testing.T) {
	dir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalDir) })
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"project":"demo"}`), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := captureRun([]string{"futrou", "config"})
	assertNoError(t, err)
	assertContains(t, out, `"project"`)
	assertContains(t, out, `"demo"`)
}

func TestConfigInitCreatesProjectConfig(t *testing.T) {
	dir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalDir) })

	out, err := captureRun([]string{"futrou", "config", "init"})
	assertNoError(t, err)
	assertContains(t, out, "Created")
	data, err := os.ReadFile(filepath.Join(dir, "futrou.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"project": "`+filepath.Base(dir)+`"`) {
		t.Fatalf("expected default project name in %s", data)
	}
	if !strings.Contains(string(data), `"$schema": "https://futrou.com/futrou.schema.json"`) {
		t.Fatalf("expected schema URL in %s", data)
	}

	_, err = captureRun([]string{"futrou", "config", "init"})
	if err == nil {
		t.Fatal("expected init not to overwrite config")
	}
}

func TestConfigSchemaPrintsJSONSchema(t *testing.T) {
	out, err := captureRun([]string{"futrou", "config", "schema"})
	assertNoError(t, err)
	assertContains(t, out, `"$schema": "https://json-schema.org/draft/2020-12/schema"`)
	assertContains(t, out, `"$id": "https://futrou.com/futrou.schema.json"`)
	assertContains(t, out, `"serverlets"`)
}

func TestRootInitIncludesProjectAndSchema(t *testing.T) {
	dir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalDir) })

	_, err = captureRun([]string{"futrou", "init", "--name", "web", "--image", "nginx:latest"})
	assertNoError(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "futrou.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"$schema": "https://futrou.com/futrou.schema.json"`) || !strings.Contains(string(data), `"project": "`+filepath.Base(dir)+`"`) {
		t.Fatalf("expected schema and default project in %s", data)
	}
}

func TestConfigPullWritesCloudProjectResources(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"workspace":"acme"}`), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces", respond(http.StatusOK, []any{map[string]any{"id": "ws-1", "name": "acme"}}))
	ts.on("GET", "/v2/projects", respond(http.StatusOK, []any{
		map[string]any{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"},
	}))
	ts.on("GET", "/v2/workspaces/ws-1", respond(http.StatusOK, map[string]any{"id": "ws-1", "name": "acme"}))
	ts.on("GET", "/v2/serverlets", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("projectId") != "proj-1" {
			t.Errorf("expected project scope, got %s", r.URL.RawQuery)
		}
		writeJSON(w, []any{map[string]any{"id": "00000000-0000-4000-8000-100000000001", "name": "web", "image": "nginx:latest", "cpu": 0.5, "status": "running"}})
	})
	ts.on("GET", "/v2/dns", respond(http.StatusOK, []any{map[string]any{"id": "00000000-0000-4000-8000-300000000001", "name": "example.com"}}))
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000001/records", respond(http.StatusOK, []any{map[string]any{"id": "record-1", "name": "www", "type": "A", "value": "203.0.113.10", "ttl": 300}}))
	ts.on("GET", "/v2/proxies", respond(http.StatusOK, []any{map[string]any{"id": "proxy-1", "domain": "app.example.com", "type": "http", "target": "web"}}))
	ts.on("GET", "/v2/networks", respond(http.StatusOK, []any{map[string]any{"id": "00000000-0000-4000-8000-200000000001", "name": "backend", "ipv4": "10.0.0.0/24"}}))
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{map[string]any{"id": "storage-1", "name": "data", "size": 10}}))
	ts.on("GET", "/v2/crons", respond(http.StatusOK, []any{map[string]any{"id": "cron-1", "name": "hourly", "schedule": "0 * * * *", "url": "https://example.com/job"}}))
	ts.on("GET", "/v2/staticos", respond(http.StatusOK, []any{map[string]any{"id": "site-1", "name": "docs", "regionId": "reg-1", "public": true, "storage": "statico-site-1", "activeVersion": "v1", "maxSize": 1000}}))

	out, err := runArgs(t, ts, "config", "pull", "--project", "demo")
	assertNoError(t, err)
	assertContains(t, out, "Pulled project demo")

	data, err := os.ReadFile(filepath.Join(dir, "futrou.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pulled map[string]any
	if err := json.Unmarshal(data, &pulled); err != nil {
		t.Fatal(err)
	}
	if pulled["$schema"] != "https://futrou.com/futrou.schema.json" || pulled["workspace"] != "acme" || pulled["project"] != "demo" {
		t.Fatalf("unexpected project config: %#v", pulled)
	}
	serverlets := pulled["serverlets"].([]any)
	if _, exists := serverlets[0].(map[string]any)["state"]; exists {
		t.Fatalf("API-managed serverlet state must not be persisted: %#v", serverlets[0])
	}
	if networks, _ := pulled["networks"].([]any); len(networks) != 1 {
		t.Fatalf("expected pulled network: %#v", pulled["networks"])
	}
	dns := pulled["dns"].([]any)
	if len(dns[0].(map[string]any)["records"].([]any)) != 1 {
		t.Fatalf("expected pulled DNS records: %#v", dns)
	}
}

func TestConfigPullUsesLocalProjectWithoutProjectFlag(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"workspace":"acme","project":"existing"}`), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces", respond(http.StatusOK, []any{map[string]any{"id": "workspace-1", "name": "acme"}}))
	ts.on("GET", "/v2/projects", respond(http.StatusOK, []any{map[string]any{"id": "project-1", "name": "existing", "workspaceId": "workspace-1"}}))
	ts.on("GET", "/v2/workspaces/workspace-1", respond(http.StatusOK, map[string]any{"id": "workspace-1", "name": "acme"}))
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/dns", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/proxies", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/networks", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/crons", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/staticos", respond(http.StatusOK, []any{}))
	_, err := runArgs(t, ts, "config", "pull")
	assertNoError(t, err)
}

func TestConfigShowsTheSelectedProjectFile(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	writeFiles(t, dir, map[string]string{"futrou.json": `{"project":"main"}`, "futrou.prod.json": `{"project":"prod-project"}`})
	out, err := captureRun([]string{"futrou", "config", "--project", "prod"})
	assertNoError(t, err)
	assertContains(t, out, "prod-project")
	for _, args := range [][]string{{"--project-name", "prod"}, {"-p", "prod"}} {
		out, err = captureRun(append([]string{"futrou", "config"}, args...))
		assertNoError(t, err)
		assertContains(t, out, "prod-project")
	}
	out, err = captureRun([]string{"futrou", "config"})
	assertNoError(t, err)
	assertContains(t, out, "main")
}

// --project selects the Futrou Cloud project in every command; deploy, down and
// config choose their config file with --project-name, and --project there is
// only the old, hidden spelling of that.
func TestProjectFlagMeansTheCloudProjectExceptWhereItIsTheOldConfigName(t *testing.T) {
	for _, cmd := range []*cli.Command{deployCommand, downCommand, configCommand} {
		visible := map[string]bool{}
		hidden := map[string]bool{}
		for _, flag := range cmd.Flags {
			for _, name := range flag.Names() {
				if v, ok := flag.(cli.VisibleFlag); ok && !v.IsVisible() {
					hidden[name] = true
				} else {
					visible[name] = true
				}
			}
		}
		if !visible["project-name"] || !visible["p"] || visible["project"] || !hidden["project"] {
			t.Errorf("%s: visible %v, hidden %v: want --project-name and -p visible and --project hidden", cmd.Name, visible, hidden)
		}
	}
	if !staticoCommandHasVisibleFlag("project") {
		t.Error("the statico commands select the cloud project with --project")
	}
}

func staticoCommandHasVisibleFlag(name string) bool {
	for _, cmd := range staticoCommand.Subcommands {
		if cmd.Name != "ls" {
			continue
		}
		for _, flag := range cmd.Flags {
			for _, n := range flag.Names() {
				if n == name {
					return true
				}
			}
		}
	}
	return false
}
