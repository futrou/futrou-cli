package commands

import (
	"strings"
	"testing"
)

func envServer(t *testing.T) (*testServer, *cloud) {
	t.Helper()
	ts, c := newCloudServer(t)
	c.add("/v2/serverlets", map[string]any{"id": "00000000-0000-4000-8000-100000000001", "name": "web", "projectId": "proj-1", "workspaceId": "ws-1"})
	c.add("/v2/variables", map[string]any{"id": "v-1", "key": "NODE_ENV", "maskedValue": "production", "isSecret": false, "serverletId": "00000000-0000-4000-8000-100000000001", "projectId": "proj-1"})
	c.add("/v2/variables", map[string]any{"id": "v-2", "key": "TOKEN", "maskedValue": "s3*********e!", "isSecret": true, "serverletId": "00000000-0000-4000-8000-100000000001", "projectId": "proj-1"})
	c.add("/v2/variables", map[string]any{"id": "v-3", "key": "OTHER", "maskedValue": "x", "isSecret": false, "serverletId": "00000000-0000-4000-8000-100000000002", "projectId": "proj-1"})
	return ts, c
}

func variableOf(c *cloud, key string) map[string]any {
	for _, v := range c.items["/v2/variables"] {
		if v["key"] == key && v["serverletId"] == "00000000-0000-4000-8000-100000000001" {
			return v
		}
	}
	return nil
}

func TestServerletEnvLsShowsVisibleValuesAndMaskedSecrets(t *testing.T) {
	ts, _ := envServer(t)
	out, err := runArgs(t, ts, "serverlet", "env", "ls", "00000000-0000-4000-8000-100000000001")
	assertNoError(t, err)
	assertContains(t, out, "NODE_ENV")
	assertContains(t, out, "production")
	assertContains(t, out, "s3*********e!")
	if strings.Contains(out, "OTHER") {
		t.Errorf("only the variables of this serverlet: %s", out)
	}
}

func TestServerletEnvSetCreatesAndUpdates(t *testing.T) {
	ts, c := envServer(t)
	out, err := runArgs(t, ts, "serverlet", "env", "set", "00000000-0000-4000-8000-100000000001", "PORT=8080", "node_env=staging")
	assertNoError(t, err)
	assertContains(t, out, "✓ Set 2 variable(s)")
	if v := variableOf(c, "PORT"); v == nil || v["maskedValue"] != "8080" || v["isSecret"] != false {
		t.Errorf("PORT = %v", v)
	}
	if v := variableOf(c, "NODE_ENV"); v["maskedValue"] != "staging" {
		t.Errorf("NODE_ENV = %v", v)
	}
	if variableOf(c, "TOKEN") == nil {
		t.Error("set keeps the other variables")
	}
}

func TestServerletEnvSetSecretNeverPrintsTheValue(t *testing.T) {
	ts, c := envServer(t)
	out, err := runArgs(t, ts, "serverlet", "env", "set", "00000000-0000-4000-8000-100000000001", "--secret", "API_KEY=abcdefghijkl")
	assertNoError(t, err)
	if strings.Contains(out, "abcdefghijkl") {
		t.Errorf("a secret must never be printed: %s", out)
	}
	if v := variableOf(c, "API_KEY"); v == nil || v["isSecret"] != true || v["maskedValue"] != "ab********kl" {
		t.Errorf("API_KEY = %v", v)
	}
}

func TestServerletEnvSetASecretAlwaysWritesIt(t *testing.T) {
	ts, c := envServer(t)
	// the same mask, a different value: still written
	_, err := runArgs(t, ts, "serverlet", "env", "set", "00000000-0000-4000-8000-100000000001", "--secret", "TOKEN=s3XXXXXXXXXe!")
	assertNoError(t, err)
	found := false
	for _, call := range c.mutations() {
		found = found || call == "PATCH /v2/variables/v-2"
	}
	if !found {
		t.Errorf("mutations = %v", c.mutations())
	}
}

func TestServerletEnvSetTurnsAVisibleVariableIntoASecret(t *testing.T) {
	ts, c := envServer(t)
	_, err := runArgs(t, ts, "serverlet", "env", "set", "00000000-0000-4000-8000-100000000001", "--secret", "NODE_ENV=production")
	assertNoError(t, err)
	if v := variableOf(c, "NODE_ENV"); v["isSecret"] != true {
		t.Errorf("NODE_ENV = %v", v)
	}
}

