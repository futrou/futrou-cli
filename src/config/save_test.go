package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSaveConfig(t *testing.T) {
	dir := t.TempDir()
	path, err := SaveConfig(dir, "", &Config{Proxies: []ProxyConfig{{Domain: "example.com", Port: 443}}})
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "futrou.json") {
		t.Fatalf("saved to %s", path)
	}
	if _, _, err := LoadConfig(dir, ""); err != nil {
		t.Fatal(err)
	}
}

func TestConfigSaveKeepsTheFormat(t *testing.T) {
	cfg := sampleConfig(t)
	dir := t.TempDir()
	for _, name := range []string{"futrou.json", "futrou.yaml", "futrou.yml", "nested/futrou.yaml"} {
		t.Run(name, func(t *testing.T) {
			path, err := cfg.Save(dir, name)
			if err != nil {
				t.Fatal(err)
			}
			if path != filepath.Join(dir, name) {
				t.Fatalf("path = %s", path)
			}
			reloaded := &Config{}
			if _, err := reloaded.Load(dir, name); err != nil {
				t.Fatalf("the saved file must load again: %v", err)
			}
			want, _ := toObject(cfg)
			got, _ := toObject(reloaded)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip changed the config:\n got %v\nwant %v", got, want)
			}
		})
	}
	data, _ := os.ReadFile(filepath.Join(dir, "futrou.json"))
	if !strings.HasPrefix(string(data), "{") {
		t.Fatalf("a .json file must hold JSON: %s", data)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "futrou.yaml"))
	if strings.HasPrefix(string(data), "{") || !strings.Contains(string(data), "\nserverlets:\n  - name: web\n") {
		t.Fatalf("a .yaml file must hold block-style YAML: %s", data)
	}
}

func TestConfigSaveDefaultsToJSON(t *testing.T) {
	dir := t.TempDir()
	path, err := sampleConfig(t).Save(dir, "")
	if err != nil || path != filepath.Join(dir, "futrou.json") {
		t.Fatalf("path = %s, err = %v", path, err)
	}
	if _, err := (*Config)(nil).Save(dir, ""); err == nil {
		t.Fatal("saving a nil config must fail")
	}
}

func TestConfigSaveYAMLQuotesAmbiguousStringsAndKeepsKeyOrder(t *testing.T) {
	data, err := sampleConfig(t).ToYAML()
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{`PORT: "8080"`, `DEBUG: "true"`, "ttl: 3600", "entrypoint: node server.js"} {
		if !strings.Contains(text, want) {
			t.Errorf("YAML should contain %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, `name: '@'`) && !strings.Contains(text, `name: "@"`) {
		t.Errorf("@ must be quoted:\n%s", text)
	}
	if strings.Index(text, "workspace:") > strings.Index(text, "serverlets:") || strings.Index(text, "name: web") > strings.Index(text, "image: nginx") {
		t.Errorf("keys should keep the JSON order:\n%s", text)
	}
}

func TestConfigSaveJSRefused(t *testing.T) {
	dir := t.TempDir()
	cfg := sampleConfig(t)
	for _, name := range []string{"futrou.js", "futrou.cjs", "futrou.mjs", "futrou.ts"} {
		path := writeFile(t, dir, name, "export default {}")
		if _, err := cfg.Save(dir, name); err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Errorf("%s: expected a not-supported error, got %v", name, err)
		}
		if err := cfg.SaveJS(path); err == nil {
			t.Errorf("SaveJS(%s) must fail", name)
		}
		if data, _ := os.ReadFile(path); string(data) != "export default {}" {
			t.Errorf("%s must not be modified, got %q", name, data)
		}
	}
}

func TestConfigSaveRejectsInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	invalid := &Config{Serverlets: []ServerletConfig{{}}}
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		if _, err := invalid.Save(dir, name); err == nil {
			t.Errorf("%s: an invalid config must not be written", name)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s must not exist", name)
		}
	}
}

func TestCanSave(t *testing.T) {
	for path, want := range map[string]bool{
		"futrou.json": true, "futrou.yaml": true, "futrou.YML": true,
		"futrou.js": false, "futrou.cjs": false, "futrou.mjs": false, "futrou.ts": false,
	} {
		if got := CanSave(path); got != want {
			t.Errorf("CanSave(%s) = %v, want %v", path, got, want)
		}
	}
}

func TestConfigSaveFailsWhenTheDirectoryCannotBeCreated(t *testing.T) {
	dir := t.TempDir()
	blocker := writeFile(t, dir, "blocker", "a file, not a directory")
	cfg := sampleConfig(t)
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		if _, err := cfg.Save(blocker, name); err == nil {
			t.Errorf("%s: saving below a file must fail", name)
		}
	}
}

func TestConfigSaveYAMLKeepsAllServerletRuntimeOptions(t *testing.T) {
	cfg := loadExampleConfig(t, "futrou.json")
	dir := t.TempDir()
	if _, err := cfg.Save(dir, "out.yaml"); err != nil {
		t.Fatal(err)
	}
	reloaded := &Config{}
	if _, err := reloaded.Load(dir, "out.yaml"); err != nil {
		t.Fatal(err)
	}
	want, _ := toObject(cfg)
	got, _ := toObject(reloaded)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("saving the full example as YAML changed it:\n got %v\nwant %v", got, want)
	}
	web := reloaded.Serverlets[1]
	if web.Entrypoint != "node server.js" || web.MinInstances != 1 || web.HealthcheckRetries != 3 || web.Strategy != "rolling" || web.Needs[0] != "db:healthy" {
		t.Fatalf("serverlet options were lost: %#v", web)
	}
}

func TestSaveWritesCollectionsAsLists(t *testing.T) {
	path := writeFile(t, t.TempDir(), "in.yaml", "serverlets:\n  web: {image: nginx}\n")
	cfg := &Config{}
	if err := cfg.LoadYAML(path); err != nil {
		t.Fatal(err)
	}
	data, err := cfg.ToYAML()
	if err != nil || !strings.Contains(string(data), "serverlets:\n  - name: web") {
		t.Fatalf("saved configs use the list form: %s (%v)", data, err)
	}
}

// linkedOut makes name in dir a link to a file outside it, and returns that file.
func linkedOut(t *testing.T, dir, name string) string {
	t.Helper()
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, name)); err != nil {
		t.Skip("symlinks not supported")
	}
	return victim
}

func assertKept(t *testing.T, victim string) {
	t.Helper()
	if b, err := os.ReadFile(victim); err != nil || string(b) != "keep" {
		t.Fatalf("victim = %q %v", b, err)
	}
}

func TestSaveNeverWritesThroughALink(t *testing.T) {
	for _, name := range []string{"futrou.json", "futrou.yaml"} {
		dir := t.TempDir()
		victim := linkedOut(t, dir, name)
		if _, err := (&Config{Project: "demo"}).Save(dir, name); err == nil {
			t.Errorf("%s: saved through a link", name)
		}
		assertKept(t, victim)
	}
}
