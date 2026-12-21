package commands

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/deployer"

	"github.com/urfave/cli/v2"
)

var envNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

var serverletEnvCommand = &cli.Command{
	Name:  "env",
	Usage: "Manage the environment variables and secrets of a serverlet",
	Subcommands: []*cli.Command{
		{
			Name:      "ls",
			Usage:     "List the variables of a serverlet (a secret is shown only as a mask)",
			ArgsUsage: "<name|id>",
			Action: func(c *cli.Context) error {
				client, projectID, id, err := envTarget(c)
				if err != nil {
					return err
				}
				variables, err := deployer.ListVariables(client, projectID, id)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(variables)
				}
				rows := make([]map[string]any, len(variables))
				for i, v := range variables {
					kind := "visible"
					if v.IsSecret {
						kind = "secret"
					}
					rows[i] = map[string]any{"key": v.Key, "value": v.Value, "type": kind}
				}
				printTable(rows, []string{"key", "value", "type"})
				return nil
			},
		},
		{
			Name:      "set",
			Usage:     "Create or update variables of a serverlet, keeping the others",
			ArgsUsage: "<name|id> <KEY=VALUE>...",
			Flags:     []cli.Flag{&cli.BoolFlag{Name: "secret", Usage: "Make them secrets: the value is never returned by the API"}},
			Action: func(c *cli.Context) error {
				values, err := parseAssignments(c.Args().Tail())
				if err != nil {
					return err
				}
				if len(values) == 0 {
					return fmt.Errorf("give at least one KEY=VALUE")
				}
				client, projectID, id, err := envTarget(c)
				if err != nil {
					return err
				}
				remote, err := deployer.ListVariables(client, projectID, id)
				if err != nil {
					return err
				}
				var env, secrets map[string]string
				if c.Bool("secret") {
					secrets = values
				} else {
					env = values
				}
				changes := deployer.DiffVariables(remote, env, secrets, false, false)
				changes = forceSecrets(remote, changes, secrets)
				if err := deployer.ApplyVariables(client, projectID, id, changes); err != nil {
					return err
				}
				return printVariableResult(c, "set", len(values))
			},
		},
		{
			Name:      "rm",
			Usage:     "Remove variables of a serverlet",
			ArgsUsage: "<name|id> <KEY>...",
			Action: func(c *cli.Context) error {
				keys := c.Args().Tail()
				if len(keys) == 0 {
					return fmt.Errorf("give at least one KEY to remove")
				}
				client, projectID, id, err := envTarget(c)
				if err != nil {
					return err
				}
				remote, err := deployer.ListVariables(client, projectID, id)
				if err != nil {
					return err
				}
				var changes deployer.VariableChanges
				for _, key := range keys {
					found := false
					for _, v := range remote {
						if strings.EqualFold(v.Key, key) {
							changes.Delete, found = append(changes.Delete, v), true
						}
					}
					if !found {
						return fmt.Errorf("the serverlet has no variable %s", key)
					}
				}
				if err := deployer.ApplyVariables(client, projectID, id, changes); err != nil {
					return err
				}
				return printVariableResult(c, "removed", len(keys))
			},
		},
		{
			Name:      "replace",
			Usage:     "Replace all variables of a serverlet with the given ones (none: removes them all)",
			ArgsUsage: "<name|id> [KEY=VALUE]... [--secret KEY=VALUE]...",
			Flags:     []cli.Flag{&cli.StringSliceFlag{Name: "secret", Usage: "A secret variable KEY=VALUE; repeat for more"}},
			Action: func(c *cli.Context) error {
				env, err := parseAssignments(c.Args().Tail())
				if err != nil {
					return err
				}
				secrets, err := parseAssignments(c.StringSlice("secret"))
				if err != nil {
					return err
				}
				for key := range secrets {
					for other := range env {
						if strings.EqualFold(key, other) {
							return fmt.Errorf("%s is given both as a variable and as a secret", key)
						}
					}
				}
				client, projectID, id, err := envTarget(c)
				if err != nil {
					return err
				}
				remote, err := deployer.ListVariables(client, projectID, id)
				if err != nil {
					return err
				}
				changes := forceSecrets(remote, deployer.DiffVariables(remote, env, secrets, true, true), secrets)
				if err := deployer.ApplyVariables(client, projectID, id, changes); err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(map[string]any{"status": "replaced", "variables": len(env) + len(secrets)})
				}
				fmt.Printf("✓ Replaced the variables: %d variable(s), %d secret(s)\n", len(env), len(secrets))
				return nil
			},
		},
	},
}

// forceSecrets makes every given secret part of the changes, even when its mask
// looks unchanged: the value of a secret cannot be compared, so one the user
// names is always written.
func forceSecrets(remote []deployer.Variable, changes deployer.VariableChanges, values map[string]string) deployer.VariableChanges {
	planned := map[string]bool{}
	for _, v := range append(append([]deployer.VariableChange{}, changes.Create...), changes.Update...) {
		planned[v.Key] = true
	}
	for key, value := range values {
		key = strings.ToUpper(key)
		if planned[key] {
			continue
		}
		for _, v := range remote {
			if strings.EqualFold(v.Key, key) {
				changes.Update = append(changes.Update, deployer.VariableChange{ID: v.ID, Key: key, Value: value, Secret: true})
			}
		}
	}
	return changes
}

// envTarget resolves the serverlet named by the first argument: its project is
// where its variables live.
func envTarget(c *cli.Context) (client *apiclient.ApiClient, projectID, id string, err error) {
	ref := c.Args().First()
	if ref == "" {
		return nil, "", "", serverletSpec.missing()
	}
	client, err = requireAuth(c)
	if err != nil {
		return nil, "", "", err
	}
	if id, err = resolveOne(c, client, serverletSpec, ref); err != nil {
		return nil, "", "", err
	}
	var serverlet struct {
		ID        string `json:"id"`
		ProjectID string `json:"projectId"`
	}
	if _, err = client.RequestInto("GET", "/v2/serverlets/"+url.PathEscape(id), nil, &serverlet); err != nil {
		return nil, "", "", err
	}
	if serverlet.ProjectID == "" {
		return nil, "", "", fmt.Errorf("serverlet %s is not in a project, so it cannot have variables", id)
	}
	return client, serverlet.ProjectID, serverlet.ID, nil
}

// parseAssignments reads KEY=VALUE arguments. The value is everything after the
// first "=", so it may contain more of them.
func parseAssignments(args []string) (map[string]string, error) {
	values := map[string]string{}
	seen := map[string]string{}
	for _, arg := range args {
		key, value, ok := strings.Cut(arg, "=")
		if !ok {
			return nil, fmt.Errorf("%q is not KEY=VALUE", arg)
		}
		if !envNamePattern.MatchString(key) {
			return nil, fmt.Errorf("%q is not a valid variable name (letters, digits, _ and -)", key)
		}
		upper := strings.ToUpper(key)
		if other, dup := seen[upper]; dup {
			return nil, fmt.Errorf("%s and %s are the same variable", other, key)
		}
		seen[upper] = key
		values[key] = value
	}
	return values, nil
}

func printVariableResult(c *cli.Context, status string, n int) error {
	if isJSON(c) {
		return printJSON(map[string]any{"status": status, "variables": n})
	}
	fmt.Printf("✓ %s %d variable(s)\n", upperFirst(status), n)
	return nil
}
