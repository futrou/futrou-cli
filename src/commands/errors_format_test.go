package commands

import (
	"errors"
	"fmt"
	"futrou-cli/src/api"
	"io"
	"os"
	"strings"
	"testing"
)

func TestFormatErrorShowsUsageExampleAndHelpForAMistakeInTheCommand(t *testing.T) {
	got := formatError(serverletSpec.missing(), []string{"serverlet", "show"}, false)
	for _, want := range []string{
		"✗ missing the serverlet to act on: pass its name or ID\n",
		"  Usage:    futrou serverlet show [options] <name|id>...\n",
		"  Example:  futrou serverlet show web\n",
		"  Help:     futrou serverlet show --help\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "FATAL") || strings.Contains(got, "2026") || strings.Contains(got, "[") && strings.Contains(got, "] ") && strings.HasPrefix(got, "[") {
		t.Errorf("no level and no time stamp:\n%s", got)
	}
}

func TestFormatErrorOfOtherFailuresIsJustTheMessage(t *testing.T) {
	got := formatError(errors.New("something went wrong\nsecond line"), []string{"serverlet", "ls"}, false)
	if got != "✗ something went wrong\n  second line\n" {
		t.Errorf("got %q", got)
	}
}

func TestFormatErrorKnowsTheMistakesOfTheParser(t *testing.T) {
	for _, message := range []string{
		"flag provided but not defined: -bogus", "flag needs an argument: -cpu", "serverlet ID required",
		`unknown command "workspace": run 'futrou --help' for the list of commands`, "no fields to update", `"A" is not KEY=VALUE`,
	} {
		if !isUsageError(errors.New(message)) {
			t.Errorf("%q is a mistake in how the command was typed", message)
		}
	}
	for _, message := range []string{"request failed: 500", `no serverlet named "x" found`, "connection refused"} {
		if isUsageError(errors.New(message)) {
			t.Errorf("%q is not a usage mistake", message)
		}
	}
	if !isUsageError(fmt.Errorf("wrapped: %w", usageErr("x"))) {
		t.Error("a wrapped usage error is one")
	}
}

func TestFormatErrorWithoutACommandPointsToTheMainHelp(t *testing.T) {
	got := formatError(usageErr("unknown command %q", "x"), nil, false)
	if !strings.Contains(got, "Help:     futrou --help") || !strings.Contains(got, "Usage:    futrou <command> [options]") {
		t.Errorf("got\n%s", got)
	}
}

func TestFormatErrorIsColoredOnlyOnATerminal(t *testing.T) {
	if got := formatError(errors.New("x"), nil, true); !strings.Contains(got, "\033[31m") {
		t.Errorf("colors: %q", got)
	}
	if got := formatError(errors.New("x"), nil, false); strings.Contains(got, "\033") {
		t.Errorf("no colors: %q", got)
	}
}

func TestEveryExampleKeyHasAUsageLine(t *testing.T) {
	for key := range commandExamples {
		if usageLine(strings.Fields(key)) == "" {
			t.Errorf("no usage line for %q", key)
		}
	}
}

func TestBadOptionsAreShownLikeEveryOtherMistake(t *testing.T) {
	ts := newTestServer(t)
	for args, want := range map[string]string{
		"serverlet ls --bogus":   "unknown option --bogus",
		"serverlet ls -z":        "unknown option -z",
		"serverlet update --cpu": "--cpu needs a value",
	} {
		_, err := runArgs(t, ts, strings.Fields(args)...)
		if err == nil || !strings.Contains(err.Error(), want) || !isUsageError(err) {
			t.Errorf("%q: error = %v, want a usage error saying %q", args, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "Incorrect Usage") {
			t.Errorf("%q: the parser's own wording is gone: %v", args, err)
		}
	}
	got := formatError(usageErr("unknown option --bogus"), []string{"serverlet", "ls"}, false)
	if !strings.Contains(got, "Usage:    futrou serverlet ls [options]\n") || strings.Contains(got, "<command>") {
		t.Errorf("a leaf command has no <command>:\n%s", got)
	}
}

func TestPrintErrorWritesTheFormattedErrorToStderr(t *testing.T) {
	old := lastCommandPath
	lastCommandPath = []string{"serverlet", "show"}
	t.Cleanup(func() { lastCommandPath = old })
	read, write, _ := os.Pipe()
	stderr := os.Stderr
	os.Stderr = write
	printError(serverletSpec.missing())
	write.Close()
	os.Stderr = stderr
	data, _ := io.ReadAll(read)
	if !strings.Contains(string(data), "missing the serverlet") || !strings.Contains(string(data), "futrou serverlet show --help") || strings.Contains(string(data), "FATAL") {
		t.Errorf("stderr = %q", data)
	}
}

func TestUsageForFallsBackToTheHelpName(t *testing.T) {
	if got := usageFor("Futrou CLI nothing here", "<x>", false); !strings.Contains(got, "futrou nothing here [options] <x>") {
		t.Errorf("got %q", got)
	}
	if got := usageFor("Futrou CLI nothing here", "", true); !strings.Contains(got, "<command>") {
		t.Errorf("got %q", got)
	}
}

func TestMissingTargetMessagesAndSpecs(t *testing.T) {
	if err := specFor("workspace", "/v2/workspaces").missing(); !strings.Contains(err.Error(), "pass its ID") {
		t.Errorf("ids only: %v", err)
	}
	if spec := specFor("serverlet", "/v2/serverlets"); !spec.projectScoped || spec.idsOnly {
		t.Errorf("serverlets are addressed by name: %+v", spec)
	}
	if got := commandPath(nil); got != nil {
		t.Errorf("no command, no path: %v", got)
	}
}

// What the API refuses is not a mistake in how the command was typed, whatever words it uses.
func TestAnAPIErrorShowsNoUsage(t *testing.T) {
	got := formatError(fmt.Errorf("create: %w", &api.APIError{Message: "Method and URL are required"}), []string{"up"}, false)
	if strings.Contains(got, "Usage:") {
		t.Errorf("got %q", got)
	}
}
