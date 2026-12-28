package commands

import (
	"fmt"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/utils"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/urfave/cli/v2"
)

var serverletCommand = &cli.Command{
	Name:  "serverlet",
	Usage: "Manage serverlets",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List serverlets (--project: only one project)",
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
				spin := startProgress(c, "Listing serverlets...")
				defer spin.done()
				var result interface{}
				_, err = client.RequestInto("GET", "/v2/serverlets"+query, nil, &result)
				if err != nil {
					return err
				}
				rows, _ := result.([]interface{})
				withInstanceStatus(client, rows)
				if isJSON(c) {
					return printJSON(result)
				}
				withProjectNames(client, query, result)
				withServerletLinks(client, query, rows)
				spin.done()
				printTable(result, []string{"id", "name", "project", "image", "status", "cpu", "ram", "minMaxInstances", "mountList", "networkList", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a serverlet by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("serverlet", "/v2/serverlets"),
		},
		{
			Name:      "create",
			Usage:     "Create serverlets in the default project, or in --project",
			ArgsUsage: "<name>...",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Serverlet name (or give one or more as arguments)"},
				&cli.StringFlag{Name: "image", Usage: "Container image", DefaultText: "set by Cloud"},
				&cli.StringFlag{Name: "cpu", Usage: "CPU cores of every instance (0.5)", DefaultText: "set by Cloud"},
				&cli.StringFlag{Name: "ram", Usage: "Memory of every instance (512M, 2G)", DefaultText: "set by Cloud"},
				workspaceFlag,
				projectFlag,
			},
			Action: createAction(specFor("serverlet", "/v2/serverlets"), "name", "name", func(c *cli.Context) (map[string]interface{}, error) {
				fields, err := sizingFields(c)
				if err != nil {
					return nil, err
				}
				if image := c.String("image"); image != "" {
					fields["image"] = image // without one Cloud picks its default image
				}
				return fields, nil
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a serverlet",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
				&cli.StringFlag{Name: "image", Usage: "New image"},
				&cli.StringFlag{Name: "cpu", Usage: "New CPU cores (0.5)"},
				&cli.StringFlag{Name: "ram", Usage: "New memory (512M, 2G)"},
			},
			Action: updateAction(specFor("serverlet", "/v2/serverlets"), []string{"name"}, func(c *cli.Context) (map[string]interface{}, error) {
				body, err := sizingFields(c)
				if err != nil {
					return nil, err
				}
				if v := c.String("name"); v != "" {
					body["name"] = v
				}
				if v := c.String("image"); v != "" {
					body["image"] = v
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a serverlet",
			ArgsUsage: "<name|id>",
			Action:    rmAction("serverlet", "/v2/serverlets"),
		},
		{
			Name:      "start",
			Usage:     "Start a serverlet: wake it from hibernation, or start it fresh",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("start"),
		},
		{
			Name:      "stop",
			Usage:     "Stop a serverlet",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("stop"),
		},
		{
			Name:      "restart",
			Usage:     "Restart a serverlet",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("restart"),
		},
		{
			Name:      "hibernate",
			Usage:     "Hibernate a serverlet: it sleeps with its memory until a request or a start",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("sleep"),
		},
		{
			// "start" wakes too; this one also waits until the serverlet runs.
			Name:      "wake",
			Hidden:    true,
			Usage:     "Wake a sleeping serverlet",
			ArgsUsage: "<name|id>",
			Action:    serverletAction("wake"),
		},
		{
			Name:      "logs",
			Usage:     "View serverlet logs",
			ArgsUsage: "<name|id>",
			Flags:     logFlags,
			Action:    resourceLogsAction("serverlet", "/v2/serverlets", logOptions{}),
		},
		{
			Name:      "metrics",
			Usage:     "Show serverlet metrics",
			ArgsUsage: "<name|id>",
			Flags:     []cli.Flag{logsMetricsFlag},
			Action:    metricsActionWith("serverlet", "/v2/serverlets", false),
		},
		{
			Name:  "instance",
			Usage: "Manage serverlet instances",
			Subcommands: []*cli.Command{
				{
					Name:      "ls",
					Usage:     "List serverlet instances",
					ArgsUsage: "<name|id>",
					Action:    serverletInstancesAction,
				},
				{
					Name:      "start",
					Hidden:    true,
					Usage:     "Start a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    noInstanceAction("start"),
				},
				{
					Name:      "stop",
					Hidden:    true,
					Usage:     "Stop a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    noInstanceAction("stop"),
				},
				{
					Name:      "restart",
					Usage:     "Restart a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    serverletInstanceAction("restart"),
				},
				{
					Name:      "logs",
					Usage:     "View logs of a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Flags:     logFlags,
					Action: func(c *cli.Context) error {
						ref, instanceID := c.Args().Get(0), c.Args().Get(1)
						if ref == "" || instanceID == "" {
							return usageErr("give the serverlet (name or ID) and the instance ID")
						}
						client, err := requireAuth(c)
						if err != nil {
							return err
						}
						id, err := resolveOne(c, client, serverletSpec, ref)
						if err != nil {
							return err
						}
						return streamLogs(c, client, "/v2/serverlets/"+id+"/instances/"+instanceID, logOptions{})
					},
				},
				{
					Name:      "metrics",
					Usage:     "Show metrics of a serverlet instance",
					ArgsUsage: "<name|id> <instance-id>",
					Action:    serverletInstanceGet("/metrics"),
				},
			},
			// "instance <id>" keeps working as a shorthand for "instance ls <id>".
			ArgsUsage: "<name|id>",
			Action:    serverletInstancesAction,
		},
		serverletEnvCommand,
		shellCommand,
		execCommand,
	},
}

func serverletAction(action string) cli.ActionFunc {
	return resourceAction(serverletSpec, "/v2/serverlets", action)
}

// actionDone is what a finished action is called.
var actionDone = map[string]string{"start": "started", "stop": "stopped", "restart": "restarted", "sleep": "hibernated", "wake": "woken"}

// resourceAction POSTs <collection>/<id>/<action> for the resource named by the first argument.
func resourceAction(spec refSpec, collection, action string) cli.ActionFunc {
	return func(c *cli.Context) error {
		ref := c.Args().First()
		if ref == "" {
			return spec.missing()
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, spec, ref)
		if err != nil {
			return err
		}
		_, err = client.RequestInto("POST", collection+"/"+id+"/"+action, nil, nil)
		if err != nil {
			return err
		}
		if isJSON(c) {
			return printJSON(map[string]string{"status": action})
		}
		fmt.Printf("✓ %s %s\n", upperFirst(spec.label), actionDone[action])
		return nil
	}
}

var serverletInstancesAction = func(c *cli.Context) error {
	ref := c.Args().First()
	if ref == "" {
		return serverletSpec.missing()
	}
	client, err := requireAuth(c)
	if err != nil {
		return err
	}
	id, err := resolveOne(c, client, serverletSpec, ref)
	if err != nil {
		return err
	}
	var result interface{}
	_, err = client.RequestInto("GET", "/v2/serverlets/"+id+"/instances", nil, &result)
	if err != nil {
		return err
	}
	if isJSON(c) {
		return printJSON(result)
	}
	printTable(result, []string{"id", "number", "state", "readyAt", "createdAt"})
	return nil
}

// serverletInstanceGet prints the JSON response of
// GET /v2/serverlets/<id>/instances/<instance-id><suffix>.
func serverletInstanceGet(suffix string) cli.ActionFunc {
	return func(c *cli.Context) error {
		ref, instanceID := c.Args().Get(0), c.Args().Get(1)
		if ref == "" || instanceID == "" {
			return usageErr("give the serverlet (name or ID) and the instance ID")
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverletSpec, ref)
		if err != nil {
			return err
		}
		var result interface{}
		if _, err := client.RequestInto("GET", "/v2/serverlets/"+id+"/instances/"+instanceID+suffix, nil, &result); err != nil {
			return err
		}
		if isJSON(c) {
			return printJSON(result)
		}
		printDetails(result)
		return nil
	}
}

// noInstanceAction explains why one instance cannot be started or stopped.
func noInstanceAction(action string) cli.ActionFunc {
	return func(c *cli.Context) error {
		return usageErr("instances are managed by Cloud and cannot be %s one by one: use \"futrou serverlet %s <name|id>\"", actionDone[action], action)
	}
}

// serverletInstanceAction POSTs /v2/serverlets/<id>/instances/<instance-id>/<action>.
func serverletInstanceAction(action string) cli.ActionFunc {
	return func(c *cli.Context) error {
		ref, instanceID := c.Args().Get(0), c.Args().Get(1)
		if ref == "" || instanceID == "" {
			return usageErr("give the serverlet (name or ID) and the instance ID")
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		id, err := resolveOne(c, client, serverletSpec, ref)
		if err != nil {
			return err
		}
		_, err = client.RequestInto("POST", "/v2/serverlets/"+id+"/instances/"+instanceID+"/"+action, nil, nil)
		if err != nil {
			return err
		}
		if isJSON(c) {
			return printJSON(map[string]string{"status": action})
		}
		fmt.Printf("✓ Instance %s\n", actionDone[action])
		return nil
	}
}

// instanceStatusRequests is how many serverlets are asked for their instances at once.
const instanceStatusRequests = 8

// withInstanceStatus sets the status of every serverlet from its instances: Cloud leaves it "pending" for good.
// A serverlet whose instances cannot be read has no status.
func withInstanceStatus(client *apiclient.ApiClient, rows []interface{}) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, instanceStatusRequests)
	for _, row := range rows {
		serverlet, ok := row.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := serverlet["id"].(string)
		delete(serverlet, "status")
		if id == "" {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			var instances []struct {
				State string `json:"state"`
			}
			if _, err := client.RequestInto("GET", "/v2/serverlets/"+url.PathEscape(id)+"/instances", nil, &instances); err != nil {
				return
			}
			states := make([]string, len(instances))
			for i, instance := range instances {
				states[i] = instance.State
			}
			serverlet["status"] = serverletStatus(states)
		}()
	}
	wg.Wait()
}

// serverletStatus is what a serverlet with instances in these states is doing: it runs as soon as one instance does,
// and without any it is stopped.
func serverletStatus(states []string) string {
	has := func(state string) bool { return slices.Contains(states, state) }
	switch {
	case len(states) == 0:
		return "stopped"
	case has("running"):
		return "running"
	case has("stopping") && (has("pending") || has("pulling") || has("creating") || has("starting")):
		return "restarting"
	case has("starting"):
		return "starting"
	case has("pulling"):
		return "pulling"
	case has("creating"), has("pending"):
		return "creating"
	case has("stopping"):
		return "stopping"
	case has("hibernated"):
		return "hibernated"
	}
	return states[0]
}

// sizingFields reads the --cpu and --ram flags that are set as request fields: CPU cores and memory in MB.
func sizingFields(c *cli.Context) (map[string]interface{}, error) {
	fields := map[string]interface{}{}
	if c.IsSet("cpu") {
		cpu, err := utils.ParseCPU(c.String("cpu"))
		if err != nil {
			return nil, fmt.Errorf("--cpu: %w", err)
		}
		fields["cpu"] = cpu
	}
	if c.IsSet("ram") {
		ram, err := utils.ParseMemoryMB(c.String("ram"))
		if err != nil {
			return nil, fmt.Errorf("--ram: %w", err)
		}
		fields["ram"] = ram
	}
	return fields, nil
}

// withServerletLinks prepares the rows of a serverlet listing for the text output
// only (JSON is untouched): the smallest and largest number of instances are one
// value, "1/3"; the mounts are "storage:/path" and the networks are names, each
// comma separated. The API gives IDs, so the names of the storages and networks are
// looked up (only when a serverlet has any); an ID that has no name stays as it is.
func withServerletLinks(client *apiclient.ApiClient, query string, rows []interface{}) {
	var storages, networks map[string]string
	names := func(path string) map[string]string {
		var items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		found := map[string]string{}
		if _, err := client.RequestInto("GET", path+query, nil, &items); err == nil {
			for _, item := range items {
				found[item.ID] = item.Name
			}
		}
		return found
	}
	for _, row := range rows {
		serverlet, ok := row.(map[string]interface{})
		if !ok {
			continue
		}
		low, lowOK := serverlet["minInstances"].(float64)
		high, highOK := serverlet["maxInstances"].(float64)
		if lowOK && highOK {
			serverlet["minMaxInstances"] = fmt.Sprintf("%g/%g", low, high)
		}
		if mounts, _ := serverlet["mounts"].(map[string]interface{}); len(mounts) > 0 {
			if storages == nil {
				storages = names("/v2/storages")
			}
			var parts []string
			for id, path := range mounts {
				name := storages[id]
				if name == "" {
					name = id
				}
				parts = append(parts, fmt.Sprintf("%s:%v", name, path))
			}
			sort.Strings(parts)
			serverlet["mountList"] = strings.Join(parts, ", ")
		}
		if list, _ := serverlet["networks"].([]interface{}); len(list) > 0 {
			if networks == nil {
				networks = names("/v2/networks")
			}
			var parts []string
			for _, entry := range list {
				id := fmt.Sprint(entry)
				if name := networks[id]; name != "" {
					id = name
				}
				parts = append(parts, id)
			}
			sort.Strings(parts)
			serverlet["networkList"] = strings.Join(parts, ", ")
		}
	}
}
