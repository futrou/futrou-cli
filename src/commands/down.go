package commands

import (
	"errors"
	"fmt"

	projectconfig "futrou-cli/src/config"
	"futrou-cli/src/deployer"
	"futrou-cli/src/logger"

	"github.com/urfave/cli/v2"
)

var downCommand = &cli.Command{
	Name:  "down",
	Usage: "Deprovision every resource in the project and delete the project",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "file",
			Aliases: []string{"f"},
			Usage:   "Config file (default: auto-detect futrou.json|yaml, then docker-compose.yml)",
		},
		configNameFlag,
		configNameLegacyFlag,
		&cli.BoolFlag{
			Name:    "yes",
			Aliases: []string{"y"},
			Usage:   "Auto-approve without prompting",
		},
	},
	Action: func(c *cli.Context) error { return runDown(c, false) },
}

// runDown deletes the project; with dryRun (`futrou plan --down`) it only shows
// what would be deleted.
func runDown(c *cli.Context, dryRun bool) error {
	{
		printCommandBanner(c, map[bool]string{false: "down", true: "plan"}[dryRun])
		cfg, cfgFile, err := projectconfig.LoadProjectConfig(".", c.String("file"), configName(c))
		if err != nil {
			return err
		}
		fmt.Printf("Using config: %s\n", cfgFile)
		if cfg.Project == "" {
			return fmt.Errorf("%s does not name a project; set \"project\" to tear it down", cfgFile)
		}
		if err := cfg.Validate(); err != nil {
			return err
		}

		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		// The project is going away, so there is no local config to keep in sync.
		client.SetAfterMutation(nil)
		if err := ensureConfigWorkspace(c, client, cfg); err != nil {
			return err
		}

		printPhase(c, "Plan")
		var plan *deployer.Plan
		if err := withLoader(c, "Planning", func() (err error) {
			plan, err = deployer.BuildTeardownPlan(client, cfg)
			return err
		}); err != nil {
			var missing *projectconfig.ProjectNotFoundError
			if !errors.As(err, &missing) {
				return err
			}
			// a project that is not there is already deleted: nothing to do
			if !dryRun {
				_ = projectconfig.RemoveLockFile(cfgFile) // it can only describe what exists
			}
			if isJSON(c) {
				return printJSON(&deployer.Plan{})
			}
			fmt.Printf("%s✓ Nothing to do. The project %q doesn't exist, so there is nothing to delete.%s\n%sHINT: Did you mean to run `futrou up`?%s\n", colorGreen, cfg.Project, colorReset, colorGray, colorReset)
			return nil
		}
		printDeployPlan(plan)
		if dryRun {
			return nil
		}
		if !confirmApply(c, fmt.Sprintf("Are you sure you want to delete the project %q and everything in it?", cfg.Project)) {
			fmt.Println("Cancelled.")
			return nil
		}
		printPhase(c, "Destroy")
		if err := applyWithProgress(c, client, plan); err != nil {
			return err
		}
		// nothing exists any more, so there is nothing to lock
		if err := projectconfig.RemoveLockFile(cfgFile); err != nil {
			logger.Warn("the project was deleted but the lock file was not: %v", err)
		}
		if isJSON(c) {
			return printJSON(plan)
		}
		printPhase(c, "Final")
		fmt.Printf("%s✓ Deleted %d resource(s) and project %q.%s\n", colorGreen, len(plan.Actions)-1, cfg.Project, colorReset)
		printAppliedSummary(plan)
		return nil
	}
}
