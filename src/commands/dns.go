package commands

import (
	"fmt"

	"github.com/urfave/cli/v2"
)

var dnsCommand = &cli.Command{
	Name:  "dns",
	Usage: "Manage DNS zones and records",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List DNS zones (--project: only one project)",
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
				spin := startProgress(c, "Listing DNS zones...")
				defer spin.done()
				var result interface{}
				_, err = client.RequestInto("GET", "/v2/dns"+query, nil, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				withProjectNames(client, query, result)
				spin.done()
				printTable(result, []string{"id", "domain", "project", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a DNS zone by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("DNS zone", "/v2/dns"),
		},
		{
			Name:  "create",
			Usage: "Create DNS zones in the default project, or in --project",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Zone domain name (or give one or more as arguments)"},
				workspaceFlag,
				projectFlag,
			},
			Action: createAction(specFor("DNS zone", "/v2/dns"), "domain", "name", func(c *cli.Context) (map[string]interface{}, error) {
				return map[string]interface{}{}, nil
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a DNS zone",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Zone domain name"},
			},
			Action: updateAction(specFor("DNS zone", "/v2/dns"), []string{"name"}, func(c *cli.Context) (map[string]interface{}, error) {
				body := map[string]interface{}{}
				if v := c.String("name"); v != "" {
					body["name"] = v
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a DNS zone",
			ArgsUsage: "<name|id>",
			Action:    rmAction("DNS zone", "/v2/dns"),
		},
		{
			Name:      "metrics",
			Usage:     "Get metrics for a DNS zone",
			ArgsUsage: "<name|id>",
			Action:    metricsAction("DNS zone", "/v2/dns"),
		},
		{
			Name:      "logs",
			Usage:     "View logs for a DNS zone",
			ArgsUsage: "<name|id>",
			Flags:     logFlags,
			Action:    resourceLogsAction("DNS zone", "/v2/dns", logOptions{hasTail: true}),
			Subcommands: []*cli.Command{
				{
					Name:      "tail",
					Usage:     "View recent logs for a DNS zone",
					ArgsUsage: "<name|id>",
					Flags:     logFlags,
					Action:    resourceLogsAction("DNS zone", "/v2/dns", logOptions{hasTail: true, forceTail: true}),
				},
			},
		},
		{
			Name:  "record",
			Usage: "Manage DNS records for a zone",
			Subcommands: []*cli.Command{
				{
					Name:      "ls",
					Usage:     "List records in a DNS zone",
					ArgsUsage: "<zone-name|id>",
					Action: func(c *cli.Context) error {
						zoneId := c.Args().First()
						client, zoneId, err := resolveRef(c, refSpecs["/v2/dns"], zoneId)
						if err != nil {
							return err
						}
						var result interface{}
						_, err = client.RequestInto("GET", "/v2/dns/"+zoneId+"/records", nil, &result)
						if err != nil {
							return err
						}
						if isJSON(c) {
							return printJSON(result)
						}
						printTable(result, []string{"id", "name", "type", "value", "ttl", "priority"})
						return nil
					},
				},
				{
					Name:      "show",
					Usage:     "Show a DNS record",
					ArgsUsage: "<zone-name|id> <record-id>",
					Action: func(c *cli.Context) error {
						zoneId := c.Args().Get(0)
						recordId := c.Args().Get(1)
						if zoneId == "" || recordId == "" {
							return fmt.Errorf("zone name or ID and record ID required")
						}
						client, zoneId, err := resolveRef(c, refSpecs["/v2/dns"], zoneId)
						if err != nil {
							return err
						}
						var result interface{}
						_, err = client.RequestInto("GET", "/v2/dns/"+zoneId+"/records/"+recordId, nil, &result)
						if err != nil {
							return err
						}
						if isJSON(c) {
							return printJSON(result)
						}
						printDetails(result)
						return nil
					},
				},
				{
					Name:      "create",
					Usage:     "Create a DNS record",
					ArgsUsage: "<zone-name|id>",
					Flags: []cli.Flag{
						&cli.StringFlag{Name: "name", Required: true, Usage: "Record name (e.g. www or @)"},
						&cli.StringFlag{Name: "type", Required: true, Usage: "Record type (A, AAAA, CNAME, MX, TXT, ...)"},
						&cli.StringFlag{Name: "value", Required: true, Usage: "Record value"},
						&cli.IntFlag{Name: "ttl", Value: 300, Usage: "TTL in seconds"},
						&cli.IntFlag{Name: "priority", Usage: "Priority (MX, SRV records)"},
					},
					Action: func(c *cli.Context) error {
						zoneId := c.Args().First()
						client, zoneId, err := resolveRef(c, refSpecs["/v2/dns"], zoneId)
						if err != nil {
							return err
						}
						body := map[string]interface{}{
							"name":  c.String("name"),
							"type":  c.String("type"),
							"value": c.String("value"),
							"ttl":   c.Int("ttl"),
						}
						if c.IsSet("priority") {
							body["priority"] = c.Int("priority")
						}
						var result interface{}
						_, err = client.RequestInto("POST", "/v2/dns/"+zoneId+"/records", body, &result)
						if err != nil {
							return err
						}
						if isJSON(c) {
							return printJSON(result)
						}
						fmt.Printf("✓ DNS record created: %s\n", createdName(result, "name", c.String("name")))
						return nil
					},
				},
				{
					Name:      "update",
					Usage:     "Update a DNS record",
					ArgsUsage: "<zone-name|id> <record-id>",
					Flags: []cli.Flag{
						&cli.StringFlag{Name: "name", Usage: "Record name"},
						&cli.StringFlag{Name: "type", Usage: "Record type"},
						&cli.StringFlag{Name: "value", Usage: "Record value"},
						&cli.IntFlag{Name: "ttl", Usage: "TTL in seconds"},
						&cli.IntFlag{Name: "priority", Usage: "Priority"},
					},
					Action: func(c *cli.Context) error {
						zoneId := c.Args().Get(0)
						recordId := c.Args().Get(1)
						if zoneId == "" || recordId == "" {
							return fmt.Errorf("zone name or ID and record ID required")
						}
						client, zoneId, err := resolveRef(c, refSpecs["/v2/dns"], zoneId)
						if err != nil {
							return err
						}
						body := map[string]interface{}{}
						if v := c.String("name"); v != "" {
							body["name"] = v
						}
						if v := c.String("type"); v != "" {
							body["type"] = v
						}
						if v := c.String("value"); v != "" {
							body["value"] = v
						}
						if c.IsSet("ttl") {
							body["ttl"] = c.Int("ttl")
						}
						if c.IsSet("priority") {
							body["priority"] = c.Int("priority")
						}
						if len(body) == 0 {
							return fmt.Errorf("no fields to update")
						}
						var result interface{}
						_, err = client.RequestInto("PATCH", "/v2/dns/"+zoneId+"/records/"+recordId, body, &result)
						if err != nil {
							return err
						}
						if isJSON(c) {
							return printJSON(result)
						}
						fmt.Println("✓ DNS record updated")
						return nil
					},
				},
				{
					Name:      "rm",
					Usage:     "Delete a DNS record",
					ArgsUsage: "<zone-name|id> <record-id>",
					Action: func(c *cli.Context) error {
						zoneId := c.Args().Get(0)
						recordId := c.Args().Get(1)
						if zoneId == "" || recordId == "" {
							return fmt.Errorf("zone name or ID and record ID required")
						}
						client, zoneId, err := resolveRef(c, refSpecs["/v2/dns"], zoneId)
						if err != nil {
							return err
						}
						_, err = client.RequestInto("DELETE", "/v2/dns/"+zoneId+"/records/"+recordId, nil, nil)
						if err != nil {
							return err
						}
						if isJSON(c) {
							return printJSON(map[string]string{"status": "deleted"})
						}
						fmt.Println("✓ DNS record deleted")
						return nil
					},
				},
			},
		},
	},
}
