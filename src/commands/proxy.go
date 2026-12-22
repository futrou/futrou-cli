package commands

import (
	"fmt"

	"github.com/urfave/cli/v2"
)

var proxyCommand = &cli.Command{
	Name:  "proxy",
	Usage: "Manage HTTPs/TCP/UDP proxies",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List proxies (--project: only one project)",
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
				spin := startProgress(c, "Listing proxies...")
				defer spin.done()
				var result interface{}
				_, err = client.RequestInto("GET", "/v2/proxies"+query, nil, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				if rows, ok := result.([]interface{}); ok {
					for _, row := range rows {
						if proxy, ok := row.(map[string]interface{}); ok {
							tidyProxy(proxy)
						}
					}
				}
				withProjectNames(client, query, result)
				spin.done()
				printTable(result, []string{"id", "domain", "project", "type", "target", "proxyPort", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a proxy by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("proxy", "/v2/proxies"),
		},
		{
			Name:  "create",
			Usage: "Create proxies in the default project, or in --project",
			Flags: []cli.Flag{
				workspaceFlag,
				projectFlag,
				&cli.StringFlag{Name: "domain", Usage: "Domain name (or give one or more as arguments)"},
				&cli.StringFlag{Name: "target", Required: true, Usage: "Target host"},
				&cli.IntFlag{Name: "port", Value: 80, Usage: "Target port"},
				&cli.StringFlag{Name: "type", Value: "http", Usage: "Proxy type (http, tcp, udp)"},
				&cli.StringFlag{Name: "strategy", Usage: "Load balancing strategy"},
				&cli.BoolFlag{Name: "https", Usage: "Enforce HTTPS"},
			},
			Action: createAction(specFor("proxy", "/v2/proxies"), "domain", "domain", func(c *cli.Context) (map[string]interface{}, error) {
				body := map[string]interface{}{"target": c.String("target"), "port": c.Int("port"), "type": c.String("type")}
				if c.Bool("https") {
					body["enforceHttps"] = true
				}
				if s := c.String("strategy"); s != "" {
					body["strategy"] = s
				}
				return body, nil
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a proxy",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "domain", Usage: "Domain name"},
				&cli.StringFlag{Name: "target", Usage: "Target host"},
				&cli.IntFlag{Name: "port", Usage: "Target port"},
				&cli.StringFlag{Name: "type", Usage: "Proxy type"},
				&cli.BoolFlag{Name: "https", Usage: "Enforce HTTPS"},
			},
			Action: updateAction(specFor("proxy", "/v2/proxies"), []string{"domain"}, func(c *cli.Context) (map[string]interface{}, error) {
				body := map[string]interface{}{}
				for _, key := range []string{"domain", "target", "type"} {
					if v := c.String(key); v != "" {
						body[key] = v
					}
				}
				if c.IsSet("port") {
					body["port"] = c.Int("port")
				}
				if c.IsSet("https") {
					body["enforceHttps"] = c.Bool("https")
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a proxy",
			ArgsUsage: "<name|id>",
			Action:    rmAction("proxy", "/v2/proxies"),
		},
		{
			Name:      "purge",
			Usage:     "Purge cached responses for a proxy",
			ArgsUsage: "<name|id>",
			Action: func(c *cli.Context) error {
				client, id, err := resolveRef(c, refSpecs["/v2/proxies"], c.Args().First())
				if err != nil {
					return err
				}
				_, err = client.RequestInto("POST", "/v2/proxies/"+id+"/purge", nil, nil)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(map[string]string{"status": "purged"})
				}
				fmt.Println("✓ Proxy cache purged")
				return nil
			},
		},
		{
			Name:      "metrics",
			Usage:     "Get metrics for a proxy",
			ArgsUsage: "<name|id>",
			Flags:     []cli.Flag{logsMetricsFlag, wafMetricsFlag},
			Action:    metricsActionWith("proxy", "/v2/proxies", true),
		},
		{
			Name:      "logs",
			Usage:     "View logs for a proxy",
			ArgsUsage: "<name|id>",
			Flags:     proxyLogFlags,
			Action:    proxyLogsAction(false),
			Subcommands: []*cli.Command{
				{
					Name:      "tail",
					Usage:     "View recent logs for a proxy",
					ArgsUsage: "<name|id>",
					Flags:     proxyLogFlags,
					Action:    proxyLogsAction(true),
				},
			},
		},
	},
}

// proxyLogFlags are the log flags of a proxy and --waf for the logs of its web application firewall.
var proxyLogFlags = append([]cli.Flag{
	&cli.BoolFlag{Name: "waf", Usage: "Show the logs of the proxy's WAF instead of its requests"},
}, logFlags...)

// proxyLogsAction prints the logs of a proxy, or of its WAF with --waf (whose recent-logs
// endpoint does not take offset or limit).
func proxyLogsAction(forceTail bool) cli.ActionFunc {
	return func(c *cli.Context) error {
		opts := logOptions{hasTail: true, forceTail: forceTail}
		if c.Bool("waf") {
			opts.suffix = "/waf"
			opts.tailOmit = []string{"offset", "limit"}
		}
		return resourceLogsAction("proxy", "/v2/proxies", opts)(c)
	}
}

// tidyProxy prepares a proxy for the text output only (JSON is untouched): the
// status is left out, an http proxy has no port to show (it listens on the usual
// web ports), and the port of a tcp or udp proxy is shown as its proxy port.
func tidyProxy(proxy map[string]interface{}) {
	delete(proxy, "status")
	if kind, _ := proxy["type"].(string); kind == "" || kind == "http" {
		delete(proxy, "port")
		return
	}
	if port, ok := proxy["port"]; ok {
		proxy["proxyPort"] = port
		delete(proxy, "port")
	}
}
