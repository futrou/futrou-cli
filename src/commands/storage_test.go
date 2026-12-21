package commands

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const testWorkspaceID = "11111111-1111-1111-1111-111111111111"
const testProjectID = "22222222-2222-2222-2222-222222222222"

func TestStoragesList(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages", respond(200, []interface{}{fixtureStorage()}))

	out, err := runArgs(t, ts, "storages", "list", "--workspace", testWorkspaceID, "--project", testProjectID)
	assertNoError(t, err)
	assertContains(t, out, "00000000-0000-4000-8000-700000000001")
	assertContains(t, out, "my-storage")
}

func TestStoragesList_empty(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages", respond(200, []interface{}{}))

	out, err := runArgs(t, ts, "storages", "list", "--workspace", testWorkspaceID, "--project", testProjectID)
	assertNoError(t, err)
	assertContains(t, out, "No results.")
}

func TestStoragesList_requiresAuth(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgsNoAuth(t, ts, "storages", "list")
	assertError(t, err)
}

func TestStoragesGet(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001", respond(200, fixtureStorage()))

	out, err := runArgs(t, ts, "storages", "get", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	assertContains(t, out, "00000000-0000-4000-8000-700000000001")
}

func TestStoragesGet_missingID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "storages", "get")
	assertError(t, err)
}

func TestStoragesCreate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureStorage())(w, r)
	})

	out, err := runArgs(t, ts, "storages", "create", "--name", "my-storage", "--size", "5",
		"--workspace", testWorkspaceID, "--project", testProjectID)
	assertNoError(t, err)
	assertContains(t, out, "created")

	if received["name"] != "my-storage" {
		t.Errorf("expected name=my-storage, got %v", received["name"])
	}
	if received["size"] != float64(5) {
		t.Errorf("expected size=5, got %v", received["size"])
	}
	if received["workspaceId"] != testWorkspaceID {
		t.Errorf("expected workspaceId to be resolved, got %v", received["workspaceId"])
	}
	if received["projectId"] != testProjectID {
		t.Errorf("expected projectId to be resolved, got %v", received["projectId"])
	}
}

func TestStoragesCreate_requiresAuth(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgsNoAuth(t, ts, "storages", "create", "--name", "x", "--size", "1")
	assertError(t, err)
}

func TestStoragesUpdate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("PATCH", "/v2/storages/00000000-0000-4000-8000-700000000001", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(200, fixtureStorage())(w, r)
	})

	out, err := runArgs(t, ts, "storages", "update", "--name", "new-name", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	assertContains(t, out, "updated")
	if received["name"] != "new-name" {
		t.Errorf("expected name=new-name, got %v", received["name"])
	}
}

func TestStoragesUpdate_noFields(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "storages", "update", "00000000-0000-4000-8000-700000000001")
	assertError(t, err)
}

func TestStoragesDelete(t *testing.T) {
	ts := newTestServer(t)
	called := false
	ts.on("DELETE", "/v2/storages/00000000-0000-4000-8000-700000000001", func(w http.ResponseWriter, r *http.Request) {
		called = true
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "storages", "delete", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	assertContains(t, out, "deleted")
	if !called {
		t.Error("DELETE was not called")
	}
}

func TestStoragesInstances(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/instances", respond(200, []interface{}{
		map[string]interface{}{"id": "inst-1", "status": "ready"},
	}))

	out, err := runArgs(t, ts, "storages", "instances", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	assertContains(t, out, "inst-1")
}

func TestStoragesLogs(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/logs", respond(200, []interface{}{
		map[string]interface{}{"ts": "2026-01-01T00:00:00Z", "msg": "ready"},
	}))

	out, err := runArgs(t, ts, "storages", "logs", "--live=false", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	assertContains(t, out, "ready")
}

func TestStoragesLogs_tail(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/logs/tail", respond(200, []interface{}{
		map[string]interface{}{"ts": "2026-01-01T00:00:00Z", "msg": "tailed"},
	}))

	out, err := runArgs(t, ts, "storages", "logs", "--live=false", "--tail", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	assertContains(t, out, "tailed")
}

func TestStoragesCreate_sizeIsOptional(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureStorage())(w, r)
	})
	_, err := runArgs(t, ts, "storages", "create", "--name", "s", "--workspace", testWorkspaceID, "--project", testProjectID)
	assertNoError(t, err)
	if _, ok := received["size"]; ok {
		t.Errorf("size must not be sent when not set: %v", received)
	}
}

func TestStoragesUpdate_size(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("PATCH", "/v2/storages/00000000-0000-4000-8000-500000000001", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(200, fixtureStorage())(w, r)
	})
	_, err := runArgs(t, ts, "storages", "update", "--size", "0.5", "00000000-0000-4000-8000-500000000001")
	assertNoError(t, err)
	if received["size"] != 0.5 {
		t.Errorf("size = %v", received["size"])
	}
	_, err = runArgs(t, ts, "storages", "update", "00000000-0000-4000-8000-500000000001")
	assertError(t, err)
}

// mockStorageTree serves a small recursive file tree for glob/sync tests:
//
//	images/cat.png
//	images/dog.png
//	notes.txt
func mockStorageTree(ts *testServer, id string, modified map[string]string) {
	entriesFor := func(dir string) []map[string]interface{} {
		switch dir {
		case "":
			return []map[string]interface{}{
				{"name": "images", "path": "images", "isDir": true, "size": 4096, "modifiedAt": "2026-01-01T00:00:00Z"},
				{"name": "notes.txt", "path": "notes.txt", "isDir": false, "size": 5, "modifiedAt": modifiedOrDefault(modified, "notes.txt")},
			}
		case "images":
			return []map[string]interface{}{
				{"name": "cat.png", "path": "images/cat.png", "isDir": false, "size": 100, "modifiedAt": modifiedOrDefault(modified, "images/cat.png")},
				{"name": "dog.png", "path": "images/dog.png", "isDir": false, "size": 200, "modifiedAt": modifiedOrDefault(modified, "images/dog.png")},
			}
		default:
			return nil
		}
	}
	handler := func(dir string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			entries := entriesFor(dir)
			respond(200, map[string]interface{}{"entries": entries, "limit": 200, "offset": 0, "path": dir, "total": len(entries)})(w, r)
		}
	}
	ts.on("GET", "/v2/storages/"+id+"/files", handler(""))
	ts.on("GET", "/v2/storages/"+id+"/files/images", handler("images"))
}

func modifiedOrDefault(modified map[string]string, path string) string {
	if v, ok := modified[path]; ok {
		return v
	}
	return "2026-01-01T00:00:00Z"
}

func oneWaySyncServer(t *testing.T, dir string) (*testServer, *[]string) {
	t.Helper()
	ts := newTestServer(t)
	if err := os.WriteFile(filepath.Join(dir, "local-only.txt"), []byte("local"), 0644); err != nil {
		t.Fatal(err)
	}
	const files = "/v2/storages/00000000-0000-4000-8000-700000000001/files"
	ts.on("GET", files, respond(200, map[string]interface{}{
		"entries": []interface{}{map[string]interface{}{"name": "remote-only.txt", "path": "remote-only.txt", "type": "file", "size": 6, "modifiedAt": "2030-01-01T00:00:00Z"}},
		"limit":   200, "offset": 0, "path": "", "total": 1,
	}))
	var calls []string
	ts.on("PUT", files+"/local-only.txt", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "put local-only.txt")
		w.WriteHeader(http.StatusNoContent)
	})
	ts.on("GET", files+"/remote-only.txt", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "get remote-only.txt")
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("remote"))
	})
	return ts, &calls
}
