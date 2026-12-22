package config

import (
	"encoding/json"
	"futrou-cli/src/api"
	"futrou-cli/src/constants"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEscapeLockPart(t *testing.T) {
	for in, want := range map[string]string{"plain": "plain", "a.b": `a\.b`, `a\b`: `a\\b`, `a\.b`: `a\\\.b`, "": ""} {
		if got := escapeLockPart(in); got != want {
			t.Errorf("escapeLockPart(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResourceLocksSkipsItemsWithoutIDsAndNames(t *testing.T) {
	project := &api.Project{Id: "p", Name: "demo", WorkspaceId: "w"}
	locks := resourceLocks(project, "acme",
		[]map[string]interface{}{{"name": "no-id"}},
		[]map[string]interface{}{{"id": "s", "name": "web"}},
		[]map[string]interface{}{{"id": "z", "name": "fallback.example"}},
		nil, nil, nil)
	if _, ok := locks["networks.no-id"]; ok {
		t.Fatalf("an item without an ID cannot be locked: %v", locks)
	}
	if locks["serverlets.web"] != LockHash("s") || locks["dns.fallback.example"] != LockHash("z") {
		t.Fatalf("locks = %v", locks)
	}
	if got := resourceLocks(&api.Project{}, "", nil, nil, nil, nil, nil, nil); len(got) != 0 {
		t.Fatalf("an empty project has no locks: %v", got)
	}
}

func TestLocksLiveInTheLockFileNextToTheConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "futrou.yml")
	if err := os.WriteFile(path, []byte("project: demo\nlocks:\n  networks.old: legacy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// a lock written into the config by an older CLI is still read
	cfg, _, err := LoadProjectConfig(dir, "futrou.yml", "")
	if err != nil || cfg.Locks["networks.old"] != "legacy" {
		t.Fatalf("legacy locks = %v, %v", cfg.Locks, err)
	}
	// nothing locked yet: the file is {}
	if err := WriteLockFile(path, nil, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path + ".lock")
	for _, want := range []string{`"$comment": "Futrou lock file.`, "renames and deletions", "Commit it together with the config", `"serial": 1`, `"locks": {}`, `"cliVersion": "`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("empty lock file lacks %q:\n%s", want, data)
		}
	}
	// a plain object of locks, as the first CLI wrote it, still reads
	if err := os.WriteFile(path+".lock", []byte(`{"networks.old": "plain"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if locks, ok, err := readLocks(path); err != nil || !ok || locks["networks.old"] != "plain" {
		t.Fatalf("plain lock file = %v %v %v", locks, ok, err)
	}
	// the lock file wins over the locks in the config, and the config is not rewritten
	if err := WriteLockFile(path, map[string]string{"serverlets.web": "h1", "networks.backend": "h2"}, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	cfg, _, err = LoadProjectConfig(dir, "futrou.yml", "")
	if err != nil || len(cfg.Locks) != 2 || cfg.Locks["serverlets.web"] != "h1" {
		t.Fatalf("locks = %v, %v", cfg.Locks, err)
	}
	if data, _ := os.ReadFile(path + ".lock"); strings.Index(string(data), "networks.backend") > strings.Index(string(data), "serverlets.web") || !strings.Contains(string(data), "networks.backend") {
		t.Fatalf("the keys must be sorted: %q", data)
	}
	// saving the config moves the locks out of it
	if _, err := cfg.Save(dir, "futrou.yml"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "locks") {
		t.Fatalf("the config must not hold the locks:\n%s", data)
	}
	if locks, ok, err := readLocks(path); err != nil || !ok || locks["serverlets.web"] != "h1" {
		t.Fatalf("lock file = %v %v %v", locks, ok, err)
	}
}

func TestLockFileKeepsTheCLIVersionThatLastChangedTheLocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "futrou.yml")
	old := constants.Version
	t.Cleanup(func() { constants.Version = old })
	constants.Version = "1.0.0"
	if err := WriteLockFile(path, map[string]string{"a": "1"}, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	constants.Version = "2.0.0"
	if err := WriteLockFile(path, map[string]string{"a": "1"}, LockMeta{}); err != nil { // unchanged
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); !strings.Contains(string(data), `"cliVersion": "1.0.0"`) {
		t.Fatalf("an unchanged lock file must keep its version:\n%s", data)
	}
	if err := WriteLockFile(path, map[string]string{"a": "2"}, LockMeta{}); err != nil { // changed
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); !strings.Contains(string(data), `"cliVersion": "2.0.0"`) {
		t.Fatalf("a changed lock file records the CLI that changed it:\n%s", data)
	}
}

func TestLockFileKeepsItsLineageAndCountsItsChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "futrou.yml")
	read := func() lockFile {
		var file lockFile
		data, _ := os.ReadFile(path + ".lock")
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		return file
	}
	must := func(locks map[string]string) {
		if err := WriteLockFile(path, locks, LockMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	must(map[string]string{"a": "1"})
	first := read()
	if first.Serial != 1 || len(first.Lineage) != 36 {
		t.Fatalf("first = %+v", first)
	}
	must(map[string]string{"a": "1"}) // nothing changed
	if again := read(); again.Serial != 1 || again.Lineage != first.Lineage {
		t.Fatalf("an unchanged lock file must stay as it is: %+v", again)
	}
	must(map[string]string{"a": "1", "b": "2"})
	if next := read(); next.Serial != 2 || next.Lineage != first.Lineage {
		t.Fatalf("a change keeps the lineage and raises the serial: %+v", next)
	}
	// an older file without a lineage gets one, and keeps counting
	if err := os.WriteFile(path+".lock", []byte(`{"version": 1, "cliVersion": "2.0.0", "locks": {"a": "1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	must(map[string]string{"a": "1"})
	if up := read(); up.Lineage == "" || up.Serial != 1 {
		t.Fatalf("upgraded = %+v", up)
	}
}

func TestLockFileRecordsTheNamesOfTheWorkspaceAndTheProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "futrou.yml")
	locks := map[string]string{"project": "h"}
	if err := WriteLockFile(path, locks, LockMeta{Workspace: "acme", Project: "old-name"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path + ".lock")
	if strings.Contains(string(data), `"version"`) || !strings.Contains(string(data), `"workspace": "acme"`) || !strings.Contains(string(data), `"project": "old-name"`) {
		t.Fatalf("lock file:\n%s", data)
	}
	// the names are on top, before the locks
	if strings.Index(string(data), `"workspace"`) > strings.Index(string(data), `"locks"`) || strings.Index(string(data), `"serial"`) > strings.Index(string(data), `"workspace"`) {
		t.Fatalf("order:\n%s", data)
	}
	cfg, _, err := func() (*Config, string, error) {
		os.WriteFile(filepath.Join(filepath.Dir(path), "futrou.yml"), []byte("project: new-name\n"), 0o644)
		return LoadProjectConfig(filepath.Dir(path), "futrou.yml", "")
	}()
	if err != nil || cfg.LockedProjectName() != "old-name" || cfg.Project != "new-name" {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
	// a rename changes the names, so the file is written again
	if err := WriteLockFile(path, locks, LockMeta{Workspace: "acme", Project: "new-name"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); !strings.Contains(string(data), `"project": "new-name"`) || !strings.Contains(string(data), `"serial": 2`) {
		t.Fatalf("lock file:\n%s", data)
	}
	// a file of the first format with a version is written again, without it
	os.WriteFile(path+".lock", []byte(`{"version": 1, "cliVersion": "2.0.0", "lineage": "x", "serial": 4, "locks": {"project": "h"}}`), 0o644)
	if err := WriteLockFile(path, locks, LockMeta{}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".lock"); strings.Contains(string(data), `"version"`) || !strings.Contains(string(data), `"serial": 5`) {
		t.Fatalf("lock file:\n%s", data)
	}
}

// readLocks reads the locks of the config at path; ok is false when there is no lock file.
func readLocks(path string) (map[string]string, bool, error) {
	data, ok, err := ReadLock(path)
	if err != nil || !ok {
		return nil, ok, err
	}
	return data.Locks, true, nil
}

func TestLockFileIsNeverWrittenThroughALink(t *testing.T) {
	dir := t.TempDir()
	victim := linkedOut(t, dir, "futrou.json.lock")
	config := filepath.Join(dir, "futrou.json")
	if err := WriteLockFile(config, map[string]string{"a": "b"}, LockMeta{}); err == nil {
		t.Error("written through a link")
	}
	if err := RemoveLockFile(config); err != nil {
		t.Fatal(err) // removing takes the link, never what it points to
	}
	assertKept(t, victim)
}
