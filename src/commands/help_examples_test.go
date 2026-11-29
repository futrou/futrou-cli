package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/urfave/cli/v2"
)

func helpOf(t *testing.T, path ...string) string {
	t.Helper()
	var buf bytes.Buffer
	app := newApp()
	app.Writer = &buf
	if err := app.Run(append(append([]string{"futrou"}, path...), "--help")); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestEveryVisibleCommandHasExamples(t *testing.T) {
	known := map[string]bool{}
	for _, path := range visibleCommandPaths("futrou", buildApp().Commands) {
		if path == "futrou" {
			continue
		}
		key := strings.TrimPrefix(path, "futrou ")
		known[key] = true
		if len(commandExamples[key]) == 0 {
			t.Errorf("`%s` has no examples in help_examples.go", path)
		}
	}
	for key := range commandExamples {
		if !known[key] {
			t.Errorf("examples for `%s`, which is not a visible command", key)
		}
	}
}

func TestExamplesUseRealCommandsOfTheirOwnBranch(t *testing.T) {
	for key, lines := range commandExamples {
		for _, line := range lines {
			fields := strings.Fields(line)
			if len(fields) < 2 || fields[0] != "futrou" {
				t.Errorf("%q: an example starts with futrou", line)
				continue
			}
			// the command words must lead to a command, and the example belongs to the command or one below it
			commands, words := buildApp().Commands, []string{}
			for _, word := range fields[1:] {
				var next *cli.Command
				for _, c := range commands {
					if !c.Hidden && c.HasName(word) {
						next = c
					}
				}
				if next == nil {
					break
				}
				words, commands = append(words, next.Name), next.Subcommands
			}
			path := strings.Join(words, " ")
			if path == "" || (path != key && !strings.HasPrefix(path, key+" ") && !(strings.HasPrefix(key, path+" ") || key == path)) {
				t.Errorf("example %q is not about `%s` (it runs `%s`)", line, key, path)
			}
		}
	}
}

func TestHelpShowsUsageAndEndsWithExamples(t *testing.T) {
	out := helpOf(t, "serverlet", "env", "set")
	for _, want := range []string{"Usage:\n   futrou serverlet env set [options] <name|id> <KEY=VALUE>...", "\n\nExamples:\n   futrou serverlet env set web PORT=8080"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q:\n%s", want, out)
		}
	}
	trimmed := strings.TrimRight(out, "\n")
	last := trimmed[strings.LastIndex(trimmed, "\n\n"):]
	if !strings.HasPrefix(last, "\n\nExamples:") {
		t.Errorf("the examples must be the last section:\n%s", out)
	}
	if strings.Index(out, "Options:") > strings.Index(out, "Examples:") {
		t.Errorf("examples come after the options:\n%s", out)
	}
}

func TestGroupHelpListsItsCommandsAndExamples(t *testing.T) {
	out := helpOf(t, "serverlet")
	for _, want := range []string{"Usage:\n   futrou serverlet <command> [options]", "Commands:", "Examples:\n   futrou serverlet ls"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q:\n%s", want, out)
		}
	}
}

func TestExamplesAreRenderedForEveryCommand(t *testing.T) {
	for _, path := range visibleCommandPaths("futrou", buildApp().Commands) {
		if path == "futrou" || strings.Contains(path, "help") {
			continue
		}
		words := strings.Fields(path)[1:]
		out := helpOf(t, words...)
		if !strings.Contains(out, "Examples:\n   futrou ") {
			t.Errorf("`%s --help` shows no examples:\n%s", path, out)
		}
	}
}

// Every flag an example uses exists on the command it runs (or is a global one).
func TestExampleFlagsExist(t *testing.T) {
	for _, lines := range commandExamples {
		for _, line := range lines {
			fields := strings.Fields(line)
			commands := buildApp().Commands
			var command *cli.Command
			for _, word := range fields[1:] {
				var next *cli.Command
				for _, c := range commands {
					if !c.Hidden && c.HasName(word) {
						next = c
					}
				}
				if next == nil {
					break
				}
				command, commands = next, next.Subcommands
			}
			for _, field := range fields {
				if field == "--" {
					break
				}
				if !strings.HasPrefix(field, "-") {
					continue
				}
				name := strings.TrimLeft(strings.SplitN(field, "=", 2)[0], "-")
				found := false
				for _, flag := range command.Flags {
					for _, n := range flag.Names() {
						found = found || n == name
					}
				}
				if !found {
					t.Errorf("example %q uses --%s, which `%s` does not have", line, name, command.Name)
				}
			}
		}
	}
}
