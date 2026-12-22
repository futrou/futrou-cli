package commands

import (
	"fmt"
	"futrou-cli/src/apiclient"
	"net/url"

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
			ArgsUsage: "<name|id>",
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
