package commands

import (
	"futrou-cli/src/apiclient"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestStorageFilesList(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files/uploads", respond(200, []interface{}{
		map[string]interface{}{"name": "a.txt", "type": "file", "size": 12},
	}))

	out, err := runArgs(t, ts, "storages", "files", "list", "00000000-0000-4000-8000-700000000001", "uploads")
	assertNoError(t, err)
	assertContains(t, out, "a.txt")
}

func TestStorageFilesInfo(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files/uploads/a.txt", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("info") != "true" {
			t.Fatalf("expected info=true query param, got %s", r.URL.RawQuery)
		}
		respond(200, map[string]interface{}{"name": "a.txt", "size": 12})(w, r)
	})

	out, err := runArgs(t, ts, "storages", "files", "info", "00000000-0000-4000-8000-700000000001", "uploads/a.txt")
	assertNoError(t, err)
	assertContains(t, out, "a.txt")
}

func TestStorageFilesUploadAndDownload(t *testing.T) {
	ts := newTestServer(t)
	var uploadedBody []byte
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-700000000001/files/remote.txt", func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 1024)
		n, _ := r.Body.Read(buf)
		uploadedBody = buf[:n]
		w.WriteHeader(http.StatusNoContent)
	})
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files/remote.txt", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("info") == "true" {
			respond(200, map[string]interface{}{"name": "remote.txt", "path": "remote.txt", "isDir": false, "size": 11})(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte("hello world"))
	})

	dir := t.TempDir()
	localPath := filepath.Join(dir, "local.txt")
	if err := os.WriteFile(localPath, []byte("hello world"), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := runArgs(t, ts, "storages", "files", "upload", "00000000-0000-4000-8000-700000000001", localPath, "remote.txt")
	assertNoError(t, err)
	assertContains(t, out, "uploaded")
	if string(uploadedBody) != "hello world" {
		t.Errorf("expected uploaded body %q, got %q", "hello world", uploadedBody)
	}

	downloadPath := filepath.Join(dir, "downloaded.txt")
	out, err = runArgs(t, ts, "storages", "files", "download", "00000000-0000-4000-8000-700000000001", "remote.txt", downloadPath)
	assertNoError(t, err)
	assertContains(t, out, "Downloaded")
	data, err := os.ReadFile(downloadPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello world" {
		t.Errorf("expected downloaded content %q, got %q", "hello world", data)
	}
}

