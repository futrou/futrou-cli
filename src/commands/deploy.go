package commands

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"futrou-cli/src/apiclient"
	projectconfig "futrou-cli/src/config"
	"futrou-cli/src/deployer"
	"futrou-cli/src/logger"
	"futrou-cli/src/statico"

	"github.com/urfave/cli/v2"
	"golang.org/x/term"
)

var upCommand = &cli.Command{
	Name:  "up",
	Usage: "Deploy or upgrade resources based on futrou.json|yaml config",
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
		&cli.BoolFlag{
			Name:  "skip-install",
			Usage: "Skip the install command; by default it is skipped when its lock files are unchanged, and --skip-install=false runs it anyway",
		},
		&cli.BoolFlag{
			Name:  "skip-build",
			Usage: "Skip the build command and deploy what the last build made (--skip-build=false is the default: it runs)",
		},
		&cli.BoolFlag{
			Name:  "destroy",
			Usage: "Destroy the resources declared in the project configuration",
		},
	},
	Action: func(c *cli.Context) error { return runDeploy(c, false) },
}

// planCommand is `futrou up` that stops after showing the planned changes.
var planCommand = &cli.Command{
	Name:  "plan",
	Usage: "Show the changes deploy would make, without applying them",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "file",
			Aliases: []string{"f"},
			Usage:   "Config file (default: auto-detect futrou.json|yaml, then docker-compose.yml)",
		},
		configNameFlag,
		configNameLegacyFlag,
		&cli.BoolFlag{
			Name:  "skip-install",
			Usage: "Skip the install command; by default it is skipped when its lock files are unchanged, and --skip-install=false runs it anyway",
		},
		&cli.BoolFlag{
			Name:  "skip-build",
			Usage: "Skip the build command (--skip-build=false is the default: it runs)",
		},
		&cli.BoolFlag{
			Name:  "destroy",
			Usage: "Plan the destruction of the resources declared in the project configuration",
		},
		&cli.BoolFlag{
			Name:  "down",
			Usage: "Plan what `futrou down` would delete: every resource and the project",
		},
	},
	Action: func(c *cli.Context) error {
		if c.Bool("down") {
			return runDown(c, true)
		}
		return runDeploy(c, true)
	},
}

// runDeploy deploys; with dryRun (`futrou plan`) it stops after the plan.
func runDeploy(c *cli.Context, dryRun bool) error {
	{
		printCommandBanner(c, map[bool]string{false: "up", true: "plan"}[dryRun])
		cfg, cfgFile, err := projectconfig.LoadProjectConfig(".", c.String("file"), configName(c))
		if err != nil {
			return err
		}
		fmt.Printf("Using config: %s\n", cfgFile)
		// .futrou holds the staged files of uploads; whatever an earlier run left there is cleared.
		if err := statico.ClearWorkDir(cfg.BaseDir()); err != nil {
			return err
		}

		if err := cfg.Validate(); err != nil {
			return err
		}
		// install (once) and build, before anything else happens
		if len(cfg.CommandJobs("install"))+len(cfg.CommandJobs("build")) > 0 {
			printPhase(c, "Build")
		}
		if err := runProjectCommands(c, cfg); err != nil {
			return err
		}

		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		// The deploy refreshes the config it loaded itself; the generic refresh
		// after every change would look for the default config instead.
		client.SetAfterMutation(nil)
		defer cancelOnInterrupt(client)() // Ctrl+C stops the requests, uploads included
		if cfg.Project != "" {
			if err := ensureConfigWorkspace(c, client, cfg); err != nil {
				return err
			}
		}

		deployer.Progress = nil // the terminal or plain progress of the uploads
		if isJSON(c) {
			deployer.Progress = statico.Silent() // the JSON output is the plan, not the progress of an upload
		}
		printPhase(c, "Plan")
		var plan *deployer.Plan
		if err := withLoader(c, "Planning", func() (err error) {
			plan, err = deployer.BuildPlan(client, cfg, c.Bool("destroy"))
			return err
		}); err != nil {
			return err
		}
		if len(plan.Actions) == 0 {
			if !dryRun {
				_ = withLoader(c, "Finalizing", func() error { refreshDeploymentConfig(client, cfg, cfgFile); return nil })
			}
			fmt.Printf("%s✓ No changes. Your Futrou infrastructure is up to date.%s\n", colorGreen, colorReset)
			return nil
		}
		printDeployPlan(plan)
		if dryRun {
			return nil
		}
		if !confirmApply(c, "Apply these changes?") {
			fmt.Println("Cancelled.")
			return nil
		}
		printPhase(c, "Deploy")
		if err := applyWithProgress(c, client, plan); err != nil {
			return err
		}
		// Refresh successful deployments so the file records the API IDs needed
		// to recognize future resource renames as updates.
		_ = withLoader(c, "Finalizing", func() error { refreshDeploymentConfig(client, cfg, cfgFile); return nil })
		if isJSON(c) {
			return printJSON(plan)
		}
		printPhase(c, "Final")
		fmt.Printf("%s✓ Applied %d change(s).%s\n", colorGreen, len(plan.Actions), colorReset)
		printAppliedSummary(plan)
		return nil
	}
}