func TestServerletEnvValidatesBeforeChangingAnything(t *testing.T) {
	for name, args := range map[string][]string{
		"no equals":   {"set", "00000000-0000-4000-8000-100000000001", "PORT"},
		"bad name":    {"set", "00000000-0000-4000-8000-100000000001", "A.B=1", "PORT=1"},
		"empty name":  {"set", "00000000-0000-4000-8000-100000000001", "=1"},
		"none":        {"set", "00000000-0000-4000-8000-100000000001"},
		"no id":       {"set"},
		"duplicate":   {"set", "00000000-0000-4000-8000-100000000001", "A=1", "a=2"},
		"rm none":     {"rm", "00000000-0000-4000-8000-100000000001"},
		"replace bad": {"replace", "00000000-0000-4000-8000-100000000001", "A"},
		"both kinds":  {"replace", "00000000-0000-4000-8000-100000000001", "A=1", "--secret", "a=2"},
	} {
		t.Run(name, func(t *testing.T) {
			ts, c := envServer(t)
			_, err := runArgs(t, ts, append([]string{"serverlet", "env"}, args...)...)
			assertError(t, err)
			if len(c.mutations()) != 0 {
				t.Errorf("nothing may change: %v", c.mutations())
			}
		})
	}
}

func TestServerletEnvValueMayContainEquals(t *testing.T) {
	ts, c := envServer(t)
	_, err := runArgs(t, ts, "serverlet", "env", "set", "00000000-0000-4000-8000-100000000001", "URL=postgres://u:p@h/db?a=b")
	assertNoError(t, err)
	if v := variableOf(c, "URL"); v["maskedValue"] != "postgres://u:p@h/db?a=b" {
		t.Errorf("URL = %v", v)
	}
}

func TestServerletEnvRm(t *testing.T) {
	ts, c := envServer(t)
	out, err := runArgs(t, ts, "serverlet", "env", "rm", "00000000-0000-4000-8000-100000000001", "node_env", "TOKEN")
	assertNoError(t, err)
	assertContains(t, out, "✓ Removed 2 variable(s)")
	if variableOf(c, "NODE_ENV") != nil || variableOf(c, "TOKEN") != nil {
		t.Error("not removed")
	}
	if len(c.items["/v2/variables"]) != 1 {
		t.Errorf("other serverlets keep theirs: %v", c.items["/v2/variables"])
	}
	_, err = runArgs(t, ts, "serverlet", "env", "rm", "00000000-0000-4000-8000-100000000001", "MISSING")
	assertError(t, err)
	assertContains(t, err.Error(), "MISSING")
}

func TestServerletEnvReplaceMakesTheVariablesExact(t *testing.T) {
	ts, c := envServer(t)
	out, err := runArgs(t, ts, "serverlet", "env", "replace", "00000000-0000-4000-8000-100000000001", "PORT=80", "--secret", "KEY=abcdefghi")
	assertNoError(t, err)
	assertContains(t, out, "✓ Replaced the variables")
	if variableOf(c, "PORT") == nil || variableOf(c, "KEY") == nil || variableOf(c, "NODE_ENV") != nil || variableOf(c, "TOKEN") != nil {
		t.Errorf("variables = %v", c.items["/v2/variables"])
	}
	if len(c.items["/v2/variables"]) != 3 { // PORT, KEY and the other serverlet's
		t.Errorf("another serverlet's variables are never touched: %v", c.items["/v2/variables"])
	}
}

func TestServerletEnvReplaceWithNothingClearsThem(t *testing.T) {
	ts, c := envServer(t)
	_, err := runArgs(t, ts, "serverlet", "env", "replace", "00000000-0000-4000-8000-100000000001")
	assertNoError(t, err)
	if len(c.items["/v2/variables"]) != 1 {
		t.Errorf("variables = %v", c.items["/v2/variables"])
	}
}

func TestServerletEnvUnknownServerlet(t *testing.T) {
	ts, _ := envServer(t)
	_, err := runArgs(t, ts, "serverlet", "env", "ls", "nope")
	assertError(t, err)
}

func TestServerletEnvJSON(t *testing.T) {
	ts, _ := envServer(t)
	out, err := runArgs(t, ts, "--log-format", "json", "serverlet", "env", "ls", "00000000-0000-4000-8000-100000000001")
	assertNoError(t, err)
	assertContains(t, out, `isSecret`)
}

func TestServerletCommandsTakeTheNameOrTheID(t *testing.T) {
	ts, c := envServer(t)
	// by name (the serverlet is called web)
	out, err := runArgs(t, ts, "serverlet", "env", "ls", "web")
	assertNoError(t, err)
	assertContains(t, out, "NODE_ENV")
	_, err = runArgs(t, ts, "serverlet", "env", "set", "web", "PORT=1")
	assertNoError(t, err)
	if variableOf(c, "PORT") == nil {
		t.Error("set by name")
	}
	// by ID, which is not a UUID in this fake and so is a name that does not exist
	_, err = runArgs(t, ts, "serverlet", "env", "ls", "ghost")
	assertError(t, err)
	assertContains(t, err.Error(), `no serverlet named "ghost"`)
	ts.on("POST", "/v2/serverlets/00000000-0000-4000-8000-100000000001/restart", respondEmpty)
	_, err = runArgs(t, ts, "serverlet", "restart", "web")
	assertNoError(t, err)
}
