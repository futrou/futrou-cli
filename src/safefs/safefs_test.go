package safefs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "futrou-cli/src/safefs"
)

// layout is a current folder with a folder beside it that nothing may reach.
func layout(t *testing.T) (cwd, outside string) {
	t.Helper()
	root := t.TempDir()
	cwd, outside = filepath.Join(root, "project"), filepath.Join(root, "outside")
	for _, d := range []string{cwd, outside} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "victim"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	return cwd, outside
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Skip("symlinks not supported")
	}
}

func untouched(t *testing.T, outside string) {
	t.Helper()
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 1 {
		t.Fatalf("outside changed: %v %v", entries, err)
	}
	if b, err := os.ReadFile(filepath.Join(outside, "victim")); err != nil || string(b) != "keep" {
		t.Fatalf("victim = %q %v", b, err)
	}
}

func refused(t *testing.T, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "link") {
		t.Fatalf("err = %v, want a refusal that names the link", err)
	}
}

func TestWriteFileMakesFoldersAndWritesWhereTheUserSaid(t *testing.T) {
	_, outside := layout(t)
	for _, p := range []string{"a.txt", "deep/er/b.txt", filepath.Join(outside, "..", "elsewhere", "c.txt")} {
		if err := WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(p, err)
		}
		if b, err := os.ReadFile(p); err != nil || string(b) != "x" {
			t.Fatalf("%s = %q %v", p, b, err)
		}
	}
}

func TestWriteFileNeverFollowsALinkOut(t *testing.T) {
	_, outside := layout(t)
	link(t, filepath.Join(outside, "victim"), "absolute")
	link(t, "../outside/victim", "relative")
	link(t, outside, "folder")
	link(t, "../outside/new", "dangling")
	for _, p := range []string{"absolute", "relative", "folder/victim", "folder/new", "folder/sub/new", "dangling"} {
		refused(t, WriteFile(p, []byte("overwritten"), 0o644))
	}
	untouched(t, outside)
}

func TestWriteFileFollowsALinkThatStaysInside(t *testing.T) {
	layout(t)
	if err := os.Mkdir("real", 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, "real", "alias")
	if err := WriteFile("alias/a.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("real/a.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestOutsideTheCurrentFolderALinkMayNotLeaveTheFolderOfThePath(t *testing.T) {
	_, outside := layout(t)
	named := filepath.Join(filepath.Dir(outside), "named")
	if err := os.Mkdir(named, 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(outside, "victim"), filepath.Join(named, "a.txt"))
	refused(t, WriteFile(filepath.Join(named, "a.txt"), []byte("x"), 0o644))
	untouched(t, outside)
}

func TestRemoveDeletesTheLinkNotItsTarget(t *testing.T) {
	_, outside := layout(t)
	link(t, filepath.Join(outside, "victim"), "l")
	if err := Remove("l"); err != nil {
		t.Fatal(err)
	}
	link(t, outside, "folder")
	refused(t, Remove("folder/victim"))
	untouched(t, outside)
	if err := Remove("missing"); !os.IsNotExist(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenDirCreatesAndRefusesALinkOut(t *testing.T) {
	_, outside := layout(t)
	dir, err := OpenDir("new/folder")
	if err != nil {
		t.Fatal(err)
	}
	dir.Close()
	link(t, outside, "away")
	for _, p := range []string{"away", "away/sub"} {
		_, err := OpenDir(p)
		refused(t, err)
	}
	untouched(t, outside)
}

func TestCreateTempIsNewAndInTheFolder(t *testing.T) {
	layout(t)
	root, err := OpenDir(".")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	a, an, err := CreateTemp(root, ".", ".tmp-")
	if err != nil {
		t.Fatal(err)
	}
	b, bn, err := CreateTemp(root, ".", ".tmp-")
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	b.Close()
	if an == bn || !strings.HasPrefix(an, ".tmp-") {
		t.Fatalf("names %q %q", an, bn)
	}
}

func TestNoLinks(t *testing.T) {
	cwd, outside := layout(t)
	if err := os.MkdirAll("a/b", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a/b", "a/missing/x", "nothing"} {
		if err := NoLinks(cwd, rel); err != nil {
			t.Fatal(rel, err)
		}
	}
	link(t, outside, "a/out")
	link(t, ".", "self")
	for _, rel := range []string{"a/out", "a/out/x", "self", "self/a"} {
		refused(t, NoLinks(cwd, rel))
	}
}
