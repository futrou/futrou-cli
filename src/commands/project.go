package commands

import (
	"fmt"

	"github.com/urfave/cli/v2"
)

var projectCommand = &cli.Command{
	Name:  "project",
	Usage: "Manage projects",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List projects",
			Flags: []cli.Flag{workspaceFlag},
			Action: func(c *cli.Context) error {
				query, err := workspaceQuery(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				var result interface{}
				_, err = client.RequestInto("GET", "/v2/projects"+query, nil, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				printTable(result, []string{"id", "name", "displayName", "workspaceId", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a project by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("project", "/v2/projects"),
		},
		{
			Name:  "create",
			Usage: "Create a project",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Required: true, Usage: "Project name (slug)"},
				&cli.StringFlag{Name: "display-name", Usage: "Display name"},
				workspaceFlag,
			},
			Action: func(c *cli.Context) error {
				workspaceID, err := givenWorkspaceID(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				body := map[string]interface{}{"name": c.String("name")}
				setScope(body, workspaceID, "")
				if v := c.String("display-name"); v != "" {
					body["displayName"] = v
				}
				var result interface{}
				_, err = client.RequestInto("POST", "/v2/projects", body, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				fmt.Printf("✓ Project created: %s\n", createdName(result, "name", c.String("name")))
				return nil
			},
		},
		{
			Name:      "update",
			Usage:     "Update a project",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Project name"},
				&cli.StringFlag{Name: "display-name", Usage: "Display name"},
			},
			Action: func(c *cli.Context) error {
				ref := c.Args().First()
				if ref == "" {
					return refSpecs["/v2/projects"].missing()
				}
				body := map[string]interface{}{}
				if v := c.String("name"); v != "" {
					body["name"] = v
				}
				if v := c.String("display-name"); v != "" {
					body["displayName"] = v
				}
				if len(body) == 0 {
					return fmt.Errorf("no fields to update")
				}
				client, id, err := resolveRef(c, refSpecs["/v2/projects"], ref)
				if err != nil {
					return err
				}
				var result interface{}
				_, err = client.RequestInto("PATCH", "/v2/projects/"+id, body, &result)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				fmt.Println("✓ Project updated")
				return nil
			},
		},
		{
			Name:      "rm",
			Usage:     "Delete a project",
			ArgsUsage: "<name|id>",
			Action:    rmAction("project", "/v2/projects"),
		},
	},
}
