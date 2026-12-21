package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstallKeyStartsWithTheCommand(t *testing.T) {
	key := InstallKey(t.TempDir(), "npm ci")
	if !strings.HasPrefix(key, "npm ci#") {
		t.Fatalf("key = %q, want it to start with the command", key)
	}
}

func TestInstallKeyIsStableForTheSameFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package-lock.json", "{}")
	if InstallKey(dir, "npm ci") != InstallKey(dir, "npm ci") {
		t.Fatal("the key changed although nothing did")
	}
}

func TestInstallKeyChangesWithTheCommand(t *testing.T) {
	dir := t.TempDir()
	if InstallKey(dir, "npm ci") == InstallKey(dir, "npm install") {
		t.Fatal("a different command must give a different key")
	}
}

func TestInstallKeyChangesWithADependencyFile(t *testing.T) {
	dir := t.TempDir()
	empty := InstallKey(dir, "go mod download")
	writeFile(t, dir, "go.sum", "a")
	first := InstallKey(dir, "go mod download")
	writeFile(t, dir, "go.sum", "b")
	second := InstallKey(dir, "go mod download")
	if empty == first || first == second {
		t.Fatalf("keys must differ when go.sum appears or changes: %q %q %q", empty, first, second)
	}
}

func TestInstallKeyIgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()
	before := InstallKey(dir, "make")
	writeFile(t, dir, "main.go", "package main")
	if InstallKey(dir, "make") != before {
		t.Fatal("a file that is not a manifest must not change the key")
	}
}

func TestInstallKeySeparatesNameFromContent(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	writeFile(t, a, "go.mod", "x")
	writeFile(t, b, "go.sum", "x")
	if InstallKey(a, "c") == InstallKey(b, "c") {
		t.Fatal("the same content under another file name must give another key")
	}
}

func TestDependenciesMissing(t *testing.T) {
	dir := t.TempDir()
	if DependenciesMissing(dir) {
		t.Fatal("a folder without package.json has nothing to miss")
	}
	writeFile(t, dir, "package.json", "{}")
	if !DependenciesMissing(dir) {
		t.Fatal("package.json without node_modules is missing its dependencies")
	}
	if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if DependenciesMissing(dir) {
		t.Fatal("node_modules is there")
	}
}
