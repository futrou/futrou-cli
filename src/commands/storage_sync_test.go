package commands

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageSync_uploadsNewerLocalAndDownloadsNewerRemote(t *testing.T) {
	ts := newTestServer(t)

	dir := t.TempDir()
	// local-only.txt exists only locally -> should upload.
	if err := os.WriteFile(filepath.Join(dir, "local-only.txt"), []byte("local"), 0644); err != nil {
		t.Fatal(err)
	}
	// shared.txt exists on both sides; make the local copy newer.
	if err := os.WriteFile(filepath.Join(dir, "shared.txt"), []byte("newer-local"), 0644); err != nil {
		t.Fatal(err)
	}
	newLocalTime := time.Now().Add(1 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "shared.txt"), newLocalTime, newLocalTime); err != nil {
		t.Fatal(err)
	}

	remoteEntries := []map[string]interface{}{
		{"name": "shared.txt", "path": "shared.txt", "isDir": false, "size": 3, "modifiedAt": "2020-01-01T00:00:00Z"},
		{"name": "remote-only.txt", "path": "remote-only.txt", "isDir": false, "size": 6, "modifiedAt": "2026-01-01T00:00:00Z"},
	}
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files", respond(200, map[string]interface{}{
		"entries": remoteEntries, "limit": 200, "offset": 0, "path": "", "total": len(remoteEntries),
	}))

	var uploadedShared bool
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-700000000001/files/shared.txt", func(w http.ResponseWriter, r *http.Request) {
		uploadedShared = true
		w.WriteHeader(http.StatusNoContent)
	})
	var uploadedLocalOnly bool
	ts.on("PUT", "/v2/storages/00000000-0000-4000-8000-700000000001/files/local-only.txt", func(w http.ResponseWriter, r *http.Request) {
		uploadedLocalOnly = true
		w.WriteHeader(http.StatusNoContent)
	})
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files/remote-only.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("remote"))
	})

	out, err := runArgs(t, ts, "storages", "sync", "00000000-0000-4000-8000-700000000001", "", dir)
	assertNoError(t, err)
	assertContains(t, out, "2 uploaded")
	if !uploadedShared {
		t.Error("expected shared.txt (newer locally) to be uploaded")
	}
	if !uploadedLocalOnly {
		t.Error("expected local-only.txt to be uploaded")
	}
	data, err := os.ReadFile(filepath.Join(dir, "remote-only.txt"))
	if err != nil || string(data) != "remote" {
		t.Fatalf("expected remote-only.txt downloaded, got %v %q", err, data)
	}
}

func TestStorageUpload_sendsOnlyLocalFiles(t *testing.T) {
	dir := t.TempDir()
	ts, calls := oneWaySyncServer(t, dir)
	out, err := runArgs(t, ts, "storage", "upload", "00000000-0000-4000-8000-700000000001", "", dir)
	assertNoError(t, err)
	assertContains(t, out, "1 uploaded, 0 downloaded")
	if len(*calls) != 1 || (*calls)[0] != "put local-only.txt" {
		t.Fatalf("calls = %v", *calls)
	}
	if _, err := os.Stat(filepath.Join(dir, "remote-only.txt")); err == nil {
		t.Fatal("upload must not download")
	}
}

func TestStorageDownload_fetchesOnlyRemoteFiles(t *testing.T) {
	dir := t.TempDir()
	ts, calls := oneWaySyncServer(t, dir)
	out, err := runArgs(t, ts, "storage", "download", "00000000-0000-4000-8000-700000000001", "", dir)
	assertNoError(t, err)
	assertContains(t, out, "0 uploaded, 1 downloaded")
	if len(*calls) != 1 || (*calls)[0] != "get remote-only.txt" {
		t.Fatalf("calls = %v", *calls)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "remote-only.txt")); err != nil || string(data) != "remote" {
		t.Fatalf("remote-only.txt = %q %v", data, err)
	}
}

func TestStorageSync_hasNoDryRun(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "storage", "sync", "--dry-run", "00000000-0000-4000-8000-700000000001", "", t.TempDir())
	assertError(t, err)
}

func TestStorageSync_missingLocalDirIsCreated(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages/00000000-0000-4000-8000-700000000001/files", respond(200, map[string]interface{}{
		"entries": []interface{}{}, "limit": 200, "offset": 0, "path": "", "total": 0,
	}))

	dir := t.TempDir()
	localDir := filepath.Join(dir, "does-not-exist-yet")
	out, err := runArgs(t, ts, "storages", "sync", "00000000-0000-4000-8000-700000000001", "", localDir)
	assertNoError(t, err)
	assertContains(t, out, "0 uploaded, 0 downloaded, 0 up to date")
	if info, statErr := os.Stat(localDir); statErr != nil || !info.IsDir() {
		t.Fatalf("expected sync to create %s", localDir)
	}
}

func TestStorageSync_localPathIsFileErrors(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	filePath := filepath.Join(dir, "not-a-dir.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := runArgs(t, ts, "storages", "sync", "00000000-0000-4000-8000-700000000001", "", filePath)
	assertError(t, err)
}
