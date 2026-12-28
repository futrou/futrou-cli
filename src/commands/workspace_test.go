package commands

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveWorkspaceID_UUIDShortCircuitsLookup(t *testing.T) {
	ts := newTestServer(t)
	// No route mocked for /v2/workspaces: a real lookup would fail the test.
	ts.on("GET", "/v2/storages", respond(200, []interface{}{}))
	_, err := runArgs(t, ts, "storages", "list", "--workspace", testWorkspaceID, "--project", testProjectID)
	assertNoError(t, err)
}

func TestResolveWorkspaceID_NameLookupSuccess(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "acme" {
			t.Errorf("expected name=acme, got %s", r.URL.RawQuery)
		}
		respond(200, []interface{}{map[string]interface{}{"id": testWorkspaceID, "name": "acme"}})(w, r)
	})
	var gotQuery string
	ts.on("GET", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		respond(200, []interface{}{})(w, r)
	})

	_, err := runArgs(t, ts, "storages", "list", "--workspace", "acme", "--project", testProjectID)
	assertNoError(t, err)
	assertContains(t, gotQuery, "workspaceId="+testWorkspaceID)
}

func TestResolveWorkspaceID_NameLookupNotFound(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces", respond(200, []interface{}{}))

	_, err := runArgs(t, ts, "storages", "list", "--workspace", "nonexistent", "--project", testProjectID)
	assertError(t, err)
	if err != nil {
		assertContains(t, err.Error(), `no workspace named "nonexistent"`)
	}
}

func TestResolveWorkspaceID_NameLookupAPIError(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces", respond(500, map[string]interface{}{"message": "boom"}))

	_, err := runArgs(t, ts, "storages", "list", "--workspace", "acme", "--project", testProjectID)
	assertError(t, err)
}

func TestResolveProjectID_NameLookupSuccess(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces/"+testWorkspaceID+"/projects", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "my-app" {
			t.Errorf("expected name=my-app, got %s", r.URL.RawQuery)
		}
		respond(200, []interface{}{map[string]interface{}{"id": testProjectID, "name": "my-app"}})(w, r)
	})
	var gotQuery string
	ts.on("GET", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		respond(200, []interface{}{})(w, r)
	})

	_, err := runArgs(t, ts, "storages", "list", "--workspace", testWorkspaceID, "--project", "my-app")
	assertNoError(t, err)
	assertContains(t, gotQuery, "projectId="+testProjectID)
}

func TestResolveProjectID_NameLookupNotFound(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces/"+testWorkspaceID+"/projects", respond(200, []interface{}{}))

	_, err := runArgs(t, ts, "storages", "list", "--workspace", testWorkspaceID, "--project", "nonexistent")
	assertError(t, err)
	if err != nil {
		assertContains(t, err.Error(), `no project named "nonexistent"`)
	}
}

func TestResolveProjectID_DefaultsToNamedDefaultProject(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces/"+testWorkspaceID+"/projects", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "default" {
			t.Errorf("expected name=default, got %s", r.URL.RawQuery)
		}
		respond(200, []interface{}{map[string]interface{}{"id": testProjectID, "name": "default"}})(w, r)
	})
	ts.on("GET", "/v2/storages", respond(200, []interface{}{}))

	// No --project flag and no futrou.json: must fall back to "default".
	_, err := runArgs(t, ts, "storages", "list", "--workspace", testWorkspaceID)
	assertNoError(t, err)
}

// TestResolveWorkspaceAndProject_PrefersFutrouJSON guards the priority order
// added so every command scoped by workspace/project (create, storages list,
// etc.) picks up futrou.json's declared workspace/project automatically,
// without needing --workspace/--project on every invocation. Uses a
// non-mutating command (list) so it isn't entangled with the unrelated
// post-mutation futrou.json auto-sync feature.

func TestResolveWorkspaceAndProject_PrefersFutrouJSON(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"workspace":"`+testWorkspaceID+`","project":"`+testProjectID+`"}`), 0644); err != nil {
		t.Fatal(err)
	}

	ts := newTestServer(t)
	var gotQuery string
	ts.on("GET", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		respond(200, []interface{}{})(w, r)
	})

	// No --workspace or --project flags: must come from futrou.json.
	_, err := runArgs(t, ts, "storages", "list")
	assertNoError(t, err)

	assertContains(t, gotQuery, "workspaceId="+testWorkspaceID)
	// a listing covers every project of the workspace; only --project narrows it
	if strings.Contains(gotQuery, "projectId") {
		t.Errorf("a listing must not be narrowed to the project of futrou.json: %s", gotQuery)
	}
}

// TestResolveWorkspaceAndProject_FlagOverridesFutrouJSON ensures an explicit
// --workspace/--project flag still wins even when futrou.json declares
// different values, so scripts can opt out of the project-directory default.

func TestResolveWorkspaceAndProject_FlagOverridesFutrouJSON(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"workspace":"33333333-3333-3333-3333-333333333333","project":"44444444-4444-4444-4444-444444444444"}`), 0644); err != nil {
		t.Fatal(err)
	}

	ts := newTestServer(t)
	var gotQuery string
	ts.on("GET", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		respond(200, []interface{}{})(w, r)
	})

	_, err := runArgs(t, ts, "storages", "list", "--workspace", testWorkspaceID, "--project", testProjectID)
	assertNoError(t, err)

	assertContains(t, gotQuery, "workspaceId="+testWorkspaceID)
	assertContains(t, gotQuery, "projectId="+testProjectID)
}

