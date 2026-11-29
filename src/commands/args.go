package commands

import (
	"slices"
	"strings"

	"github.com/urfave/cli/v2"
)

// runApp runs app with args (os.Args form), accepting flags before and after
// the values of a command.
func runApp(app *cli.App, args []string) error {
	return app.Run(reorderArgs(app, args))
}

// reorderArgs moves the flags of every command in front of its values, because
// the parser stops reading flags at the first value: `serverlet update <id>
// --cpu 1` becomes `serverlet update --cpu 1 <id>`. Everything after "--", and
// the command run by exec, is left as written. args is not modified.
func reorderArgs(app *cli.App, args []string) []string {
	// shell completion looks at the arguments exactly as typed
	if len(args) < 2 || args[len(args)-1] == "--generate-bash-completion" {
		return args
	}
	out := []string{args[0]}
	var command *cli.Command // nil at the root
	known, subcommands := app.Flags, app.Commands
	var flags, values []string // of the current command
	terminated := false

	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case arg == "--":
			if passesThrough(command) && len(values) > 0 {
				values = append(values, rest[i:]...)
			} else {
				terminated = true
				values = append(values, rest[i+1:]...)
			}
			i = len(rest)
		case len(arg) > 1 && strings.HasPrefix(arg, "-"):
			flags = append(flags, arg)
			if takesValue(known, arg) {
				if i+1 == len(rest) {
					// it has to stay last, or the parser would take a value for it
					return append(out, flags...)
				}
				i++
				flags = append(flags, rest[i])
			}
		default:
			if len(values) == 0 {
				if next := commandNamed(subcommands, arg); next != nil {
					out = append(append(out, flags...), arg)
					flags = nil
					command, known, subcommands = next, next.Flags, next.Subcommands
					continue
				}
				if command == nil {
					return args // an unknown command: leave it to the parser to report
				}
			}
			// the second value of exec starts the command to run, with its own flags
			if passesThrough(command) && len(values) == 1 {
				values = append(values, rest[i:]...)
				i = len(rest)
				continue
			}
			values = append(values, arg)
		}
	}

	out = append(out, flags...)
	if terminated {
		out = append(out, "--")
	}
	return append(out, values...)
}

// passesThrough reports whether the values of command end with another command
// line ("<id> -- <command>"), whose flags are not ours.
func passesThrough(command *cli.Command) bool {
	return command != nil && strings.Contains(command.ArgsUsage, "-- <command>")
}

func commandNamed(commands []*cli.Command, name string) *cli.Command {
	for _, command := range commands {
		if command.HasName(name) {
			return command
		}
	}
	return nil
}

// takesValue reports whether the flag written as arg reads the next argument as
// its value.
func takesValue(flags []cli.Flag, arg string) bool {
	name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	if hasValue {
		return false
	}
	for _, flag := range flags {
		if slices.Contains(flag.Names(), name) {
			documented, ok := flag.(cli.DocGenerationFlag)
			return ok && documented.TakesValue()
		}
	}
	return false
}