// refreshDeploymentConfig records the API IDs of the resources that exist in the
// lock file of the config (futrou.yml.lock), so a later rename is recognized as
// an update, like the lock file of Terraform: a deploy makes it, and it holds
// only what exists, so it is deleted when nothing is left. The config file
// itself is not touched, and a config that is code or a Compose file gets a
// lock file like the rest.
func refreshDeploymentConfig(client *apiclient.ApiClient, cfg *projectconfig.Config, path string) {
	if cfg.Project == "" {
		return
	}
	pulled := &projectconfig.Config{Workspace: cfg.Workspace, Project: cfg.Project, Region: cfg.Region}
	err := pulled.Pull(client, "")
	var missing *projectconfig.ProjectNotFoundError
	if errors.As(err, &missing) {
		pulled.Locks = nil // the project is gone, and so is everything in it
	} else if err != nil {
		logger.Warn("deployment succeeded but the lock file was not refreshed: %v", err)
		return
	}
	cfg.Locks = pulled.Locks
	if !projectconfig.HasResourceLocks(pulled.Locks) {
		err = projectconfig.RemoveLockFile(path)
	} else {
		err = projectconfig.WriteLockFile(path, pulled.Locks, projectconfig.LockMeta{Workspace: pulled.Workspace, Project: pulled.Project})
	}
	if err != nil {
		logger.Warn("deployment succeeded but the lock file was not refreshed: %v", err)
	}
}

// confirmApply reports whether the planned changes should be applied: always
// with --yes or in CI (CI=true), otherwise after the user answers y or yes.
func confirmApply(c *cli.Context, prompt string) bool {
	if c.Bool("yes") {
		return true
	}
	if os.Getenv("CI") == "true" {
		fmt.Println("CI detected: applying without confirmation.")
		return true
	}
	return promptConfirm(prompt)
}

// promptConfirm asks the user yes/no and returns true for yes.
func promptConfirm(prompt string) bool {
	fmt.Printf("%s [y/N]: ", prompt)
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))
	return input == "y" || input == "yes"
}

// The colors of the plan and its results: empty when stdout is not a terminal.
var (
	colorGreen  = terminalColor("\033[32m")
	colorRed    = terminalColor("\033[31m")
	colorYellow = terminalColor("\033[34m")
	colorGray   = terminalColor("\033[90m")
	colorReset  = terminalColor("\033[0m")
)

func terminalColor(code string) string {
	if !term.IsTerminal(int(os.Stdout.Fd())) || os.Getenv("NO_COLOR") != "" {
		return ""
	}
	return code
}