func TestStorageFilesMkdir(t *testing.T) {
	ts := newTestServer(t)
	called := false
	ts.on("POST", "/v2/storages/00000000-0000-4000-8000-700000000001/files/mkdir/new-folder", func(w http.ResponseWriter, r *http.Request) {
		called = true
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "storages", "files", "mkdir", "00000000-0000-4000-8000-700000000001", "new-folder")
	assertNoError(t, err)
	assertContains(t, out, "created")
	if !called {
		t.Error("mkdir endpoint was not called")
	}
}

func TestStorageFilesMove(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/storages/00000000-0000-4000-8000-700000000001/files/move/old.txt", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "storages", "files", "move", "00000000-0000-4000-8000-700000000001", "old.txt", "new.txt")
	assertNoError(t, err)
	assertContains(t, out, "Moved")
	if received["dest"] != "new.txt" {
		t.Errorf("expected dest=new.txt, got %v", received["dest"])
	}
}

func TestStorageFilesRm(t *testing.T) {
	ts := newTestServer(t)
	called := false
	ts.on("DELETE", "/v2/storages/00000000-0000-4000-8000-700000000001/files/old.txt", func(w http.ResponseWriter, r *http.Request) {
		called = true
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "storages", "files", "rm", "00000000-0000-4000-8000-700000000001", "old.txt")
	assertNoError(t, err)
	assertContains(t, out, "Deleted")
	if !called {
		t.Error("DELETE was not called")
	}
}

func TestStorageFilesRm_recursive(t *testing.T) {
	ts := newTestServer(t)
	ts.on("DELETE", "/v2/storages/00000000-0000-4000-8000-700000000001/files/folder", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("recursive") != "true" {
			t.Fatalf("expected recursive=true query param, got %s", r.URL.RawQuery)
		}
		respondEmpty(w, r)
	})

	_, err := runArgs(t, ts, "storages", "files", "rm", "--recursive", "00000000-0000-4000-8000-700000000001", "folder")
	assertNoError(t, err)
}

func TestStorageFilesList_glob(t *testing.T) {
	ts := newTestServer(t)
	mockStorageTree(ts, "00000000-0000-4000-8000-700000000001", nil)

	out, err := runArgs(t, ts, "storages", "files", "list", "00000000-0000-4000-8000-700000000001", "images/*")
	assertNoError(t, err)
	assertContains(t, out, "cat.png")
	assertContains(t, out, "dog.png")
	if strings.Contains(out, "notes.txt") {
		t.Errorf("expected notes.txt to be excluded from images/* glob, got %s", out)
	}
}

func TestStorageFilesList_recursiveGlob(t *testing.T) {
	ts := newTestServer(t)
	mockStorageTree(ts, "00000000-0000-4000-8000-700000000001", nil)

	out, err := runArgs(t, ts, "storages", "files", "list", "00000000-0000-4000-8000-700000000001", "**/*.png")
	assertNoError(t, err)
	assertContains(t, out, "cat.png")
	assertContains(t, out, "dog.png")
}

func TestStorageFilesRm_glob(t *testing.T) {
	ts := newTestServer(t)
	mockStorageTree(ts, "00000000-0000-4000-8000-700000000001", nil)
	var deleted []string
	ts.on("DELETE", "/v2/storages/00000000-0000-4000-8000-700000000001/files/images/cat.png", func(w http.ResponseWriter, r *http.Request) {
		deleted = append(deleted, "images/cat.png")
		respondEmpty(w, r)
	})
	ts.on("DELETE", "/v2/storages/00000000-0000-4000-8000-700000000001/files/images/dog.png", func(w http.ResponseWriter, r *http.Request) {
		deleted = append(deleted, "images/dog.png")
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "storages", "files", "rm", "00000000-0000-4000-8000-700000000001", "images/*.png")
	assertNoError(t, err)
	assertContains(t, out, "Deleted 2 file(s)")
	if len(deleted) != 2 {
		t.Fatalf("expected 2 deletes, got %v", deleted)
	}
}

func TestStorageFilesUpload_globAndFolder(t *testing.T) {
	ts := newTestServer(t)
	var uploaded []string
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-700000000001/files/dest/a.txt", func(w http.ResponseWriter, r *http.Request) {
		uploaded = append(uploaded, "dest/a.txt")
		w.WriteHeader(http.StatusNoContent)
	})
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-700000000001/files/dest/b.log", func(w http.ResponseWriter, r *http.Request) {
		uploaded = append(uploaded, "dest/b.log")
		w.WriteHeader(http.StatusNoContent)
	})
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-700000000001/files/dest/c.skip", func(w http.ResponseWriter, r *http.Request) {
		uploaded = append(uploaded, "dest/c.skip")
		w.WriteHeader(http.StatusNoContent)
	})

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.log"), []byte("b"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "c.skip"), []byte("c"), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := runArgs(t, ts, "storages", "files", "upload", "00000000-0000-4000-8000-700000000001", filepath.Join(dir, "*.txt"), "dest")
	assertNoError(t, err)
	assertContains(t, out, "Uploaded 1 file(s)")
	if len(uploaded) != 1 || uploaded[0] != "dest/a.txt" {
		t.Fatalf("expected only a.txt uploaded, got %v", uploaded)
	}

	uploaded = nil
	out, err = runArgs(t, ts, "storages", "files", "upload", "00000000-0000-4000-8000-700000000001", dir, "dest")
	assertNoError(t, err)
	assertContains(t, out, "Uploaded 3 file(s)")
	if len(uploaded) != 3 {
		t.Fatalf("expected all 3 files uploaded, got %v", uploaded)
	}
}

func TestStorageFilesDownload_glob(t *testing.T) {
	ts := newTestServer(t)
	mockStorageTree(ts, "00000000-0000-4000-8000-700000000001", nil)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files/images/cat.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte("cat-bytes"))
	})
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files/images/dog.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte("dog-bytes"))
	})

	dir := t.TempDir()
	out, err := runArgs(t, ts, "storages", "files", "download", "00000000-0000-4000-8000-700000000001", "images/*.png", dir)
	assertNoError(t, err)
	assertContains(t, out, "Downloaded 2 file(s)")

	cat, err := os.ReadFile(filepath.Join(dir, "cat.png"))
	if err != nil || string(cat) != "cat-bytes" {
		t.Fatalf("expected cat.png downloaded, got %v %q", err, cat)
	}
	dog, err := os.ReadFile(filepath.Join(dir, "dog.png"))
	if err != nil || string(dog) != "dog-bytes" {
		t.Fatalf("expected dog.png downloaded, got %v %q", err, dog)
	}
}

