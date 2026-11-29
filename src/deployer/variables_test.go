package deployer

import (
	"reflect"
	"strings"
	"testing"

	"futrou-cli/src/api"
	"futrou-cli/src/config"
)

func TestMaskSecretMatchesCloud(t *testing.T) {
	for value, want := range map[string]string{
		"":              "*****",
		"abc":           "*****",
		"abcd":          "*****",
		"abcde":         "a***e",
		"12345678":      "1******8",
		"123456789":     "12*****89",
		"s3cret-value!": "s3*********e!",
	} {
		if got := MaskSecret(value); got != want {
			t.Errorf("MaskSecret(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestDiffVariables(t *testing.T) {
	remote := []Variable{
		{ID: "1", Key: "KEEP", Value: "same"},
		{ID: "2", Key: "CHANGE", Value: "old"},
		{ID: "3", Key: "GONE", Value: "x"},
		{ID: "4", Key: "TOKEN", Value: MaskSecret("s3cret-value!"), IsSecret: true},
		{ID: "5", Key: "KEY", Value: MaskSecret("old-secret-1"), IsSecret: true},
		{ID: "6", Key: "OLD_SECRET", Value: "xxxxx", IsSecret: true},
		{ID: "7", Key: "WAS_SECRET", Value: "ab***", IsSecret: true},
	}
	env := map[string]string{"keep": "same", "CHANGE": "new", "NEW": "1", "WAS_SECRET": "plain"}
	secrets := map[string]string{"TOKEN": "s3cret-value!", "KEY": "new-secret-2", "FRESH": "f"}
	changes := DiffVariables(remote, env, secrets, true, true)

	keys := func(list []VariableChange) []string {
		var out []string
		for _, c := range list {
			out = append(out, c.Key)
		}
		return out
	}
	if got := keys(changes.Create); !reflect.DeepEqual(got, []string{"FRESH", "NEW"}) {
		t.Errorf("create = %v", got)
	}
	if got := keys(changes.Update); !reflect.DeepEqual(got, []string{"CHANGE", "KEY", "WAS_SECRET"}) {
		t.Errorf("update = %v", got)
	}
	var deleted []string
	for _, v := range changes.Delete {
		deleted = append(deleted, v.Key)
	}
	if !reflect.DeepEqual(deleted, []string{"GONE", "OLD_SECRET"}) {
		t.Errorf("delete = %v", deleted)
	}
	for _, c := range changes.Update {
		if c.Key == "WAS_SECRET" && (c.Secret || c.ID != "7") {
			t.Errorf("a secret that becomes visible is updated with isSecret false: %+v", c)
		}
	}
}

func TestDiffVariablesLeavesWhatIsNotManagedAlone(t *testing.T) {
	remote := []Variable{{ID: "1", Key: "A", Value: "1"}, {ID: "2", Key: "S", Value: "*****", IsSecret: true}}
	if c := DiffVariables(remote, nil, map[string]string{"S": "abc"}, false, true); c.Changed() {
		t.Errorf("unmanaged env must stay: %+v", c)
	}
	c := DiffVariables(remote, map[string]string{"A": "1"}, nil, true, false)
	if c.Changed() {
		t.Errorf("unmanaged secrets must stay: %+v", c)
	}
	if !DiffVariables(remote, map[string]string{"B": "1"}, nil, true, false).Changed() {
		t.Error("a managed env drops what it does not list")
	}
}

func TestVariableChangesDescribeNeverShowsASecretValue(t *testing.T) {
	changes := DiffVariables(nil, map[string]string{"VISIBLE": "shown-value"}, map[string]string{"TOKEN": "hidden-value"}, true, true)
	text := strings.Join(changes.Describe(), "\n")
	if strings.Contains(text, "hidden-value") || strings.Contains(text, "shown-value") {
		t.Errorf("values must not be printed: %s", text)
	}
	for _, want := range []string{"env: +VISIBLE", "secrets: +TOKEN"} {
		if !strings.Contains(text, want) {
			t.Errorf("want %q in %s", want, text)
		}
	}
}

func TestApplyVariables(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("/v2/variables", map[string]interface{}{"id": "v-1", "key": "CHANGE", "maskedValue": "old", "isSecret": false, "serverletId": "sl-1", "projectId": "p-1"})
	f.seed("/v2/variables", map[string]interface{}{"id": "v-2", "key": "GONE", "maskedValue": "x", "isSecret": false, "serverletId": "sl-1", "projectId": "p-1"})
	f.seed("/v2/variables", map[string]interface{}{"id": "v-3", "key": "OTHER", "maskedValue": "x", "isSecret": false, "serverletId": "sl-2", "projectId": "p-1"})
	client := f.client()

	remote, err := ListVariables(client, "p-1", "sl-1")
	if err != nil || len(remote) != 2 {
		t.Fatalf("remote = %v, %v", remote, err)
	}
	changes := DiffVariables(remote, map[string]string{"CHANGE": "new", "NEW": "1"}, map[string]string{"TOKEN": "s"}, true, true)
	if err := ApplyVariables(client, "p-1", "sl-1", changes); err != nil {
		t.Fatal(err)
	}
	got := f.mutations()
	want := []string{"POST /v2/variables", "POST /v2/variables", "PATCH /v2/variables/v-1", "DELETE /v2/variables/v-2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("mutations = %v, want %v", got, want)
	}
	after, _ := ListVariables(client, "p-1", "sl-1")
	byKey := map[string]Variable{}
	for _, v := range after {
		byKey[v.Key] = v
	}
	if len(after) != 3 || byKey["CHANGE"].Value != "new" || !byKey["TOKEN"].IsSecret || byKey["NEW"].IsSecret {
		t.Errorf("after = %+v", after)
	}
}

func TestApplyVariablesReportsAFailureWithoutTheValue(t *testing.T) {
	f := newFakeAPI(t)
	f.fail("POST", "/v2/variables", 400)
	changes := DiffVariables(nil, nil, map[string]string{"TOKEN": "very-secret-value"}, false, true)
	err := ApplyVariables(f.client(), "p-1", "sl-1", changes)
	if err == nil || !strings.Contains(err.Error(), "TOKEN") || strings.Contains(err.Error(), "very-secret-value") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildPlanCreatesAndUpdatesTheVariablesOfAServerlet(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "demo", Region: "europe",
		Serverlets: []config.ServerletConfig{{Cpu: 0.5, Serverlet: api.Serverlet{Name: "web", Image: "nginx"},
			Env: map[string]string{"PORT": "80"}, Secrets: map[string]string{"TOKEN": "s3cret-value!"}}}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || strings.Join(plan.Actions[0].Details, "|") != "env: +PORT|secrets: +TOKEN" {
		t.Fatalf("plan = %#v", plan.Actions)
	}
	if _, leaked := plan.Actions[0].Payload["secrets"]; leaked {
		t.Error("env and secrets are variables, not fields of the serverlet")
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	if len(f.collections["/v2/variables"]) != 2 {
		t.Fatalf("variables = %v", f.collections["/v2/variables"])
	}
	// the same config again changes nothing; a new value for the secret is noticed by its mask
	if again, err := BuildPlan(f.client(), cfg, false); err != nil || len(again.Actions) != 0 {
		t.Fatalf("second plan = %#v, %v", again, err)
	}
	cfg.Serverlets[0].Secrets["TOKEN"] = "other-secret-value"
	cfg.Serverlets[0].Env = map[string]string{"PORT": "81"}
	changed, err := BuildPlan(f.client(), cfg, false)
	if err != nil || len(changed.Actions) != 1 || strings.Join(changed.Actions[0].Details, "|") != "env: ~PORT|secrets: ~TOKEN" {
		t.Fatalf("changed plan = %#v, %v", changed, err)
	}
	if err := Apply(f.client(), changed); err != nil {
		t.Fatal(err)
	}
	for _, v := range f.collections["/v2/variables"] {
		if v["key"] == "PORT" && v["maskedValue"] != "81" {
			t.Errorf("PORT = %v", v)
		}
	}
}

func TestBuildPlanRefusesEnvWithoutAProject(t *testing.T) {
	f := newFakeAPI(t)
	cfg := &config.Config{Serverlets: []config.ServerletConfig{{Serverlet: api.Serverlet{Name: "web"}, Env: map[string]string{"A": "1"}}}}
	_, err := BuildPlan(f.client(), cfg, false)
	if err == nil || !strings.Contains(err.Error(), "project") {
		t.Fatalf("err = %v", err)
	}
}

func TestServerletIDByName(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("/v2/serverlets", map[string]interface{}{"id": "sl-1", "name": "web", "projectId": "p-1"})
	if id, err := serverletIDByName(f.client(), "p-1", "web"); err != nil || id != "sl-1" {
		t.Errorf("id = %q, %v", id, err)
	}
	if _, err := serverletIDByName(f.client(), "p-1", "ghost"); err == nil {
		t.Error("an unknown serverlet is an error")
	}
	f.fail("GET", "/v2/serverlets", 500)
	if _, err := serverletIDByName(f.client(), "p-1", "web"); err == nil {
		t.Error("a failed lookup is an error")
	}
}
