package commands

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"

	projectconfig "futrou-cli/src/config"
	"futrou-cli/src/utils"

	"github.com/urfave/cli/v2"
)

// projectRunCommand makes `futrou dev` and `futrou start`: they run the
// commands of that name from the config, in the folder of the config file,
// after the install commands (once per device) as before a deploy. The command
// of the project and those of the services with their own run together, each
// line of output starting with the name of its service, until all end,
// one fails or Ctrl+C. They get the env and secrets of the project and of the service.
func projectRunCommand(kind, usage string) *cli.Command {
	return &cli.Command{
		Name:   kind,
		Usage:  usage,
		Hidden: true, // they work, but are not listed in the help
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
		},
		Action: func(c *cli.Context) error {
			printCommandBanner(c, kind)
			cfg, _, err := projectconfig.LoadProjectConfig(".", c.String("file"), configName(c))
			if err != nil {
				return err
			}
			if err := cfg.Validate(); err != nil {
				return err
			}
			jobs := cfg.CommandJobs(kind)
			if len(jobs) == 0 {
				return fmt.Errorf("the config has no commands.%s to run", kind)
			}
			if err := installProject(c, cfg); err != nil {
				return err
			}
			return runTogether(cfg.BaseDir(), jobs)
		},
	}
}

var devCommand = projectRunCommand("dev", "Run commands.dev of the config (of the project and of its services), for development")
var startCommand = projectRunCommand("start", "Run commands.start of the config (of the project and of its services)")

// runTogether runs the jobs at the same time. One job runs as it is, with the
// terminal as its input; several get a prefix with their name on every line.
// One that fails stops the others; one that ends well leaves them running.
func runTogether(dir string, jobs []projectconfig.CommandJob) error {
	if len(jobs) == 1 {
		fmt.Fprintf(commandStdout, "Running%s: %s\n", jobLabel(jobs[0]), jobs[0].Command)
		if err := runJob(context.Background(), dir, jobs[0], nil, commandStdout, commandStderr); err != nil {
			// wrapped: the exit error of the command alone would make the CLI exit with its code at once
			return fmt.Errorf("command %q failed: %w", jobs[0].Command, err)
		}
		return nil
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	var outMu sync.Mutex
	for _, job := range jobs {
		label := job.Name
		if label == "" {
			label = "project"
		}
		fmt.Fprintf(commandStdout, "Running [%s]: %s\n", label, job.Command)
		out := &prefixWriter{w: commandStdout, prefix: "[" + label + "] ", mu: &outMu}
		errOut := &prefixWriter{w: commandStderr, prefix: "[" + label + "] ", mu: &outMu}
		wg.Add(1)
		go func(job projectconfig.CommandJob) {
			defer wg.Done()
			err := runJob(ctx, dir, job, bytes.NewReader(nil), out, errOut)
			out.flush()
			errOut.flush()
			mu.Lock()
			defer mu.Unlock()
			if err != nil && first == nil && ctx.Err() == nil {
				first = fmt.Errorf("%s command %q failed: %w", label, job.Command, err)
				stop()
			}
		}(job)
	}
	wg.Wait()
	return first
}

func runJob(ctx context.Context, dir string, job projectconfig.CommandJob, stdin io.Reader, stdout, stderr io.Writer) error {
	if stdin == nil {
		return utils.RunShellEnv(ctx, dir, job.Command, job.Env, stdinOrNil(), stdout, stderr)
	}
	return utils.RunShellEnv(ctx, dir, job.Command, job.Env, stdin, stdout, stderr)
}

// prefixWriter starts every line it writes with prefix, and writes whole lines
// at a time so that the lines of jobs running together do not mix.
type prefixWriter struct {
	w      io.Writer
	prefix string
	mu     *sync.Mutex
	buf    []byte
}

func (p *prefixWriter) Write(data []byte) (int, error) {
	p.buf = append(p.buf, data...)
	for {
		i := bytes.IndexByte(p.buf, '\n')
		if i < 0 {
			return len(data), nil
		}
		p.mu.Lock()
		fmt.Fprintf(p.w, "%s%s\n", p.prefix, p.buf[:i])
		p.mu.Unlock()
		p.buf = p.buf[i+1:]
	}
}

// flush writes the last line, which had no newline.
func (p *prefixWriter) flush() {
	if len(p.buf) > 0 {
		p.mu.Lock()
		fmt.Fprintf(p.w, "%s%s\n", p.prefix, p.buf)
		p.mu.Unlock()
		p.buf = nil
	}
}
