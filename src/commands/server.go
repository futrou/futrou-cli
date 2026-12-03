package commands

import (
	"fmt"
	"futrou-cli/src/services"
	"net/url"
	"os"
	"strings"

	"github.com/urfave/cli/v2"
)

// serverCommand manages the servers that belong to a workspace. Servers are
// infrastructure rather than project resources, so they are intentionally not
// part of futrou.json and never touched by "futrou deploy".
var serverCommand = &cli.Command{
	Name:  "server",
	Usage: "Manage servers",
	Subcommands: []*cli.Command{
		serverShellCommand,
		serverExecCommand,
		{
			Name:  "ls",
			Usage: "List servers",
			Flags: []cli.Flag{workspaceFlag, &cli.StringFlag{Name: "region", Usage: "Only list servers in this region ID"}},
			Action: func(c *cli.Context) error {
				path, err := workspaceQuery(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				path = "/v2/servers" + path
				if v := c.String("region"); v != "" {
					path += "&regionId=" + url.QueryEscape(v)
				}
				var result interface{}
				_, err = client.RequestInto("GET", path, nil, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				printTable(result, []string{"id", "name", "hostname", "ipv4", "regionId", "arch", "seenAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a server by name or ID",
			ArgsUsage: "<id>",
			Action:    serverAction("GET", "", ""),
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
				if c.IsSet("workspace") {
					workspaceID, err := resolveWorkspaceID(c)
					if err != nil {
						return err
					}
					body["workspaceId"] = workspaceID
				}
				var result interface{}
				_, err = client.RequestInto("POST", "/v2/servers", body, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				fmt.Println("✓ Server created")
				printJSON(result)
				return nil
			},
		},
		{
			Name:      "update",
			Usage:     "Update a server",
			ArgsUsage: "<id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
				&cli.StringFlag{Name: "ipv4", Usage: "IPv4 address"},
				&cli.StringFlag{Name: "ipv6", Usage: "IPv6 address"},
				&cli.StringFlag{Name: "api-port", Usage: "Server API port"},
			},
			Action: updateAction(specFor("server", "/v2/servers"), []string{"name", "ipv4", "ipv6"}, func(c *cli.Context) (map[string]interface{}, error) {
				body := map[string]interface{}{}
				for flag, key := range map[string]string{"name": "name", "ipv4": "ipv4", "ipv6": "ipv6", "api-port": "apiPort"} {
					if v := c.String(flag); v != "" {
						body[key] = v
					}
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a server",
			ArgsUsage: "<id>",
			Action:    rmAction("server", "/v2/servers"),
		},
		{
			Name:      "metrics",
			Usage:     "Show server metrics",
			ArgsUsage: "<id>",
			Action:    metricsAction("server", "/v2/servers"),
		},
		{
			Name:      "logs",
			Usage:     "View server logs",
			ArgsUsage: "<id>",
			Flags: append([]cli.Flag{
				&cli.StringFlag{Name: "type", Usage: "Only logs of this resource type (e.g. serverlet, storage)"},
				&cli.StringFlag{Name: "id", Usage: "Only logs of the resource with this ID"},
				&cli.StringFlag{Name: "instance", Usage: "Only logs of the instance with this ID"},
				&cli.StringFlag{Name: "instance-id", Hidden: true, Usage: "Same as --instance"},
			}, logFlags...),
			Action: func(c *cli.Context) error {
				extra := url.Values{}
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

// serverAction runs a request against /v2/servers/<id><suffix> and prints the
// JSON response, or message when set and the response is not requested as JSON.
func serverAction(method, suffix, message string) cli.ActionFunc {
	return func(c *cli.Context) error {
		id := c.Args().First()
		if id == "" {
			return fmt.Errorf("server ID required")
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		path := "/v2/servers/" + id + suffix
		var result interface{}
		_, err = client.RequestInto(method, path, nil, &result)
		if err != nil {
			return err
		}
		if message != "" && !isJSON(c) {
			fmt.Println(message)
			return nil
		}
		return printJSON(result)
	}
}

// serverShellURL builds the shell WebSocket URL of a server.
func serverShellURL(apiURL, serverID string) (string, error) {
	return shellWebsocketURL(apiURL, "/v2/servers/"+url.PathEscape(serverID)+"/shell")
}

// serverShellCommand and serverExecCommand behave exactly like their serverlet versions, for the machine itself.
var serverShellCommand = &cli.Command{
	Name:      "shell",
	Usage:     "Open an interactive shell on a server (exit ends it, Ctrl+C twice disconnects)",
	ArgsUsage: "<id>",
	Flags:     shellSessionFlags(),
	Action: func(c *cli.Context) error {
		return shellAction(c, "server", func(*services.ApiClient) (shellTarget, error) {
			id := c.Args().First()
			if id == "" {
				return shellTarget{}, fmt.Errorf("server ID required")
			}
			return shellTarget{kind: "server", resource: id}, nil
		}, func(client *services.ApiClient, t shellTarget) (string, error) {
			return serverShellURL(client.ApiUrl(), t.resource)
		})
	},
}

var serverExecCommand = &cli.Command{
	Name:      "exec",
	Usage:     "Run a command on a server and wait for it to exit",
	ArgsUsage: "<id> -- <command>",
	Action: func(c *cli.Context) error {
		id := c.Args().First()
		if id == "" {
			return fmt.Errorf("server ID required")
		}
		args := c.Args().Tail()
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		command := strings.Join(args, " ")
		if command == "" {
			return fmt.Errorf("command required, e.g. futrou server exec <id> -- <command>")
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		wsURL, err := serverShellURL(client.ApiUrl(), id)
		if err != nil {
			return err
		}
		code, err := runExec(wsURL, client.ApiToken(), command)
		if err != nil {
			return err
		}
		os.Exit(code)
		return nil
	},
}
