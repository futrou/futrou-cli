package deployer

import (
	"fmt"
	"futrou-cli/src/config"
	"net/url"
	"sort"
	"strings"

	"futrou-cli/src/services"
)

// Variable is an environment variable of a serverlet as Cloud returns it. Value
// is what Cloud shows: the real value of a visible variable, only a mask of a
// secret (the real value is never returned).
type Variable struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Value    string `json:"maskedValue"`
	IsSecret bool   `json:"isSecret"`
}

// VariableChange is a variable to create or to update.
type VariableChange struct {
	ID     string // of the existing variable; empty for a new one
	Key    string
	Value  string
	Secret bool
}

// VariableChanges is what makes the variables of a serverlet equal to the config.
type VariableChanges struct {
	Create []VariableChange
	Update []VariableChange
	Delete []Variable
}

// Changed reports whether there is anything to do.
func (c VariableChanges) Changed() bool {
	return len(c.Create)+len(c.Update)+len(c.Delete) > 0
}

// MaskSecret is how Cloud shows a secret (the same rule as Cloud's maskSecret):
// longer than 8 characters keeps 2 at each end, 5 to 8 keeps 1, shorter is all
// asterisks. It lets a secret be compared with the one Cloud holds.
func MaskSecret(value string) string {
	runes := []rune(value)
	n := len(runes)
	switch {
	case n > 8:
		return string(runes[:2]) + strings.Repeat("*", n-4) + string(runes[n-2:])
	case n > 4:
		return string(runes[:1]) + strings.Repeat("*", n-2) + string(runes[n-1:])
	}
	return strings.Repeat("*", 5)
}

// ListVariables returns the variables of one serverlet.
func ListVariables(client *services.ApiClient, projectID, serverletID string) ([]Variable, error) {
	query := url.Values{"projectId": {projectID}, "serverletId": {serverletID}, "limit": {"500"}}
	var variables []Variable
	if _, err := client.RequestInto("GET", "/v2/variables?"+query.Encode(), nil, &variables); err != nil {
		return nil, fmt.Errorf("listing variables: %w", err)
	}
	return variables, nil
}

// DiffVariables compares the variables of a serverlet with the wanted ones.
// env holds visible values and secrets secret ones. Keys are compared in upper
// case, as Cloud stores them. manageEnv and manageSecrets say which kind the
// config declares: a kind that is not declared is left as it is, a declared one
// is made exact, so a variable it does not list is deleted.
//
// A secret is compared by its mask, because its value is never returned: a
// secret that differs only in the characters the mask hides is not noticed.
// Setting it with `futrou serverlet env set --secret` always writes it.
func DiffVariables(remote []Variable, env, secrets map[string]string, manageEnv, manageSecrets bool) VariableChanges {
	var changes VariableChanges
	existing := map[string]Variable{}
	for _, v := range remote {
		existing[strings.ToUpper(v.Key)] = v
	}
	wanted := map[string]bool{}
	consider := func(values map[string]string, secret bool) {
		for key, value := range values {
			key = strings.ToUpper(key)
			wanted[key] = true
			change := VariableChange{Key: key, Value: value, Secret: secret}
			current, found := existing[key]
			switch {
			case !found:
				changes.Create = append(changes.Create, change)
			case current.IsSecret != secret || (secret && current.Value != MaskSecret(value)) || (!secret && current.Value != value):
				change.ID = current.ID
				changes.Update = append(changes.Update, change)
			}
		}
	}
	consider(env, false)
	consider(secrets, true)
	for _, v := range remote {
		if wanted[strings.ToUpper(v.Key)] {
			continue
		}
		if (v.IsSecret && manageSecrets) || (!v.IsSecret && manageEnv) {
			changes.Delete = append(changes.Delete, v)
		}
	}
	byKey := func(list []VariableChange) {
		sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
	}
	byKey(changes.Create)
	byKey(changes.Update)
	sort.Slice(changes.Delete, func(i, j int) bool { return changes.Delete[i].Key < changes.Delete[j].Key })
	return changes
}

// Describe is the plan lines of the changes. They name keys only, never values.
func (c VariableChanges) Describe() []string {
	var lines []string
	for _, secret := range []bool{false, true} {
		var parts []string
		add := func(sign string, key string, isSecret bool) {
			if isSecret == secret {
				parts = append(parts, sign+key)
			}
		}
		for _, v := range c.Create {
			add("+", v.Key, v.Secret)
		}
		for _, v := range c.Update {
			add("~", v.Key, v.Secret)
		}
		for _, v := range c.Delete {
			add("-", v.Key, v.IsSecret)
		}
		if len(parts) > 0 {
			label := "env"
			if secret {
				label = "secrets"
			}
			lines = append(lines, label+": "+strings.Join(parts, " "))
		}
	}
	return lines
}

