package commands

import (
	"strings"

	"github.com/urfave/cli/v2"
)

// cronFlags are the settings of a cron, shared by create and update.
func cronFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "schedule", Usage: "Schedule: five cron fields in UTC (e.g. \"*/5 * * * *\")"},
		&cli.StringFlag{Name: "url", Usage: "URL to call"},
		&cli.StringFlag{Name: "method", Usage: "HTTP method (HEAD when not set)"},
		&cli.StringSliceFlag{Name: "header", Usage: "Request header as \"Name: value\" (repeat for more)"},
		&cli.StringFlag{Name: "body", Usage: "Request body"},
		&cli.IntFlag{Name: "timeout", Usage: "Seconds to wait for the answer (1-120, 20 when not set)"},
		&cli.BoolFlag{Name: "enabled", Usage: "Run on schedule (--enabled=false pauses it)"},
	}
}

// cronBody reads the settings given on the command line into a request body.
func cronBody(c *cli.Context) (map[string]interface{}, error) {
	body := map[string]interface{}{}
	for _, key := range []string{"schedule", "url", "body"} {
		if v := c.String(key); v != "" {
			body[key] = v
		}
	}
	if v := strings.ToUpper(strings.TrimSpace(c.String("method"))); v != "" {
		body["method"] = v
	}
	if headers := c.StringSlice("header"); len(headers) > 0 {
		parsed := map[string]string{}
		for _, header := range headers {
			name, value, ok := strings.Cut(header, ":")
			name = strings.TrimSpace(name)
			if !ok || name == "" {
				return nil, usageErr("--header %q must be written as \"Name: value\"", header)
			}
			parsed[name] = strings.TrimSpace(value)
		}
		body["headers"] = parsed
	}
	if c.IsSet("timeout") {
		body["timeout"] = c.Int("timeout")
	}
	if c.IsSet("enabled") {
		body["enabled"] = c.Bool("enabled")
	}
	return body, nil
}

var cronCommand = &cli.Command{
	Name:  "cron",
	Usage: "Manage crons: HTTP calls on a schedule",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List crons (--project: only one project)",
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
				spin := startProgress(c, "Listing crons...")
				defer spin.done()
				var result interface{}
				_, err = client.RequestInto("GET", "/v2/crons"+query, nil, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				withProjectNames(client, query, result)
				spin.done()
				printTable(result, []string{"id", "name", "project", "schedule", "method", "url", "enabled", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a cron by name or ID",
			ArgsUsage: "<name|id>...",
			Action:    showAction("cron", "/v2/crons"),
		},
		{
			Name:      "create",
			Usage:     "Create crons in the default project, or in --project",
			ArgsUsage: "<name>...",
			Flags: append([]cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Cron name (or give one or more as arguments)"},
				&cli.StringFlag{Name: "region", Usage: "Region ID"},
				workspaceFlag,
				projectFlag,
			}, cronFlags()...),
			Action: createAction(specFor("cron", "/v2/crons"), "name", "name", func(c *cli.Context) (map[string]interface{}, error) {
				if c.String("schedule") == "" {
					return nil, usageErr("missing --schedule, for example --schedule \"*/5 * * * *\"")
				}
				if c.String("url") == "" {
					return nil, usageErr("missing --url, the address to call")
				}
				body, err := cronBody(c)
				if err != nil {
					return nil, err
				}
				if v := c.String("region"); v != "" {
					body["regionId"] = v
				}
				if body["method"] == nil {
					body["method"] = "HEAD"
				}
				return body, nil
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a cron",
			ArgsUsage: "<name|id>...",
			Flags: append([]cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
			}, cronFlags()...),
			Action: updateAction(specFor("cron", "/v2/crons"), []string{"name"}, func(c *cli.Context) (map[string]interface{}, error) {
				body, err := cronBody(c)
				if err != nil {
					return nil, err
				}
				if v := c.String("name"); v != "" {
					body["name"] = v
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a cron",
			ArgsUsage: "<name|id>...",
			Action:    rmAction("cron", "/v2/crons"),
		},
		{
			Name:      "pause",
			Usage:     "Pause a cron: it stops running on its schedule",
			ArgsUsage: "<name|id>...",
			Action:    cronEnabledAction(false),
		},
		{
			Name:      "resume",
			Usage:     "Resume a paused cron",
			ArgsUsage: "<name|id>...",
			Action:    cronEnabledAction(true),
		},
		{
			Name:      "metrics",
			Usage:     "Show the runs of a cron: executions, failures, timeouts and duration",
			ArgsUsage: "<name|id>...",
			Flags:     []cli.Flag{logsMetricsFlag},
			Action:    metricsActionWith("cron", "/v2/crons", false),
		},
		{
			Name:      "logs",
			Usage:     "View the logs of a cron: every run, with its status code and duration",
			ArgsUsage: "<name|id>",
			Flags:     logFlags,
			Action:    resourceLogsAction("cron", "/v2/crons", logOptions{hasTail: true, tailOmit: []string{"offset", "limit"}}),
			Subcommands: []*cli.Command{
				{
					Name:      "tail",
					Usage:     "View recent logs for a cron",
					ArgsUsage: "<name|id>",
					Flags:     logFlags,
					Action:    resourceLogsAction("cron", "/v2/crons", logOptions{hasTail: true, forceTail: true, tailOmit: []string{"offset", "limit"}}),
				},
			},
		},
	},
}

// cronEnabledAction pauses or resumes every cron named: it sets `enabled`.
func cronEnabledAction(enabled bool) cli.ActionFunc {
	done := "paused"
	if enabled {
		done = "resumed"
	}
	return updateActionSaying(done, specFor("cron", "/v2/crons"), nil, func(c *cli.Context) (map[string]interface{}, error) {
		return map[string]interface{}{"enabled": enabled}, nil
	})
}
