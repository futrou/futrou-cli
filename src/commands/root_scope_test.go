package commands

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// scopeWorkspaceID is the ID of the workspace "acme" of scopeServer.
const scopeWorkspaceID = "00000000-0000-4000-8000-0000000000aa"

var scopeListPath = regexp.MustCompile(`^/v2/(serverlets|proxies|dns|storages|crons|networks|staticos|projects|servers)$`)

// scopeCommands are the commands that read a resource: with the name they are given, which of the
// scope flags they take (every command that works inside a project takes both, a workspace's own
// resources only --workspace) and whether they list.
var scopeCommands = []struct {
	args      []string
	workspace bool // takes --workspace only
}{
	{args: []string{"serverlet", "ls"}}, {args: []string{"serverlet", "show", "web"}}, {args: []string{"serverlet", "metrics", "web"}},
	{args: []string{"serverlet", "metrics", "--logs", "web"}}, {args: []string{"serverlet", "logs", "web"}}, {args: []string{"serverlet", "instance", "ls", "web"}},
	{args: []string{"proxy", "ls"}}, {args: []string{"proxy", "show", "app.example.com"}}, {args: []string{"proxy", "metrics", "app.example.com"}},
	{args: []string{"proxy", "metrics", "--waf", "app.example.com"}}, {args: []string{"proxy", "logs", "app.example.com"}}, {args: []string{"proxy", "logs", "--waf", "app.example.com"}},
	{args: []string{"dns", "ls"}}, {args: []string{"dns", "show", "example.com"}}, {args: []string{"dns", "record", "ls", "example.com"}},
	{args: []string{"storage", "ls"}}, {args: []string{"storage", "show", "data"}},
	{args: []string{"cron", "ls"}}, {args: []string{"cron", "show", "nightly"}},
	{args: []string{"network", "ls"}}, {args: []string{"network", "show", "backend"}},
	{args: []string{"statico", "ls"}},
	{args: []string{"logs", "web"}}, {args: []string{"logs", "--type", "proxy", "app.example.com"}}, {args: []string{"logs", "--type", "waf", "app.example.com"}},
	{args: []string{"logs", "--type", "dns", "example.com"}}, {args: []string{"logs", "--type", "storage", "data"}}, {args: []string{"logs", "--type", "cron", "nightly"}},
	{args: []string{"logs", "--ls"}},
	{args: []string{"project", "ls"}, workspace: true}, {args: []string{"project", "show", "demo"}, workspace: true},
	{args: []string{"server", "ls"}, workspace: true}, {args: []string{"server", "show", "node-1"}, workspace: true}, {args: []string{"server", "logs", "node-1"}, workspace: true},
}

// scopeServer is a cloud that refuses a list naming neither a workspace nor a project: with a login's
// default workspace, every command must send it.
func scopeServer(t *testing.T) *testServer {
	t.Helper()
	ts, cloud := newCloudServer(t)
	cloud.items["/v2/servers"] = []map[string]any{}
	cloud.items["/v2/workspaces"][0]["id"] = scopeWorkspaceID // a real ID looks like a UUID
	cloud.items["/v2/projects"][0]["workspaceId"] = scopeWorkspaceID
	in := func(item map[string]any) map[string]any {
		item["projectId"], item["workspaceId"] = "proj-1", scopeWorkspaceID
		return item
	}
	ids := map[string]string{
		"/v2/serverlets": cloud.add("/v2/serverlets", in(map[string]any{"name": "web", "image": "nginx"}))["id"].(string),
		"/v2/proxies":    cloud.add("/v2/proxies", in(map[string]any{"domain": "app.example.com", "type": "http"}))["id"].(string),
		"/v2/dns":        cloud.add("/v2/dns", in(map[string]any{"domain": "example.com"}))["id"].(string),
		"/v2/storages":   cloud.add("/v2/storages", in(map[string]any{"name": "data"}))["id"].(string),
		"/v2/crons":      cloud.add("/v2/crons", in(map[string]any{"name": "nightly"}))["id"].(string),
		"/v2/networks":   cloud.add("/v2/networks", in(map[string]any{"name": "backend"}))["id"].(string),
		"/v2/servers":    cloud.add("/v2/servers", map[string]any{"name": "node-1", "hostname": "node-1", "workspaceId": scopeWorkspaceID})["id"].(string),
	}
	empty := respond(200, []any{})
	for _, path := range []string{"/v2/serverlets/" + ids["/v2/serverlets"] + "/logs", "/v2/serverlets/" + ids["/v2/serverlets"] + "/instances",
		"/v2/proxies/" + ids["/v2/proxies"] + "/logs", "/v2/proxies/" + ids["/v2/proxies"] + "/waf/logs",
		"/v2/dns/" + ids["/v2/dns"] + "/logs", "/v2/storages/" + ids["/v2/storages"] + "/logs", "/v2/crons/" + ids["/v2/crons"] + "/logs",
		"/v2/servers/" + ids["/v2/servers"] + "/logs"} {
		ts.on("GET", path, empty)
	}
	for _, path := range []string{"/v2/serverlets/" + ids["/v2/serverlets"] + "/metrics", "/v2/serverlets/" + ids["/v2/serverlets"] + "/logs/metrics",
		"/v2/proxies/" + ids["/v2/proxies"] + "/metrics", "/v2/proxies/" + ids["/v2/proxies"] + "/waf/metrics"} {
		ts.on("GET", path, respond(200, map[string]any{"ok": true}))
	}
	ts.on("GET", "/v2/staticos", respond(200, []any{}))
	cloudHandle := ts.fallback
	ts.fallback = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "GET" && scopeListPath.MatchString(r.URL.Path) && r.URL.Query().Get("workspaceId") == "" && r.URL.Query().Get("projectId") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]string{"message": "No workspaceId provided"})
			return true
		}
		return cloudHandle(w, r)
	}
	return ts
}

