package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	projectconfig "futrou-cli/src/config"
	"futrou-cli/src/utils"

	"github.com/urfave/cli/v2"
)

// Where the output of installCommand and buildCommand goes; tests replace them.
var (
	commandStdout io.Writer = os.Stdout
	commandStderr io.Writer = os.Stderr
)

// runProjectCommands runs what the config asks for before a deploy does
// anything: the install commands once per device (again when they change),
// then the build commands every time, all in the folder of the config file, as
// child processes whose output is streamed as it is written. The command of the
// project runs once, then those of the serverlets and websites that have their
// own (see Config.CommandJobs). A failing command stops the deploy. With
// --log-format json the output goes to stderr, so stdout stays JSON.
func runProjectCommands(c *cli.Context, cfg *projectconfig.Config) error {
	if cfg == nil {
		return nil
	}
	if err := installProject(c, cfg); err != nil {
		return err
	}
	out := commandStdout
	if isJSON(c) {
		out = commandStderr
	}
	for _, job := range cfg.CommandJobs("build") {
		if c.Bool("skip-build") {
			fmt.Fprintf(out, "Skipping build%s (--skip-build)\n", jobLabel(job))
			continue
		}
		if err := runStep(c, out, "Building", "Build", job, cfg.BaseDir()); err != nil {
			return fmt.Errorf("build command %q failed: %w", job.Command, err)
		}
	}
	return nil
}

// jobLabel is " [name]" for the command of a service, "" for that of the project.
func jobLabel(job projectconfig.CommandJob) string {
	if job.Name == "" {
		return ""
	}
	return " [" + job.Name + "]"
}

// installProject runs the install commands, each once per device and project
// folder (again when it changes or failed), unless --skip-install is given.
func installProject(c *cli.Context, cfg *projectconfig.Config) error {
	dir := cfg.BaseDir()
	out := commandStdout
	if isJSON(c) {
		out = commandStderr
	}
	for _, job := range cfg.CommandJobs("install") {
		// remembered under the command and the dependency files, so a change of
		// either (a new package-lock.json, say) installs again
		key := utils.InstallKey(dir, job.Command)
		// --skip-install skips it, --skip-install=false runs it even when nothing changed
		forced := c.IsSet("skip-install") && !c.Bool("skip-install")
		switch {
		case c.Bool("skip-install"):
			fmt.Fprintf(out, "Skipping install%s (--skip-install)\n", jobLabel(job))
		case !forced && utils.CommandDone(dir, key) && !utils.DependenciesMissing(dir):
			fmt.Fprintf(out, "Skipping install%s (lock files unchanged): %s\n", jobLabel(job), job.Command)
		default:
			if err := runStep(c, out, "Installing", "Install", job, dir); err != nil {
				return fmt.Errorf("install command %q failed: %w", job.Command, err)
			}
			utils.MarkCommandDone(dir, key)
		}
	}
	return nil
}

// stdinOrNil is the terminal's input for a command that runs alone.
func stdinOrNil() io.Reader { return os.Stdin }

// runStep runs the install or build command of a job. On a terminal a spinner
// ("Building: npm run build…") shows until the command writes something or ends;
// otherwise "Building: ..." is printed first, as a log. It ends with what
// happened and how long it took: "✓ Build finished in 4.2s", or
// "✗ Build failed in 3.1s" when the command failed.
func runStep(c *cli.Context, out io.Writer, running, name string, job projectconfig.CommandJob, dir string) error {
	announce := fmt.Sprintf("%s%s: %s", running, jobLabel(job), job.Command)
	stop := func() {}
	if loaderEnabled(c) {
		stop = startLoader(c, announce+"…")
	} else {
		fmt.Fprintln(out, announce)
	}
	defer stop()
	started := time.Now()
	err := utils.RunShellEnv(context.Background(), dir, job.Command, job.Env, os.Stdin, &loaderWriter{w: out, stop: stop}, &loaderWriter{w: commandStderr, stop: stop})
	stop()
	took := utils.HumanDuration(time.Since(started))
	if err != nil {
		fmt.Fprintf(out, "%s✗ %s%s failed in %s%s\n", colorRed, name, jobLabel(job), took, colorReset)
		return err
	}
	fmt.Fprintf(out, "%s✓ %s%s finished in %s%s\n", colorGreen, name, jobLabel(job), took, colorReset)
	return nil
}
