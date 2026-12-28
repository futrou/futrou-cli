package commands

import (
	"errors"
	"fmt"
	"futrou-cli/src/api"
	"os"
	"regexp"
	"strings"

	"futrou-cli/src/logger"

	"github.com/urfave/cli/v2"
)

// usageError is a mistake in how a command was typed: something missing or wrong
// in what the person gave. It is shown with how to use the command, an example and
// where to find the help, so the way out is on the screen.
type usageError struct{ message string }

func (e *usageError) Error() string { return e.message }

// usageErr is a usageError with a formatted message.
func usageErr(format string, args ...interface{}) error {
	return &usageError{message: fmt.Sprintf(format, args...)}
}

// usageProblem matches the messages of mistakes in how a command was typed that do
// not use usageErr: the ones of the command line parser, and "x required".
var usageProblem = regexp.MustCompile(`(?i)(\brequired\b|flag provided but not defined|flag needs an argument|invalid value|no fields to update|unknown command|is not KEY=VALUE|is not a valid variable name|give at least one|takes one|given twice|is given (both|twice)|an empty .* name)`)

// isUsageError reports whether err is a mistake in how the command was typed.
func isUsageError(err error) bool {
	var refused *api.APIError
	if errors.As(err, &refused) {
		return false
	}
	var usage *usageError
	return errors.As(err, &usage) || usageProblem.MatchString(err.Error())
}

// lastCommandPath is the command that was running when an error happened, set when
// a command starts (see applyGlobalFlagShorthands).
var lastCommandPath []string

// rememberCommand records the command that is about to run.
func rememberCommand(c *cli.Context) {
	if c == nil || c.Command == nil || c.App == nil || c.Command.Name == "" || c.Command.Name == c.App.Name {
		return
	}
	lastCommandPath = commandPath(c)
}

// formatError is how an error is shown on a terminal: no time stamp, the message,
// and for a mistake in how the command was typed also how to use it, an example,
// and how to display its help.
func formatError(err error, path []string, colors bool) string {
	mark, reset := "✗", ""
	if colors {
		mark, reset = "\033[31m✗\033[0m", ""
	}
	_ = reset
	lines := strings.Split(strings.TrimSpace(err.Error()), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", mark, lines[0])
	for _, line := range lines[1:] {
		fmt.Fprintf(&b, "  %s\n", strings.TrimRight(line, " "))
	}
	if !isUsageError(err) {
		return b.String()
	}
	command := "futrou"
	if len(path) > 0 {
		command += " " + strings.Join(path, " ")
	}
	b.WriteString("\n")
	if usage := usageLine(path); usage != "" {
		fmt.Fprintf(&b, "  Usage:    %s\n", usage)
	}
	if examples := commandExamples[strings.Join(path, " ")]; len(examples) > 0 {
		fmt.Fprintf(&b, "  Example:  %s\n", examples[0])
	}
	fmt.Fprintf(&b, "  Help:     %s --help\n", command)
	return b.String()
}

// usageLine is "futrou serverlet show [options] <name|id>..." for a command path.
func usageLine(path []string) string {
	if len(path) == 0 {
		return "futrou <command> [options]"
	}
	commands := buildApp().Commands
	var found *cli.Command
	for _, word := range path {
		found = nil
		for _, command := range commands {
			if command.HasName(word) {
				found = command
				break
			}
		}
		if found == nil {
			return ""
		}
		commands = found.Subcommands
	}
	line := "futrou " + strings.Join(path, " ")
	if len(found.Subcommands) > 0 {
		return line + " <command> [options]"
	}
	line += " [options]"
	if found.ArgsUsage != "" {
		line += " " + found.ArgsUsage
	}
	return line
}

// printError writes the error of a command to the error output.
func printError(err error) {
	fmt.Fprint(os.Stderr, formatError(explainAuthError(err), lastCommandPath, logger.UseColors()))
}

// onUsageError turns the error of the command line parser (an option that does not
// exist, one that lacks its value) into a usage error, shown in the same format as
// every other mistake instead of the parser's own message and a page of help.
func onUsageError(c *cli.Context, err error, isSubcommand bool) error {
	message := err.Error()
	switch {
	case strings.HasPrefix(message, "flag provided but not defined: "):
		message = "unknown option " + dashed(strings.TrimPrefix(message, "flag provided but not defined: "))
	case strings.HasPrefix(message, "flag needs an argument: "):
		message = dashed(strings.TrimPrefix(message, "flag needs an argument: ")) + " needs a value"
	case strings.HasPrefix(message, "invalid value "):
		message = "invalid value: " + strings.TrimPrefix(message, "invalid value ")
	}
	rememberCommand(c)
	return &usageError{message: message}
}

// dashed writes an option as "--name": the parser reports it with one dash.
func dashed(option string) string {
	option = strings.TrimLeft(option, "-")
	if len(option) == 1 {
		return "-" + option
	}
	return "--" + option
}