// ApplyVariables makes the changes. Errors name the key, never the value.
func ApplyVariables(client *services.ApiClient, projectID, serverletID string, changes VariableChanges) error {
	var ignored interface{}
	for _, v := range changes.Create {
		body := map[string]interface{}{"projectId": projectID, "serverletId": serverletID, "key": v.Key, "value": v.Value, "isSecret": v.Secret}
		if _, err := client.RequestInto("POST", "/v2/variables", body, &ignored); err != nil {
			return fmt.Errorf("creating variable %s: %w", v.Key, err)
		}
	}
	for _, v := range changes.Update {
		body := map[string]interface{}{"value": v.Value, "isSecret": v.Secret}
		if _, err := client.RequestInto("PATCH", "/v2/variables/"+url.PathEscape(v.ID), body, &ignored); err != nil {
			return fmt.Errorf("updating variable %s: %w", v.Key, err)
		}
	}
	for _, v := range changes.Delete {
		if _, err := client.RequestInto("DELETE", "/v2/variables/"+url.PathEscape(v.ID), map[string]interface{}{}, nil); err != nil {
			return fmt.Errorf("deleting variable %s: %w", v.Key, err)
		}
	}
	return nil
}

// serverletVariables are the env and secrets a serverlet of the config declares.
type serverletVariables struct {
	name                 string
	projectID            string
	env, secrets         map[string]string
	manageEnv, manageSec bool
}

// takeVariables removes env and secrets from the payload of a serverlet (Cloud
// keeps them as variables, not as serverlet fields) and returns them, or nil
// when the serverlet declares none.
func takeVariables(payload map[string]interface{}, name string, remote *config.Config) (*serverletVariables, error) {
	v := &serverletVariables{name: name, env: stringsOf(payload["env"]), secrets: stringsOf(payload["secrets"])}
	delete(payload, "env")
	delete(payload, "secrets")
	v.manageEnv, v.manageSec = len(v.env) > 0, len(v.secrets) > 0
	if !v.manageEnv && !v.manageSec {
		return nil, nil
	}
	if remote != nil {
		_, v.projectID = remote.Scope()
	}
	if v.projectID == "" {
		return nil, fmt.Errorf("serverlet %q declares env or secrets, which belong to a project: set \"project\" in the config", name)
	}
	return v, nil
}

func stringsOf(value interface{}) map[string]string {
	object, _ := value.(map[string]interface{})
	out := make(map[string]string, len(object))
	for key, item := range object {
		out[key] = fmt.Sprint(item)
	}
	return out
}

// planCreate adds the variables to the creation of a serverlet: they are
// written once the serverlet exists.
func (v *serverletVariables) planCreate(action *Action) {
	changes := DiffVariables(nil, v.env, v.secrets, v.manageEnv, v.manageSec)
	action.Details = append(action.Details, changes.Describe()...)
	action.after = func(client *services.ApiClient) error {
		id, err := serverletIDByName(client, v.projectID, v.name)
		if err != nil {
			return err
		}
		return ApplyVariables(client, v.projectID, id, changes)
	}
}

// planUpdate compares the variables of an existing serverlet and, when they
// differ, adds the change to the action.
func (v *serverletVariables) planUpdate(client *services.ApiClient, action *Action) error {
	remote, err := ListVariables(client, v.projectID, action.ID)
	if err != nil {
		return err
	}
	changes := DiffVariables(remote, v.env, v.secrets, v.manageEnv, v.manageSec)
	if !changes.Changed() {
		return nil
	}
	action.Details = append(action.Details, changes.Describe()...)
	action.after = func(client *services.ApiClient) error {
		return ApplyVariables(client, v.projectID, action.ID, changes)
	}
	return nil
}

func serverletIDByName(client *services.ApiClient, projectID, name string) (string, error) {
	var serverlets []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/serverlets?projectId="+url.QueryEscape(projectID), nil, &serverlets); err != nil {
		return "", fmt.Errorf("finding serverlet %q: %w", name, err)
	}
	for _, s := range serverlets {
		if stringValue(s["name"]) == name {
			return stringValue(s["id"]), nil
		}
	}
	return "", fmt.Errorf("serverlet %q not found to set its variables", name)
}
