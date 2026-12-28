package commands

import (
	"fmt"
	"futrou-cli/src/apiclient"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/urfave/cli/v2"
)

// serverCommand manages the servers that belong to a workspace. Servers are
// infrastructure rather than project resources, so they are intentionally not
// part of futrou.json and never touched by "futrou up".
var serverCommand = &cli.Command{
	Name:  "server",
	Usage: "Manage servers",
	Subcommands: []*cli.Command{
		serverShellCommand,
		serverExecCommand,
		{
			Name:  "ls",
			Usage: "List servers",
			Flags: []cli.Flag{
				workspaceFlag,
				&cli.StringFlag{Name: "region", Usage: "Only list servers in this region ID"},
				&cli.StringSliceFlag{Name: "status", Usage: "Only list servers with this status: " + serverStatuses + " (repeat for several)"},
			},
			Action: func(c *cli.Context) error {
				filters := url.Values{}
				if v := c.String("region"); v != "" {
					filters.Set("regionId", v)
				}
				for _, status := range c.StringSlice("status") {
					status = strings.ToLower(strings.TrimSpace(status))
					if !slices.Contains(strings.Split(serverStatuses, ", "), status) {
						return fmt.Errorf("unknown --status %q (%s)", status, serverStatuses)
					}
					filters.Add("status", status)
				}
				path, err := workspaceQuery(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				values, err := url.ParseQuery(strings.TrimPrefix(path, "?"))
				if err != nil {
					return err
				}
				maps.Copy(values, filters)
				path = "/v2/servers" + queryString(values)
				var result interface{}
				_, err = client.RequestInto("GET", path, nil, &result)
				if err != nil {
					return err
				}
				result = withStatus(result, filters["status"])
				if isJSON(c) {
					return printJSON(result)
				}
				printTable(result, []string{"id", "name", "status", "hostname", "ipv4", "regionId", "arch", "seenAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a server by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("server", "/v2/servers"),
		},
		{
			Name:  "create",
			Usage: "Create a server in the workspace",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Required: true, Usage: "Server name"},
				&cli.StringFlag{Name: "region", Usage: "Region ID"},
				&cli.StringFlag{Name: "workspace", Aliases: []string{"w"}, Usage: "Workspace name or ID (default: the current one)"},
			},
			Action: func(c *cli.Context) error {
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				body := map[string]interface{}{"name": c.String("name")}
				if v := c.String("region"); v != "" {
					body["regionId"] = v
				}
				workspaceID, err := givenWorkspaceID(c)
				if err != nil {
					return err
				}
				setScope(body, workspaceID, "")
				var result interface{}
				_, err = client.RequestInto("POST", "/v2/servers", body, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				fmt.Printf("✓ Server created: %s\n", createdName(result, "name", c.String("name")))
				printDetails(result)
				return nil
			},
		},
		{
			Name:      "update",
			Usage:     "Update a server",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
				&cli.StringFlag{Name: "ipv4", Usage: "IPv4 address"},
				&cli.StringFlag{Name: "ipv6", Usage: "IPv6 address"},
				&cli.StringFlag{Name: "api-port", Hidden: true, Usage: "No longer supported"},
			},
			Action: updateAction(specFor("server", "/v2/servers"), []string{"name", "ipv4", "ipv6"}, func(c *cli.Context) (map[string]interface{}, error) {
				if c.IsSet("api-port") {
					return nil, fmt.Errorf("--api-port is no longer supported: a server sends its API port when it joins")
				}
				body := map[string]interface{}{}
				for flag, key := range map[string]string{"name": "name", "ipv4": "ipv4", "ipv6": "ipv6"} {
					if v := c.String(flag); v != "" {
						body[key] = v
					}
				}
				return body, nil
			}),
		},
		{
			Name:      "restart",
			Usage:     "Restart a server",
			ArgsUsage: "<name|id>",
			Action:    serverAction("restart"),
		},
		{
			Name:      "rm",
			Usage:     "Delete a server",
			ArgsUsage: "<name|id>",
			Action:    rmAction("server", "/v2/servers"),
		},
		{
			Name:      "metrics",
			Usage:     "Show server metrics",
			ArgsUsage: "<name|id>",
			Action:    metricsAction("server", "/v2/servers"),
		},
		{
			Name:      "logs",
			Usage:     "View server logs",
			ArgsUsage: "<name|id>",
			Flags: append([]cli.Flag{
				&cli.StringFlag{Name: "type", Usage: "Which logs: stdout (default, the node's own output), stderr, proxy, dns, waf, storage, or a resource type such as serverlet"},
				&cli.StringFlag{Name: "id", Usage: "Only logs of the resource with this ID"},
				&cli.StringFlag{Name: "instance", Usage: "Only logs of the instance with this ID"},
				&cli.StringFlag{Name: "instance-id", Hidden: true, Usage: "Same as --instance"},
			}, logFlags...),
			Action: func(c *cli.Context) error {
				extra := url.Values{}
				extra.Set("type", defaultServerLogType) // the API refuses a request without one
				for flag, key := range map[string]string{"type": "type", "id": "id"} {
					if v := c.String(flag); v != "" {
						extra.Set(key, v)
					}
				}
				if v := firstSet(c, "instance", "instance-id"); v != "" {
					extra.Set("instanceId", v)
				}
				return resourceLogsAction("server", "/v2/servers", logOptions{extra: extra})(c)
			},
		},
	},
}

// serverStatuses are the values of "server ls --status".
const serverStatuses = "online, degraded, offline, pending"

// withStatus keeps the listed servers that have one of the statuses (all without any):
// an API that does not know the filter returns every server.
func withStatus(rows interface{}, statuses []string) interface{} {
	list, ok := rows.([]interface{})
	if !ok || len(statuses) == 0 {
		return rows
	}
	kept := []interface{}{}
	for _, row := range list {
		if server, ok := row.(map[string]interface{}); ok && slices.Contains(statuses, fmt.Sprint(server["status"])) {
			kept = append(kept, row)
		}
	}
	return kept
}

// serverAction POSTs /v2/servers/<id>/<action>.
func serverAction(action string) cli.ActionFunc {
	return resourceAction(serverSpec, "/v2/servers", action)
}

// defaultServerLogType is the log of a server the API returns when none is asked for: the node's own output.
const defaultServerLogType = "stdout"

// serverSpec is how servers are addressed.
var serverSpec = refSpecs["/v2/servers"]

// serverShellURL builds the shell WebSocket URL of a server.
func serverShellURL(apiURL, serverID string) (string, error) {
	return shellWebsocketURL(apiURL, "/v2/servers/"+url.PathEscape(serverID)+"/shell")
}

// serverShellCommand and serverExecCommand behave exactly like their serverlet versions, for the machine itself.
var serverShellCommand = &cli.Command{
	Name:      "shell",
	Usage:     "Open an interactive shell on a server (exit ends it, Ctrl+C twice disconnects)",
	ArgsUsage: "<name|id>",
	Flags:     shellSessionFlags(),
	Action: func(c *cli.Context) error {
		return shellAction(c, "server", func(client *apiclient.ApiClient) (shellTarget, error) {
			ref := c.Args().First()
			if ref == "" {
				return shellTarget{}, serverSpec.missing()
			}
			id, err := resolveOne(c, client, serverSpec, ref)
			return shellTarget{kind: "server", resource: id}, err
		}, func(client *apiclient.ApiClient, t shellTarget) (string, error) {
			return serverShellURL(client.ApiUrl(), t.resource)
		})
	},
}

var serverExecCommand = &cli.Command{
	Name:      "exec",
	Usage:     "Run a command on a server and wait for it to exit",
	ArgsUsage: "<name|id> -- <command>",
	Flags:     []cli.Flag{execTimeoutFlag},
	Action: func(c *cli.Context) error {
		ref := c.Args().First()
		if ref == "" {
			return serverSpec.missing()
		}
		args := c.Args().Tail()
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		command := execCommandLine(args)
		if command == "" {
			return fmt.Errorf("command required, e.g. futrou server exec <name|id> -- <command>")
		}
		timeout, err := execTimeout(c)
		if err != nil {
			return err
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverSpec, ref)
		if err != nil {
			return err
		}
		wsURL, err := serverShellURL(client.ApiUrl(), id)
		if err != nil {
			return err
		}
		return finishExec(runExecTimeout(wsURL, client.ApiToken(), command, timeout))
	},
}
