package config

import (
	"bytes"
	"fmt"
	"futrou-cli/src/validators"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Save writes cfg back to dir/file in the format of the file: JSON for
// .json (the default futrou.json when file is empty), YAML for .yaml/.yml.
// JavaScript and TypeScript configs are code and cannot be written back.
func (cfg *Config) Save(dir, file string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("configuration is required")
	}
	if file == "" {
		file = filepath.Join(dir, "futrou.json")
	} else if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	// The locks are not part of the config file: they are written to <config>.lock.
	withoutLocks := *cfg
	withoutLocks.Locks = nil
	var err error
	switch strings.ToLower(filepath.Ext(file)) {
	case ".js", ".cjs", ".mjs", ".ts":
		err = withoutLocks.SaveJS(file)
	case ".yaml", ".yml":
		if IsComposeFile(file) {
			err = fmt.Errorf("cannot save %s: a Docker Compose file is converted on load and never rewritten", file)
		} else {
			err = withoutLocks.SaveYAML(file)
		}
	default:
		err = withoutLocks.SaveJSON(file)
	}
	if err != nil {
		return "", err
	}
	// The lock file is made by a deploy; saving the config only keeps an existing one up to date.
	if _, err := os.Stat(LockFilePath(file)); err == nil && len(cfg.Locks) > 0 {
		if err := WriteLockFile(file, cfg.Locks, LockMeta{cfg.Workspace, cfg.Project}); err != nil {
			return "", err
		}
	}
	return file, nil
}

// CanSave reports whether Save can write a config in the format of path.
func CanSave(path string) bool {
	if IsComposeFile(path) {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js", ".cjs", ".mjs", ".ts":
		return false
	}
	return true
}

// SaveJSON validates cfg and writes it to path as indented JSON.
func (cfg *Config) SaveJSON(path string) error {
	if err := cfg.validateForSave(path); err != nil {
		return err
	}
	data, err := cfg.ToJSON()
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	return writeConfigFile(path, append(data, '\n'))
}

// SaveYAML validates cfg and writes it to path as block-style YAML, with the
// keys in the same order as the JSON form.
func (cfg *Config) SaveYAML(path string) error {
	if err := cfg.validateForSave(path); err != nil {
		return err
	}
	data, err := cfg.ToYAML()
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	return writeConfigFile(path, data)
}

// SaveJS is not supported: JavaScript and TypeScript configs are code, so
// rewriting one from data would discard the code.
func (cfg *Config) SaveJS(path string) error {
	return fmt.Errorf("cannot save %s: writing JavaScript/TypeScript configs is not supported; use futrou.json or futrou.yaml", path)
}

func (cfg *Config) validateForSave(path string) error {
	object, err := toObject(cfg)
	if err != nil {
		return err
	}
	if _, validationErrors, warnings := validators.ConfigValidator.ValidateWithWarnings(object); len(validationErrors) > 0 {
		return formatValidationErrors(path, validationErrors)
	} else {
		emitValidationWarnings(warnings)
	}
	return nil
}

func writeConfigFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// ToYAML serializes this project config as block-style YAML.
func (cfg *Config) ToYAML() ([]byte, error) {
	data, err := cfg.ToJSON()
	if err != nil {
		return nil, err
	}
	// Decoding the JSON into a yaml.Node keeps the key order; clearing the
	// styles turns its flow style into block style.
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	var plain func(*yaml.Node)
	plain = func(node *yaml.Node) {
		node.Style = 0
		for _, child := range node.Content {
			plain(child)
		}
	}
	plain(&document)
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// SaveConfig writes cfg with Config.Save.
func SaveConfig(dir, file string, cfg *Config) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("configuration is required")
	}
	return cfg.Save(dir, file)
}
