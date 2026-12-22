package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCacheDirIsFutrouCacheInTheConfigFolder(t *testing.T) {
	if got := CacheDir("/project"); got != filepath.Join("/project", ".futrou", "cache") {
		t.Fatalf("CacheDir = %q", got)
	}
}

func TestMakeCacheDirCreatesFutrouWithAGitignoreOnce(t *testing.T) {
	base := t.TempDir()
	if _, err := os.Stat(filepath.Join(base, ".futrou")); !os.IsNotExist(err) {
		t.Fatal("nothing exists before it is needed")
	}
	dir, err := MakeCacheDir(base)
	if err != nil || dir != CacheDir(base) {
		t.Fatalf("dir = %q err = %v", dir, err)
	}
	gitignore := filepath.Join(base, ".futrou", ".gitignore")
	if b, err := os.ReadFile(gitignore); err != nil || string(b) != "*\n" {
		t.Fatalf(".gitignore = %q %v", b, err)
	}
	// the user's own .gitignore is not overwritten
	os.WriteFile(gitignore, []byte("custom\n"), 0o644)
	if _, err := MakeCacheDir(base); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(gitignore); string(b) != "custom\n" {
		t.Fatalf(".gitignore = %q", b)
	}
	blocked := t.TempDir()
	os.WriteFile(filepath.Join(blocked, ".futrou"), []byte("x"), 0o644)
	if _, err := MakeCacheDir(blocked); err == nil {
		t.Fatal("a .futrou that is a file cannot hold a cache")
	}
}

func TestCommandDoneIsRememberedPerKeyAndFolder(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if CommandDone(a, "npm ci") {
		t.Fatal("nothing is done at first")
	}
	if _, err := os.Stat(filepath.Join(a, ".futrou")); !os.IsNotExist(err) {
		t.Fatal("asking creates nothing")
	}
	MarkCommandDone(a, "npm ci")
	MarkCommandDone(a, "yarn")
	if !CommandDone(a, "npm ci") || !CommandDone(a, "yarn") || CommandDone(a, "pnpm i") {
		t.Fatal("each key is remembered on its own")
	}
	if CommandDone(b, "npm ci") {
		t.Fatal("another folder has its own record")
	}
	if _, err := os.Stat(filepath.Join(a, ".futrou", "cache", "done-commands.json")); err != nil {
		t.Fatal(err)
	}
}

func TestCommandDoneSurvivesADamagedFileAndAnUnwritableFolder(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(CacheDir(base), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(CacheDir(base), "done-commands.json"), []byte("{ not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if CommandDone(base, "a") {
		t.Fatal("a damaged file means nothing was done")
	}
	MarkCommandDone(base, "a")
	if !CommandDone(base, "a") {
		t.Fatal("a damaged file is replaced")
	}
	blocked := t.TempDir()
	os.WriteFile(filepath.Join(blocked, ".futrou"), []byte("x"), 0o644)
	MarkCommandDone(blocked, "b") // must not panic or fail
	if CommandDone(blocked, "b") {
		t.Fatal("it could not be written, so it is not remembered")
	}
}

func TestWorkFolders(t *testing.T) {
	base := filepath.Join("some", "project")
	for name, tc := range map[string]struct{ got, want string }{
		"futrou":  {BuildDir(base), filepath.Join(base, ".futrou")},
		"cache":   {CacheDir(base), filepath.Join(base, ".futrou", "cache")},
		"statico": {StaticoDir(base), filepath.Join(base, ".futrou", "statico")},
	} {
		if tc.got != tc.want {
			t.Errorf("%s folder = %q, want %q", name, tc.got, tc.want)
		}
	}
}

func TestInstallKeyChangesWithTheCommandAndTheDependencyFiles(t *testing.T) {
	dir := t.TempDir()
	same := InstallKey(dir, "npm ci")
	if InstallKey(dir, "npm ci") != same || InstallKey(dir, "npm i") == same {
		t.Fatal("the key must follow the command")
	}
	os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte("1"), 0o644)
	locked := InstallKey(dir, "npm ci")
	if locked == same {
		t.Fatal("a lock file must change the key")
	}
	os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte("2"), 0o644)
	if InstallKey(dir, "npm ci") == locked {
		t.Fatal("a changed lock file must change the key")
	}
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "yarn.lock"), []byte("x"), 0o644)
	if InstallKey(dir, "npm ci") == locked {
		t.Fatal("another package manager's lock file must count")
	}
}

func TestDependenciesMissingNeedsNodeModulesOfAnNpmProject(t *testing.T) {
	dir := t.TempDir()
	if DependenciesMissing(dir) {
		t.Fatal("not an npm project")
	}
	os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o644)
	if !DependenciesMissing(dir) {
		t.Fatal("node_modules is missing")
	}
	os.Mkdir(filepath.Join(dir, "node_modules"), 0o755)
	if DependenciesMissing(dir) {
		t.Fatal("node_modules is there")
	}
}

func TestCacheIsNeverWrittenThroughALink(t *testing.T) {
	for _, linked := range []string{".futrou", ".futrou/cache"} {
		base, outside := t.TempDir(), t.TempDir()
		name := filepath.Join(base, filepath.FromSlash(linked))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, name); err != nil {
			t.Skip("symlinks not supported")
		}
		if _, err := MakeCacheDir(base); err == nil {
			t.Errorf("%s: MakeCacheDir followed the link", linked)
		}
		MarkCommandDone(base, "k")
		if entries, _ := os.ReadDir(outside); len(entries) != 0 {
			t.Errorf("%s: written outside: %v", linked, entries)
		}
	}
}