func TestStorageFilesUpload_missingLocalFile(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "storages", "files", "upload", "00000000-0000-4000-8000-700000000001", "/no/such/file.txt", "dest.txt")
	assertError(t, err)
}

func TestStorageFilesUpload_apiErrorStatus(t *testing.T) {
	ts := newTestServer(t)
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-700000000001/files/dest.txt", respond(500, map[string]interface{}{"message": "disk full"}))

	dir := t.TempDir()
	localPath := filepath.Join(dir, "local.txt")
	if err := os.WriteFile(localPath, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := runArgs(t, ts, "storages", "files", "upload", "00000000-0000-4000-8000-700000000001", localPath, "dest.txt")
	assertError(t, err)
}

func TestStorageFilesDownload_apiErrorStatus(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files/missing.txt", respond(404, map[string]interface{}{"message": "not found"}))

	dir := t.TempDir()
	_, err := runArgs(t, ts, "storages", "files", "download", "00000000-0000-4000-8000-700000000001", "missing.txt", filepath.Join(dir, "out.txt"))
	assertError(t, err)
}

func TestStorageFilesList_globNoMatches(t *testing.T) {
	ts := newTestServer(t)
	mockStorageTree(ts, "00000000-0000-4000-8000-700000000001", nil)

	out, err := runArgs(t, ts, "storages", "files", "list", "00000000-0000-4000-8000-700000000001", "**/*.gif")
	assertNoError(t, err)
	assertContains(t, out, "No results.")
}

func TestStorageFilesRm_globNoMatches(t *testing.T) {
	ts := newTestServer(t)
	mockStorageTree(ts, "00000000-0000-4000-8000-700000000001", nil)

	_, err := runArgs(t, ts, "storages", "files", "rm", "00000000-0000-4000-8000-700000000001", "**/*.gif")
	assertError(t, err)
}

func TestStorageFilesDownload_globNoMatches(t *testing.T) {
	ts := newTestServer(t)
	mockStorageTree(ts, "00000000-0000-4000-8000-700000000001", nil)

	dir := t.TempDir()
	_, err := runArgs(t, ts, "storages", "files", "download", "00000000-0000-4000-8000-700000000001", "**/*.gif", dir)
	assertError(t, err)
}

func TestStorageFilesUpload_globNoMatches(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := runArgs(t, ts, "storages", "files", "upload", "00000000-0000-4000-8000-700000000001", filepath.Join(dir, "*.gif"), "dest")
	assertError(t, err)
}

func TestStoragePath(t *testing.T) {
	for in, want := range map[[3]string]string{
		{"files", "00000000-0000-4000-8000-500000000001", ""}:         "/v2/storages/00000000-0000-4000-8000-500000000001/files",
		{"files", "00000000-0000-4000-8000-500000000001", "/"}:        "/v2/storages/00000000-0000-4000-8000-500000000001/files",
		{"files", "00000000-0000-4000-8000-500000000001", "a/b.txt"}:  "/v2/storages/00000000-0000-4000-8000-500000000001/files/a/b.txt",
		{"files", "00000000-0000-4000-8000-500000000001", "/a/b.txt"}: "/v2/storages/00000000-0000-4000-8000-500000000001/files/a/b.txt",
		{"sync", "00000000-0000-4000-8000-500000000001", "dir"}:       "/v2/storages/00000000-0000-4000-8000-500000000001/sync/dir",
	} {
		if got := storagePath(in[0], in[1], in[2]); got != want {
			t.Errorf("storagePath%v = %q, want %q", in, got, want)
		}
	}
}

func TestResolveLocalTargets(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"a.txt": "a", "b.log": "b", "sub/c.txt": "c", "sub/deep/d.txt": "d"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	rels := func(files []localFile) string {
		var out []string
		for _, f := range files {
			out = append(out, f.RelPath)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}

	if files, err := resolveLocalTargets(filepath.Join(dir, "a.txt")); err != nil || rels(files) != "a.txt" {
		t.Fatalf("single file: %v, %v", rels(files), err)
	}
	if files, err := resolveLocalTargets(dir); err != nil || rels(files) != "a.txt,b.log,sub/c.txt,sub/deep/d.txt" {
		t.Fatalf("directory: %v, %v", rels(files), err)
	}
	if files, err := resolveLocalTargets(filepath.Join(dir, "*.txt")); err != nil || rels(files) != "a.txt" {
		t.Fatalf("glob in the top directory: %v, %v", rels(files), err)
	}
	if files, err := resolveLocalTargets(filepath.Join(dir, "**", "*.txt")); err != nil || rels(files) != "a.txt,sub/c.txt,sub/deep/d.txt" {
		t.Fatalf("recursive glob: %v, %v", rels(files), err)
	}
	if files, err := resolveLocalTargets(filepath.Join(dir, "*.zip")); err != nil || len(files) != 0 {
		t.Fatalf("a glob without matches is empty, not an error: %v, %v", rels(files), err)
	}
	if _, err := resolveLocalTargets(filepath.Join(dir, "missing.txt")); err == nil {
		t.Fatal("a missing file must fail")
	}
	if _, err := resolveLocalTargets(filepath.Join(dir, "missing", "*.txt")); err == nil {
		t.Fatal("a glob below a missing directory must fail")
	}
	if _, err := walkLocalDir(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("walking a missing directory must fail")
	}
}

func TestListStorageFilesRecursivePagesAndDescends(t *testing.T) {
	ts := newTestServer(t)
	var requests []string
	entries := func(items ...map[string]any) map[string]any {
		return map[string]any{"entries": items, "total": len(items)}
	}
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/files", func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RawQuery)
		respond(200, entries(
			map[string]any{"name": "top.txt", "path": "top.txt", "isDir": false},
			map[string]any{"name": "docs", "path": "docs", "isDir": true},
		))(w, r)
	})
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/files/docs", func(w http.ResponseWriter, r *http.Request) {
		offset := r.URL.Query().Get("offset")
		requests = append(requests, "docs?"+r.URL.RawQuery)
		switch offset {
		case "0": // two pages: the first reports a total of 3
			respond(200, map[string]any{"total": 3, "entries": []map[string]any{
				{"name": "a.md", "path": "docs/a.md"}, {"name": "b.md", "path": "docs/b.md"}}})(w, r)
		default:
			respond(200, map[string]any{"total": 3, "entries": []map[string]any{{"name": "c.md", "path": "docs/c.md"}}})(w, r)
		}
	})
	client := apiclient.NewApiClientWithToken(ts.URL, "token")
	files, err := listStorageFilesRecursive(client, "00000000-0000-4000-8000-500000000001", "")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	sort.Strings(paths)
	if strings.Join(paths, ",") != "docs/a.md,docs/b.md,docs/c.md,top.txt" {
		t.Fatalf("files = %v (requests %v)", paths, requests)
	}

	bad := newTestServer(t)
	bad.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/files", respond(500, map[string]string{"message": "boom"}))
	if _, err := listStorageFilesRecursive(apiclient.NewApiClientWithToken(bad.URL, "t"), "00000000-0000-4000-8000-500000000001", ""); err == nil {
		t.Fatal("a failing listing must be reported")
	}
}

