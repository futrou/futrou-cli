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

// fileModTime is an os.FileInfo that only knows its modification time.
type fileModTime struct {
	os.FileInfo
	at time.Time
}

func (f fileModTime) ModTime() time.Time { return f.at }

func TestDecideSync(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	both := func(localAge, remoteAge time.Duration) *syncSide {
		return &syncSide{
			relPath: "f.txt",
			local:   &localFile{Info: fileModTime{at: now.Add(localAge)}},
			remote:  &storageFileEntry{ModifiedAt: now.Add(remoteAge)},
		}
	}
	localOnly := &syncSide{relPath: "f.txt", local: &localFile{Info: fileModTime{at: now}}}
	remoteOnly := &syncSide{relPath: "f.txt", remote: &storageFileEntry{ModifiedAt: now}}

	cases := []struct {
		name      string
		side      *syncSide
		direction string
		want      syncAction
		reason    string
	}{
		{"new local file, both ways", localOnly, syncBoth, syncUpload, "new locally"},
		{"new local file, up", localOnly, syncUp, syncUpload, "new locally"},
		{"new local file, down", localOnly, syncDown, syncIgnore, ""},
		{"new remote file, both ways", remoteOnly, syncBoth, syncDownload, "new remotely"},
		{"new remote file, down", remoteOnly, syncDown, syncDownload, "new remotely"},
		{"new remote file, up", remoteOnly, syncUp, syncIgnore, ""},
		{"local newer, both ways", both(time.Minute, 0), syncBoth, syncUpload, "local newer"},
		{"local newer, up", both(time.Minute, 0), syncUp, syncUpload, "local newer"},
		{"local newer, down", both(time.Minute, 0), syncDown, syncUpToDate, ""},
		{"remote newer, both ways", both(0, time.Minute), syncBoth, syncDownload, "remote newer"},
		{"remote newer, down", both(0, time.Minute), syncDown, syncDownload, "remote newer"},
		{"remote newer, up", both(0, time.Minute), syncUp, syncUpToDate, ""},
		{"same time", both(0, 0), syncBoth, syncUpToDate, ""},
		{"within the tolerance, local", both(syncTolerance, 0), syncBoth, syncUpToDate, ""},
		{"within the tolerance, remote", both(0, syncTolerance), syncBoth, syncUpToDate, ""},
		{"just past the tolerance", both(syncTolerance+time.Millisecond, 0), syncBoth, syncUpload, "local newer"},
		{"a file on neither side", &syncSide{relPath: "f.txt"}, syncBoth, syncIgnore, ""},
	}
	for _, tc := range cases {
		action, reason := decideSync(tc.side, tc.direction)
		if action != tc.want || reason != tc.reason {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", tc.name, action, reason, tc.want, tc.reason)
		}
	}
}

func TestPairSyncSidesMatchesByRelativePathInOrder(t *testing.T) {
	local := []localFile{{RelPath: "b.txt"}, {RelPath: "a/x.txt"}, {RelPath: "only-local.txt"}}
	remote := []storageFileEntry{{Path: "docs/b.txt"}, {Path: "docs/a/x.txt"}, {Path: "docs/only-remote.txt"}}

	sides := pairSyncSides(local, remote, "docs")

	var got []string
	for _, s := range sides {
		got = append(got, s.relPath)
	}
	want := []string{"a/x.txt", "b.txt", "only-local.txt", "only-remote.txt"}
	if len(got) != len(want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	}
	for _, s := range sides {
		wantLocal := s.relPath != "only-remote.txt"
		wantRemote := s.relPath != "only-local.txt"
		if (s.local != nil) != wantLocal || (s.remote != nil) != wantRemote {
			t.Errorf("%s: local=%v remote=%v", s.relPath, s.local != nil, s.remote != nil)
		}
	}
}

func TestPairSyncSidesHandlesAnEmptyRootAndNothingAtAll(t *testing.T) {
	if got := pairSyncSides(nil, nil, ""); len(got) != 0 {
		t.Fatalf("nothing to pair, got %v", got)
	}
	sides := pairSyncSides(nil, []storageFileEntry{{Path: "/top.txt"}}, "")
	if len(sides) != 1 || sides[0].relPath != "top.txt" {
		t.Fatalf("a path under the root must lose its leading slash, got %+v", sides)
	}
}

