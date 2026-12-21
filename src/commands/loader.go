package commands

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/deployer"

	"github.com/urfave/cli/v2"
)

// loaderWriter stops the spinner at the first thing a command writes, so that
// the output of a build is not drawn over the spinner line.
type loaderWriter struct {
	w    io.Writer
	stop func()
	once sync.Once
}

func (l *loaderWriter) Write(p []byte) (int, error) {
	l.once.Do(l.stop)
	return l.w.Write(p)
}

// withLoader runs fn while the spinner shows running ("Planning…") on a terminal.
func withLoader(c *cli.Context, running string, fn func() error) error {
	stop := startLoader(c, running+"…")
	defer stop()
	return fn()
}

// applyReporter shows what is being applied: a spinner while an action runs
// ("Creating statico futrou-www…"), replaced by what was done ("✓ Created
// statico futrou-www") when its API call is made.
type applyReporter struct {
	c    *cli.Context
	stop func()
}

func newApplyReporter(c *cli.Context) *applyReporter {
	return &applyReporter{c: c, stop: func() {}}
}

// verbs are how an action is told while it runs, and when it is done.
var verbs = map[deployer.ActionType][2]string{
	deployer.Create: {"Creating", "Created"},
	deployer.Update: {"Updating", "Updated"},
	deployer.Delete: {"Deleting", "Deleted"},
}

func actionLabel(action deployer.Action) string {
	name := action.Name
	if action.Resource == "dns record" {
		name = strings.Replace(name, " / ", " ", 1)
	}
	return action.Resource + " " + name
}

func (r *applyReporter) Start(action deployer.Action) {
	r.stop()
	r.stop = startLoader(r.c, verbs[action.Type][0]+" "+actionLabel(action)+"…")
}

func (r *applyReporter) Done(action deployer.Action) {
	r.stop()
	if !isJSON(r.c) {
		fmt.Printf("%s✓ %s %s%s\n", colorGreen, verbs[action.Type][1], actionLabel(action), colorReset)
	}
}

// Finish removes a spinner that is still running (an action that failed).
func (r *applyReporter) Finish() { r.stop() }

// applyWithProgress applies the plan and reports what is being done.
func applyWithProgress(c *cli.Context, client *apiclient.ApiClient, plan *deployer.Plan) error {
	reporter := newApplyReporter(c)
	deployer.Report = reporter
	defer func() {
		deployer.Report = nil
		reporter.Finish()
	}()
	return deployer.Apply(client, plan)
}