// Every command that reads a resource works the same whether it is given no scope (the workspace
// chosen at login and every project of it), a workspace, a project, or both.
func TestEveryReadCommandWorksWithoutWithAndWithBothScopeFlags(t *testing.T) {
	variants := []struct {
		name  string
		flags []string
	}{
		{"defaults", nil},
		{"workspace", []string{"--workspace", "acme"}},
		{"project", []string{"--project", "demo"}},
		{"workspace and project", []string{"--workspace", "acme", "--project", "demo"}},
	}
	for _, command := range scopeCommands {
		for _, variant := range variants {
			if command.workspace && strings.Contains(variant.name, "project") {
				continue // projects and servers belong to a workspace, not to a project
			}
			t.Run(strings.Join(command.args, " ")+" / "+variant.name, func(t *testing.T) {
				ts := scopeServer(t)
				writeCLIConfig(t, ts.URL, scopeWorkspaceID) // the login default
				withWorkingDirectory(t, t.TempDir())
				_, err := runArgs(t, ts, append(append([]string{}, command.args...), variant.flags...)...)
				assertNoError(t, err)
			})
		}
	}
}

// Without a workspace anywhere a listing is sent without one (Cloud picks the caller's own) and
// nothing is looked up first.
func TestListsWithoutAWorkspaceAskForNothingElse(t *testing.T) {
	for _, args := range [][]string{
		{"serverlet", "ls"}, {"proxy", "ls"}, {"dns", "ls"}, {"storage", "ls"}, {"cron", "ls"}, {"network", "ls"},
		{"statico", "ls"}, {"project", "ls"}, {"server", "ls"}, {"logs", "--ls"}, {"serverlet", "ls", "--project", "00000000-0000-4000-8000-0000000000bb"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			ts := newTestServer(t)
			var requests []string
			ts.fallback = func(w http.ResponseWriter, r *http.Request) bool {
				requests = append(requests, r.URL.Path)
				if id := r.URL.Query().Get("workspaceId"); id != "" {
					t.Errorf("workspaceId = %q, want none", id)
				}
				respond(200, []any{})(w, r)
				return true
			}
			writeCLIConfig(t, ts.URL, "")
			withWorkingDirectory(t, t.TempDir())
			_, err := runArgs(t, ts, args...)
			assertNoError(t, err)
			for _, path := range requests {
				if path == "/v2/workspaces" || path == "/v2/auth/context" {
					t.Errorf("looked up %s: %v", path, requests)
				}
			}
		})
	}
}

// What changes or names one resource still says which workspace it means: a staff account that
// names none would match in every workspace.
func TestCommandsOnOneResourceNeedAWorkspace(t *testing.T) {
	for _, args := range [][]string{{"serverlet", "show", "web"}, {"serverlet", "rm", "web", "-y"}, {"storage", "show", "data"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			ts := scopeServer(t)
			ts.on("GET", "/v2/workspaces", respond(200, []any{}))                                                                // the account has none
			ts.on("GET", "/v2/auth/context", respond(200, map[string]any{"user": map[string]any{"id": "u1", "email": "a@b.c"}})) // a token of no workspace
			writeCLIConfig(t, ts.URL, "")
			withWorkingDirectory(t, t.TempDir())
			_, err := runArgs(t, ts, args...)
			assertError(t, err)
			if strings.Contains(err.Error(), "No workspaceId provided") {
				t.Fatalf("the CLI must not send an unscoped list: %v", err)
			}
		})
	}
}