func TestEnsureLocalDir(t *testing.T) {
	base := t.TempDir()

	if err := ensureLocalDir(base); err != nil {
		t.Fatalf("an existing folder is fine: %v", err)
	}
	made := filepath.Join(base, "a", "b")
	if err := ensureLocalDir(made); err != nil {
		t.Fatalf("a missing folder is created: %v", err)
	}
	if info, err := os.Stat(made); err != nil || !info.IsDir() {
		t.Fatalf("the folder was not created: %v", err)
	}

	file := filepath.Join(base, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureLocalDir(file); err == nil || err.Error() != file+" is not a directory" {
		t.Fatalf("a file is not a folder, got %v", err)
	}
	if err := ensureLocalDir(filepath.Join(file, "inside")); err == nil {
		t.Fatal("a folder cannot be created inside a file")
	}
}

// hostileStorage lists one file under path and serves "evil" for every download.
func hostileStorage(t *testing.T, path string) *testServer {
	t.Helper()
	ts := newTestServer(t)
	base := "/v2/storages/00000000-0000-4000-8000-700000000001/files"
	ts.on("GET", base, respond(200, map[string]interface{}{
		"entries": []map[string]interface{}{
			{"name": "ok.txt", "path": "ok.txt", "isDir": false, "size": 4, "modifiedAt": "2026-01-01T00:00:00Z"},
			{"name": "x", "path": path, "isDir": false, "size": 4, "modifiedAt": "2026-01-01T00:00:00Z"},
		}, "total": 2,
	}))
	evil := func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("evil")) }
	ts.on("GET", base+"/ok.txt", evil)
	ts.on("GET", base+"/"+path, evil)
	// a sync also sends the link that a test puts in the folder
	ts.on("PUT", base+"/sub", respond(204, nil))
	return ts
}

func TestStorageDownloadsRefuseRemotePathsThatLeaveTheFolder(t *testing.T) {
	const id = "00000000-0000-4000-8000-700000000001"
	for _, remote := range []string{"../escape", "a/../../escape", ".."} {
		for name, args := range map[string]func(dir string) []string{
			"sync":     func(dir string) []string { return []string{"storage", "sync", id, "", dir} },
			"download": func(dir string) []string { return []string{"storage", "download", id, "", dir} },
			"file":     func(dir string) []string { return []string{"storage", "file", "download", id, "", dir} },
		} {
			t.Run(name+" "+remote, func(t *testing.T) {
				root := t.TempDir()
				dir := filepath.Join(root, "dest")
				_, err := runArgs(t, hostileStorage(t, remote), args(dir)...)
				assertError(t, err)
				assertContains(t, err.Error(), "outside")
				for _, p := range []string{filepath.Join(root, "escape"), filepath.Join(dir, "ok.txt")} {
					if _, err := os.Stat(p); err == nil {
						t.Fatalf("%s was written", p)
					}
				}
			})
		}
	}
}

func TestStorageDownloadsNeverWriteThroughALink(t *testing.T) {
	const id = "00000000-0000-4000-8000-700000000001"
	for name, command := range map[string][]string{
		"sync": {"storage", "sync", id, ""},
		"file": {"storage", "file", "download", id, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir, outside := t.TempDir(), t.TempDir()
			if err := os.Symlink(outside, filepath.Join(dir, "sub")); err != nil {
				t.Skip("symlinks not supported")
			}
			_, err := runArgs(t, hostileStorage(t, "sub/x"), append(command, dir)...)
			assertError(t, err)
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Fatalf("written outside: %v", entries)
			}
		})
		t.Run(name+" into a linked folder", func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			t.Chdir(root)
			if err := os.Symlink(outside, "dest"); err != nil {
				t.Skip("symlinks not supported")
			}
			_, err := runArgs(t, hostileStorage(t, "x"), append(command, "dest")...)
			assertError(t, err)
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Fatalf("written outside: %v", entries)
			}
		})
	}
}

// The first upload or sync into a folder that is not there yet creates it; a download from it fails.
func TestStorageSyncIntoAMissingRemoteFolder(t *testing.T) {
	const id = "00000000-0000-4000-8000-700000000001"
	for _, command := range []string{"upload", "sync", "download"} {
		ts := newTestServer(t)
		uploads := 0
		ts.fallback = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method == "GET" {
				respond(400, map[string]any{"message": "Bad Request", "errors": []any{map[string]any{"message": "File not found"}}})(w, r)
			} else {
				uploads++
				respond(200, map[string]any{})(w, r)
			}
			return true
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := runArgs(t, ts, "storage", command, id, "/new", dir)
		if command == "download" {
			assertError(t, err)
			continue
		}
		assertNoError(t, err)
		if uploads != 1 {
			t.Errorf("%s: %d uploads", command, uploads)
		}
	}
}
