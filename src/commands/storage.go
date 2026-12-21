package commands

import (
	"github.com/urfave/cli/v2"
)

var storageCommand = &cli.Command{
	Name:  "storage",
	Usage: "Manage persistent storage",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List storages (--project: only one project)",
			Flags: []cli.Flag{
				workspaceFlag,
				projectFlag,
			},
			Action: func(c *cli.Context) error {
				query, err := listQuery(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				spin := startProgress(c, "Listing storages...")
				defer spin.done()
				var result []interface{}
				if _, err := client.RequestInto("GET", "/v2/storages"+query, nil, &result); err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				withProjectNames(client, query, result)
				withStorageUsage(client, result)
				spin.done()
				printTable(result, []string{"id", "name", "project", "size", "usage", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a storage by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("storage", "/v2/storages"),
		},
		{
			Name:  "create",
			Usage: "Create storages in the default project, or in --project",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Storage name (or give one or more as arguments)"},
				&cli.StringFlag{Name: "size", Usage: "Size (10, 512M, 1G)", DefaultText: "set by Cloud"},
				workspaceFlag,
				projectFlag,
			},
			Action: createAction(specFor("storage", "/v2/storages"), "name", "name", func(c *cli.Context) (map[string]interface{}, error) {
				return storageSizeField(c)
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a storage",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
				&cli.StringFlag{Name: "size", Usage: "New size (10, 512M, 1G)"},
			},
			Action: updateAction(specFor("storage", "/v2/storages"), []string{"name"}, func(c *cli.Context) (map[string]interface{}, error) {
				body, err := storageSizeField(c)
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
			Usage:     "Delete a storage",
			ArgsUsage: "<name|id>",
			Action:    rmAction("storage", "/v2/storages"),
		},
		{
			Name:  "instance",
			Usage: "Manage storage instances",
			Subcommands: []*cli.Command{
				{
					Name:      "ls",
					Usage:     "List storage instances",
					ArgsUsage: "<name|id>",
					Action:    storageInstancesAction,
				},
			},
			// "instance <id>" keeps working as a shorthand for "instance ls <id>".
			ArgsUsage: "<name|id>",
			Action:    storageInstancesAction,
		},
		{
			Name:      "metrics",
			Usage:     "Get storage metrics",
			ArgsUsage: "<name|id>",
			Action:    metricsAction("storage", "/v2/storages"),
		},
		{
			Name:      "logs",
			Usage:     "View storage logs",
			ArgsUsage: "<name|id>",
			Flags:     logFlags,
			Action:    resourceLogsAction("storage", "/v2/storages", logOptions{hasTail: true, tailOmit: []string{"offset", "limit"}}),
		},
		storageFilesCommand,
		storageSyncCommand,
		storageUploadCommand,
		storageDownloadCommand,
	},
}

var storageInstancesAction = func(c *cli.Context) error {
	id := c.Args().First()
	client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
	if err != nil {
		return err
	}
	var result interface{}
	_, err = client.RequestInto("GET", "/v2/storages/"+id+"/instances", nil, &result)
	if err != nil {
		return err
	}
	if isJSON(c) {
		return printJSON(result)
	}
	printTable(result, []string{"id", "status", "createdAt"})
	return nil
}
