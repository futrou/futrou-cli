package config

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"futrou-cli/src/api"
	"futrou-cli/src/constants"
	"net/url"
	"os"
	"reflect"
	"strings"
)

// LockedProjectName is the name the project had when the lock file was written,
// "" when there is no lock file or it does not say.
func (cfg *Config) LockedProjectName() string { return cfg.lockedProject }

// FindLockedProject finds the project that the lock file knows under another
// name: the one in the workspace whose ID matches the "project" lock. It is how
// a project renamed in the config is told from a new one. Nil when there is none.
func (cfg *Config) FindLockedProject(client APIRequester) (*api.Project, error) {
	fingerprint := cfg.Locks["project"]
	if fingerprint == "" {
		return nil, nil
	}
	workspaceID, err := resolveCloudWorkspaceID(client, cfg.Workspace)
	if err != nil {
		return nil, err
	}
	var projects []api.Project
	path := "/v2/projects"
	if workspaceID != "" {
		path += "?workspaceId=" + url.QueryEscape(workspaceID)
	}
	if _, err := client.RequestInto("GET", path, nil, &projects); err != nil {
		return nil, fmt.Errorf("listing projects: %w", err)
	}
	for i := range projects {
		if LockHash(projects[i].Id) == fingerprint {
			return &projects[i], nil
		}
	}
	return nil, nil
}

func resourceLocks(project *api.Project, workspace string, networks, serverlets, dns, proxies, storages, crons []map[string]interface{}) map[string]string {
	locks := map[string]string{}
	add := func(key string, item map[string]interface{}) {
		if key != "" {
			if id, _ := item["id"].(string); id != "" {
				locks[key] = LockHash(id)
			}
		}
	}
	if workspace != "" && project.WorkspaceId != "" {
		locks["workspace"] = LockHash(project.WorkspaceId)
	}
	if project.Name != "" && project.Id != "" {
		locks["project"] = LockHash(project.Id)
	}
	for _, item := range networks {
		add("networks."+stringValue(item["name"]), item)
	}
	for _, item := range serverlets {
		add("serverlets."+stringValue(item["name"]), item)
	}
	for _, zone := range dns {
		zoneName := stringValue(zone["domain"])
		if zoneName == "" {
			zoneName = stringValue(zone["name"])
		}
		add("dns."+zoneName, zone)
		if records, ok := zone["records"].([]map[string]interface{}); ok {
			seen := map[string]int{}
			for _, record := range records {
				key := "dns." + escapeLockPart(zoneName) + ".records." + escapeLockPart(stringValue(record["name"])) + "." + escapeLockPart(stringValue(record["type"]))
				seen[key]++
				if seen[key] > 1 {
					key += fmt.Sprintf("[%d]", seen[key]-1)
				}
				add(key, record)
			}
		}
	}
	for _, item := range proxies {
		add("proxies."+stringValue(item["domain"]), item)
	}
	for _, item := range storages {
		add("storages."+stringValue(item["name"]), item)
	}
	for _, item := range crons {
		add("crons."+stringValue(item["name"]), item)
	}
	return locks
}

// LockHash returns the compact opaque value persisted for a live API resource ID.
func LockHash(id string) string { sum := sha1.Sum([]byte(id)); return hex.EncodeToString(sum[:]) }

func escapeLockPart(value string) string {
	return strings.NewReplacer("\\", "\\\\", ".", "\\.").Replace(value)
}

// LockFilePath is the file that holds the locks of the config at path: the
// same name with ".lock" added (futrou.yml.lock).
func LockFilePath(path string) string { return path + ".lock" }