func TestStorageFileTransfersReportAPIFailures(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "f.txt")
	os.WriteFile(local, []byte("x"), 0644)

	for name, args := range map[string][]string{
		"upload":   {"storage", "file", "upload", "00000000-0000-4000-8000-500000000001", local, "f.txt"},
		"download": {"storage", "file", "download", "00000000-0000-4000-8000-500000000001", "f.txt", filepath.Join(dir, "out.txt")},
		"list":     {"storage", "file", "ls", "00000000-0000-4000-8000-500000000001"},
		"info":     {"storage", "file", "info", "00000000-0000-4000-8000-500000000001", "f.txt"},
		"mkdir":    {"storage", "file", "mkdir", "00000000-0000-4000-8000-500000000001", "d"},
		"move":     {"storage", "file", "move", "00000000-0000-4000-8000-500000000001", "a", "b"},
		"rm":       {"storage", "file", "rm", "00000000-0000-4000-8000-500000000001", "f.txt"},
		"sync":     {"storage", "sync", "00000000-0000-4000-8000-500000000001", "/", dir},
	} {
		t.Run(name, func(t *testing.T) {
			ts := newTestServer(t)
			ts.fallback = func(w http.ResponseWriter, r *http.Request) bool {
				respond(500, map[string]string{"message": "boom"})(w, r)
				return true
			}
			if _, err := runArgs(t, ts, args...); err == nil {
				t.Fatalf("%v must fail when the API answers 500", args)
			}
		})
	}
}

