package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// dependencyFiles are the manifests and lock files of the common package
// managers. An install runs again when any of them found in the project
// folder changes, as well as when its command does.
var dependencyFiles = []string{
	"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb", "deno.lock", ".npmrc", ".yarnrc.yml",
	"go.mod", "go.sum",
	"Cargo.toml", "Cargo.lock",
	"pyproject.toml", "poetry.lock", "uv.lock", "Pipfile", "Pipfile.lock", "requirements.txt",
	"Gemfile", "Gemfile.lock",
	"composer.json", "composer.lock",
	"mix.exs", "mix.lock",
	"pubspec.yaml", "pubspec.lock",
	"Package.swift", "Package.resolved",
	"build.gradle", "build.gradle.kts", "gradle.lockfile", "pom.xml",
	"packages.lock.json", "global.json",
}

// InstallKey is what CommandDone remembers an install under: the command and
// a hash of the dependency files in base, so that a change of either runs it again.
func InstallKey(base, command string) string {
	h := sha256.New()
	for _, name := range dependencyFiles {
		data, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			continue
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return command + "#" + hex.EncodeToString(h.Sum(nil))[:16]
}

// DependenciesMissing reports an npm project whose node_modules is gone: what
// an install made is not there, whatever was remembered.
func DependenciesMissing(base string) bool {
	if _, err := os.Stat(filepath.Join(base, "package.json")); err != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(base, "node_modules"))
	return err != nil
}