// lockFile is the lock file: a comment, what wrote it, the names of the
// workspace and the project the locks are of, and the locks.
type lockFile struct {
	Comment string `json:"$comment"`
	// CLIVersion is the version of the CLI that last changed the locks.
	CLIVersion string `json:"cliVersion"`
	// Lineage identifies the project this file was made for, and stays the same
	// through every change; Serial counts the changes. As in the state of
	// Terraform, a lock file with another lineage is another project's, and of
	// two copies the one with the higher serial is the newer.
	Lineage string `json:"lineage"`
	Serial  int    `json:"serial"`
	// Workspace and Project are the names the locks were made under, so that a
	// project renamed in the config is recognized by its lock instead of being
	// created again. Not written when not known.
	Workspace string            `json:"workspace,omitempty"`
	Project   string            `json:"project,omitempty"`
	Locks     map[string]string `json:"locks"`
	// Version is only read: the first lock files had a version of their format.
	Version int `json:"version,omitempty"`
}

// LockMeta are the names of the workspace and the project of a lock file.
type LockMeta struct{ Workspace, Project string }

// LockData is what a lock file holds.
type LockData struct {
	Locks map[string]string
	LockMeta
}

// ReadLock reads the lock file of the config at path. ok is false when there is none.
func ReadLock(path string) (data *LockData, ok bool, err error) {
	raw, err := os.ReadFile(LockFilePath(path))
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return &LockData{}, true, nil
	}
	var file lockFile
	if err := json.Unmarshal(raw, &file); err != nil || (file.Locks == nil && file.Serial == 0 && file.CLIVersion == "") {
		// a plain object of locks, as the first CLI wrote it
		var locks map[string]string
		if err := json.Unmarshal(raw, &locks); err != nil {
			return nil, false, fmt.Errorf("reading %s: %w", LockFilePath(path), err)
		}
		return &LockData{Locks: locks}, true, nil
	}
	return &LockData{Locks: file.Locks, LockMeta: LockMeta{file.Workspace, file.Project}}, true, nil
}

// ReadLockFile reads the locks of the config at path. ok is false when there is no lock file.
func ReadLockFile(path string) (map[string]string, bool, error) {
	data, ok, err := ReadLock(path)
	if err != nil || !ok {
		return nil, ok, err
	}
	return data.Locks, true, nil
}

// RemoveLockFile deletes the lock file of the config at path, if there is one.
func RemoveLockFile(path string) error {
	if err := os.Remove(LockFilePath(path)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// HasResourceLocks reports whether locks hold a resource, not only the
// workspace and the project themselves.
func HasResourceLocks(locks map[string]string) bool {
	for key := range locks {
		if key != "workspace" && key != "project" {
			return true
		}
	}
	return false
}

// readLockFileRaw reads the lock file as it is, or nil when there is none or it is not of the format.
func readLockFileRaw(path string) (*lockFile, error) {
	data, err := os.ReadFile(LockFilePath(path))
	if err != nil {
		return nil, err
	}
	var file lockFile
	if err := json.Unmarshal(data, &file); err != nil || (file.Locks == nil && file.Serial == 0 && file.CLIVersion == "") {
		return nil, nil
	}
	return &file, nil
}

// newLineage is a random identifier (a version 4 UUID) for a new lock file.
func newLineage() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// WriteLockFile writes the locks of the config at path as JSON with a comment,
// the names of the workspace and the project, and a serial; the keys of the
// locks are sorted and there are none in an empty one. It leaves the file alone
// when nothing changed.
func WriteLockFile(path string, locks map[string]string, meta LockMeta) error {
	if locks == nil {
		locks = map[string]string{}
	}
	old, _ := readLockFileRaw(path)
	// nothing to write when the locks and the names did not change, so the file
	// keeps the version of the CLI that last changed them
	if old != nil && old.CLIVersion != "" && old.Lineage != "" && old.Version == 0 && reflect.DeepEqual(old.Locks, locks) && old.Workspace == meta.Workspace && old.Project == meta.Project {
		return nil
	}
	file := lockFile{Comment: lockFileComment, CLIVersion: constants.Version, Lineage: newLineage(), Serial: 1, Workspace: meta.Workspace, Project: meta.Project, Locks: locks}
	if old != nil {
		if old.Lineage != "" {
			file.Lineage = old.Lineage
		}
		file.Serial = old.Serial + 1
	}
	data, err := json.MarshalIndent(file, "", "  ") // map keys are sorted
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(LockFilePath(path), data, 0o644)
}
