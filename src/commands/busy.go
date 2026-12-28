package commands

import (
	"strings"
	"sync"

	"futrou-cli/src/apiclient"
	"futrou-cli/src/constants"
	"futrou-cli/src/logger"

	"github.com/urfave/cli/v2"
)

// Every command that waits for the API on a terminal shows what it is doing, such
// as "Listing serverlets..." or "Fetching limits...", with a spinner. The client
// does it for the command (installBusyHook), so a new command gets it without
// any code of its own; commands that know more (the name of what they delete, the
// number of the resource of several) start their own spinner, and the client's stays away.

// noSpinnerWords are commands that stream, ask or print as they go, where a spinner
// would be in the way.
var noSpinnerWords = map[string]bool{
	"logs": true, "tail": true, "shell": true, "exec": true, "deploy": true, "up": true, "down": true, "plan": true, "dev": true,
	"upload": true, "download": true, "sync": true, "login": true, "logout": true, "upgrade": true,
	"init": true, "license": true, "switch": true, "whoami": true, "help": true,
}

// verbMessages are what a command is doing, by its last word.
var verbMessages = map[string]string{
	"ls": "Listing", "list": "Listing", "show": "Loading", "get": "Loading", "inspect": "Loading", "info": "Loading",
	"create": "Creating", "add": "Adding", "update": "Updating", "set": "Updating", "replace": "Replacing",
	"rm": "Deleting", "delete": "Deleting", "remove": "Deleting", "mkdir": "Creating", "move": "Moving",
	"start": "Starting", "stop": "Stopping", "restart": "Restarting", "wake": "Waking", "hibernate": "Hibernating",
	"metrics": "Loading metrics of", "purge": "Purging", "activate": "Activating", "pull": "Pulling",
}

// nounMessages are what a command works on, by the word before the verb.
var nounMessages = map[string]string{
	"server": "server", "serverlet": "serverlet", "proxy": "proxy", "storage": "storage", "network": "network",
	"dns": "DNS zone", "project": "project", "statico": "statico website", "record": "DNS record",
	"file": "file", "instance": "instance", "env": "variable", "version": "version", "user": "user",
	"contact": "contact", "device": "device", "devices": "device",
}

// busyMessage is what the command at path is doing, or false when it shows no spinner.
func busyMessage(path []string) (string, bool) {
	if len(path) == 0 {
		return "", false
	}
	for _, word := range path {
		if noSpinnerWords[word] {
			return "", false
		}
	}
	if len(path) == 1 {
		switch path[0] {
		case "limits":
			return "Fetching limits...", true
		case "config":
			return "Loading the configuration...", true
		}
	}
	last := path[len(path)-1]
	verb, ok := verbMessages[last]
	if !ok {
		return "Working...", true
	}
	noun := ""
	if len(path) >= 2 {
		noun = nounMessages[path[len(path)-2]]
	}
	if noun == "" {
		return verb + "...", true
	}
	if verb == "Listing" {
		noun = pluralOf(noun)
	}
	return verb + " " + noun + "...", true
}

func pluralOf(noun string) string {
	if strings.HasSuffix(noun, "y") {
		return strings.TrimSuffix(noun, "y") + "ies"
	}
	return noun + "s"
}

// commandPath is the words that name the running command ("serverlet env set").
func commandPath(c *cli.Context) []string {
	if c == nil || c.Command == nil {
		return nil
	}
	words := strings.Fields(strings.TrimSpace(strings.TrimPrefix(c.Command.HelpName, constants.Name)))
	if len(words) == 0 {
		return []string{c.Command.Name}
	}
	return words
}

// installBusyHook makes the client show the spinner of the command while a request
// is running. A spinner the command started itself takes its place, and nothing
// is shown outside an interactive terminal or in JSON mode.
func installBusyHook(c *cli.Context, client *apiclient.ApiClient) {
	if !loaderEnabled(c) {
		return
	}
	message, ok := busyMessage(commandPath(c))
	if !ok {
		return
	}
	var mu sync.Mutex
	pending, shown, announced := 0, false, false
	client.SetBusyHook(func() func() {
		mu.Lock()
		pending++
		// without colors there is no animation, the message is a line of text: say it once
		if pending == 1 && explicitProgress.Load() == 0 && (logger.UseColors() || !announced) {
			logger.StartLoader(message)
			shown, announced = true, true
		}
		mu.Unlock()
		return func() {
			mu.Lock()
			defer mu.Unlock()
			pending--
			if pending == 0 && shown {
				logger.StopLoader()
				shown = false
			}
		}
	})
}