// TestResolveWorkspaceID_ErrorsWithoutAnySource confirms the error path
// still fires with a helpful message when there's no flag, no futrou.json,
// and no login default to fall back to.

func TestResolveWorkspaceID_ErrorsWithoutAnySource(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	ts := newTestServer(t)
	ts.on("GET", "/v2/workspaces", respond(200, []map[string]any{}))                                                     // the account has none
	ts.on("GET", "/v2/auth/context", respond(200, map[string]any{"user": map[string]any{"id": "u1", "email": "a@b.c"}})) // a token of no workspace
	_, err := runArgs(t, ts, "storages", "show", "x")
	assertError(t, err)
	if err != nil {
		assertContains(t, err.Error(), "no workspace specified")
	}
}

const wsID = "11111111-1111-1111-1111-111111111111"

// Every project-scoped listing covers all projects of the workspace: the one chosen
// with --workspace, else the login's default. Only --project narrows it.
func TestListsUseTheDefaultWorkspaceAndProject(t *testing.T) {
	collections := map[string][]string{
		"/v2/serverlets": {"serverlet", "ls"},
		"/v2/networks":   {"network", "ls"},
		"/v2/proxies":    {"proxy", "ls"},
		"/v2/dns":        {"dns", "ls"},
		"/v2/storages":   {"storage", "ls"},
	}
	for path, args := range collections {
		t.Run(path, func(t *testing.T) {
			ts := newTestServer(t)
			writeCLIConfig(t, ts.URL, "33333333-3333-3333-3333-333333333333")
			var query url.Values
			ts.on("GET", "/v2/workspaces/33333333-3333-3333-3333-333333333333/projects", respond(200, []any{map[string]any{"id": "proj-default", "name": "default"}}))
			ts.on("GET", path, func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.Query()
				respond(200, []any{})(w, r)
			})
			_, err := runArgs(t, ts, args...)
			assertNoError(t, err)
			if query.Get("workspaceId") != "33333333-3333-3333-3333-333333333333" || query.Has("projectId") {
				t.Fatalf("query = %v, want the default workspace and no project", query)
			}
			// --project narrows it
			_, err = runArgs(t, ts, append(append([]string{}, args...), "--project", "default")...)
			assertNoError(t, err)
			if query.Get("projectId") != "proj-default" {
				t.Fatalf("query = %v, want --project to narrow it", query)
			}
		})
	}
}

func TestListsAcceptAWorkspaceAndProjectID(t *testing.T) {
	const ws, proj = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	for path, args := range map[string][]string{
		"/v2/serverlets": {"serverlet", "ls"},
		"/v2/networks":   {"network", "ls"},
		"/v2/proxies":    {"proxy", "ls"},
		"/v2/dns":        {"dns", "ls"},
		"/v2/storages":   {"storage", "ls"},
	} {
		t.Run(path, func(t *testing.T) {
			ts := newTestServer(t)
			var query url.Values
			ts.on("GET", path, func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.Query()
				respond(200, []any{})(w, r)
			})
			_, err := runArgs(t, ts, append(args, "--workspace", ws, "--project", proj)...)
			assertNoError(t, err)
			if query.Get("workspaceId") != ws || query.Get("projectId") != proj {
				t.Fatalf("query = %v", query)
			}
		})
	}
}

// Servers and projects belong to a workspace, so only the workspace is selected.
func TestWorkspaceListsUseTheDefaultWorkspace(t *testing.T) {
	for path, args := range map[string][]string{"/v2/servers": {"server", "ls"}, "/v2/projects": {"project", "ls"}} {
		t.Run(path, func(t *testing.T) {
			ts := newTestServer(t)
			writeCLIConfig(t, ts.URL, "33333333-3333-3333-3333-333333333333")
			var query url.Values
			ts.on("GET", path, func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.Query()
				respond(200, []any{})(w, r)
			})
			_, err := runArgs(t, ts, args...)
			assertNoError(t, err)
			if query.Get("workspaceId") != "33333333-3333-3333-3333-333333333333" || query.Get("projectId") != "" {
				t.Fatalf("query = %v, want only the default workspace", query)
			}
		})
	}
}

// A list without a workspace is Cloud's to answer; what it refuses is shown as it says it.
func TestListWithoutAnyWorkspaceShowsWhatCloudSays(t *testing.T) {
	ts := newTestServer(t)
	t.Setenv("HOME", t.TempDir())
	ts.on("GET", "/v2/serverlets", respond(400, fixtureAPIError("No workspaceId provided")))
	_, err := runArgs(t, ts, "serverlet", "ls")
	assertError(t, err)
	assertContains(t, err.Error(), "No workspaceId provided")
}
