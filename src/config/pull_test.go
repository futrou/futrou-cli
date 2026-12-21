package config

import (
	"futrou-cli/src/api"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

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

func TestPullKeepsProjectEnvAndSecrets(t *testing.T) {
	cfg := &Config{Workspace: "acme", Project: "demo", Env: map[string]string{"TZ": "UTC"}, Secrets: map[string]string{"KEY": "v"}}
	if err := cfg.Pull(pullFixture(), ""); err != nil {
		t.Fatal(err)
	}
	if cfg.Env["TZ"] != "UTC" || cfg.Secrets["KEY"] != "v" {
		t.Fatalf("env = %v, secrets = %v", cfg.Env, cfg.Secrets)
	}
}