func TestDownloadAndUploadHelpers(t *testing.T) {
	dir := t.TempDir()
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/files/nested/f.txt", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("payload")) })
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-500000000001/files/gone.txt", respond(404, map[string]string{"message": "not found"}))
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-500000000001/files/up.txt", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-500000000001/files/denied.txt", respond(403, map[string]string{"message": "no"}))
	client := apiclient.NewApiClientWithToken(ts.URL, "token")

	// the local directory is created on demand
	target := filepath.Join(dir, "a", "b", "f.txt")
	if err := downloadOneFile(client, "00000000-0000-4000-8000-500000000001", "nested/f.txt", target); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "payload" {
		t.Fatalf("downloaded %q", data)
	}
	if err := downloadOneFile(client, "00000000-0000-4000-8000-500000000001", "gone.txt", filepath.Join(dir, "gone.txt")); err == nil {
		t.Fatal("a missing remote file must fail")
	}
	// the target cannot be created below a regular file
	blocker := filepath.Join(dir, "blocker")
	os.WriteFile(blocker, []byte("x"), 0644)
	if err := downloadOneFile(client, "00000000-0000-4000-8000-500000000001", "nested/f.txt", filepath.Join(blocker, "f.txt")); err == nil {
		t.Fatal("an uncreatable directory must fail")
	}
	// the target path is a directory
	if err := downloadOneFile(client, "00000000-0000-4000-8000-500000000001", "nested/f.txt", dir); err == nil {
		t.Fatal("writing over a directory must fail")
	}

	src := filepath.Join(dir, "src.txt")
	os.WriteFile(src, []byte("data"), 0644)
	if err := uploadOneFile(client, "00000000-0000-4000-8000-500000000001", src, "up.txt"); err != nil {
		t.Fatal(err)
	}
	if err := uploadOneFile(client, "00000000-0000-4000-8000-500000000001", src, "denied.txt"); err == nil {
		t.Fatal("a refused upload must fail")
	}
	if err := uploadOneFile(client, "00000000-0000-4000-8000-500000000001", filepath.Join(dir, "missing"), "up.txt"); err == nil {
		t.Fatal("a missing local file must fail")
	}
}

func TestStorageFilesUploadAndDownloadDefaultToTheCurrentFolder(t *testing.T) {
	dir := t.TempDir()
	ts, calls := oneWaySyncServer(t, dir)
	withWorkingDirectory(t, dir)
	_, err := runArgs(t, ts, "storages", "files", "upload", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	if len(*calls) == 0 || (*calls)[0] != "put local-only.txt" {
		t.Fatalf("upload with no paths sends the current folder to the root: %v", *calls)
	}
	*calls = nil
	_, err = runArgs(t, ts, "storages", "files", "download", "00000000-0000-4000-8000-700000000001")
	assertNoError(t, err)
	if data, err := os.ReadFile(filepath.Join(dir, "remote-only.txt")); err != nil || string(data) != "remote" {
		t.Fatalf("download with no paths fetches the whole storage into ./: %q %v", data, err)
	}
}

// A folder is answered as {"entries": [...]}: the listing is a table of its files, not the raw JSON object.
func TestStorageFileLsShowsAFoldersEntriesAsATable(t *testing.T) {
	ts := newTestServer(t)
	writeCLIConfig(t, ts.URL, logsWorkspace) // the login default: a name is looked up in a workspace
	ts.on("GET", "/v2/storages", respond(200, []any{map[string]any{"id": "00000000-0000-4000-8000-300000000001", "name": "web"}}))
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-300000000001/files", respond(200, map[string]any{
		"entries": []any{map[string]any{"name": "index.html", "path": "index.html", "size": 12}}, "total": 1}))
	out, err := runArgs(t, ts, "storage", "file", "ls", "web")
	assertNoError(t, err)
	assertContains(t, out, "index.html")
	if strings.Contains(out, `"entries"`) {
		t.Errorf("the raw answer was printed:\n%s", out)
	}
}
