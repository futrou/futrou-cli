package commands

import (
	"fmt"

	"github.com/urfave/cli/v2"
)

var networkCommand = &cli.Command{
	Name:  "network",
	Usage: "Manage networks",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List networks (--project: only one project)",
			Flags: []cli.Flag{workspaceFlag, projectFlag},
			Action: func(c *cli.Context) error {
				query, err := listQuery(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				spin := startProgress(c, "Listing networks...")
				defer spin.done()
				var result interface{}
				_, err = client.RequestInto("GET", "/v2/networks"+query, nil, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				if rows, ok := result.([]interface{}); ok {
					for _, row := range rows {
						if network, ok := row.(map[string]interface{}); ok {
							tidyNetwork(network)
						}
					}
				}
				withProjectNames(client, query, result)
				spin.done()
				printTable(result, []string{"id", "name", "project", "ipv4Subnet", "ipv6Subnet", "internal", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a network by name or ID",
			ArgsUsage: "<name|id>...",
			Action:    showAction("network", "/v2/networks"),
		},
		{
			Name:  "create",
			Usage: "Create networks in the default project, or in --project",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Network name (or give one or more as arguments)"},
				&cli.StringFlag{Name: "ipv4", Usage: "IPv4 CIDR"},
				&cli.StringFlag{Name: "ipv6", Usage: "IPv6 CIDR"},
				&cli.BoolFlag{Name: "internal", Usage: "Internal-only network (no outbound access)"},
				&cli.StringFlag{Name: "region", Usage: "Region ID"},
				workspaceFlag,
				projectFlag,
			},
			Action: createAction(specFor("network", "/v2/networks"), "name", "name", func(c *cli.Context) (map[string]interface{}, error) {
				body := map[string]interface{}{}
				for _, key := range []string{"ipv4", "ipv6"} {
					if v := c.String(key); v != "" {
						body[key] = v
					}
				}
				if c.IsSet("internal") {
					body["internal"] = fmt.Sprint(c.Bool("internal"))
				}
				if v := c.String("region"); v != "" {
					body["regionId"] = v
				}
				return body, nil
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a network",
			ArgsUsage: "<id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
				&cli.StringFlag{Name: "ipv4", Usage: "IPv4 CIDR"},
				&cli.StringFlag{Name: "ipv6", Usage: "IPv6 CIDR"},
				&cli.BoolFlag{Name: "internal", Usage: "Internal-only network"},
			},
			Action: updateAction(specFor("network", "/v2/networks"), []string{"name"}, func(c *cli.Context) (map[string]interface{}, error) {
				body := map[string]interface{}{}
				for _, key := range []string{"name", "ipv4", "ipv6"} {
					if v := c.String(key); v != "" {
						body[key] = v
					}
				}
				if c.IsSet("internal") {
					body["internal"] = fmt.Sprint(c.Bool("internal"))
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a network",
			ArgsUsage: "<id>",
			Action:    rmAction("network", "/v2/networks"),
		},
		{
			Name:      "devices",
			Usage:     "List devices attached to a network",
			ArgsUsage: "<id>",
			Action: func(c *cli.Context) error {
				return networkRequest(c, "GET", "/v2/networks/%s/devices", nil)
			},
		},
		{
			Name:      "metrics",
			Usage:     "Show network metrics",
			ArgsUsage: "<id>",
			Action:    metricsAction("network", "/v2/networks"),
		},
	},
}

// networkRequest runs a body-less request against a path template taking the
// network ID as its first argument and prints the JSON response.
func networkRequest(c *cli.Context, method, pathFmt string, body interface{}) error {
	id := c.Args().First()
	if id == "" {
		return fmt.Errorf("network ID required")
	}
	client, err := requireAuth(c)
	if err != nil {
		return err
	}
	var result interface{}
	_, err = client.RequestInto(method, fmt.Sprintf(pathFmt, id), body, &result)
	if err != nil {
		return err
	}
	if isJSON(c) || method != "GET" {
		return printJSON(result)
	}
	printDetails(result)
	return nil
}

// tidyNetwork prepares a network for the text output only (JSON is untouched):
// its ranges are subnets, shown as the IPv4 and IPv6 subnet, and the region is not shown.
func tidyNetwork(network map[string]interface{}) {
	delete(network, "regionId")
	for _, family := range []string{"ipv4", "ipv6"} {
		if value, ok := network[family]; ok {
			network[family+"Subnet"] = value
			delete(network, family)
		}
	}
}
