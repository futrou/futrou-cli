package commands

import (
	"strings"

	"futrou-cli/src/constants"
)

// commandExamples are the example command lines the help of a command ends with,
// keyed by its path without "futrou" ("serverlet env set"). Every visible command
// has some (a test checks it), so a person or an agent reading `--help` can work
// with the command without any other documentation.
var commandExamples = map[string][]string{
	"deploy":        {"futrou deploy --dry-run", "futrou deploy --yes", "futrou up -p staging"},
	"down":          {"futrou down --dry-run", "futrou down --yes"},
	"login":         {"futrou login", "futrou login --workspace acme"},
	"logout":        {"futrou logout"},
	"whoami":        {"futrou whoami", "futrou whoami --log-format json"},
	"limits":        {"futrou limits", "futrou limits -w acme", "futrou limits --log-format json"},
	"switch":        {"futrou switch", "futrou switch acme"},
	"config":        {"futrou config", "futrou config pull", "futrou config schema"},
	"config init":   {"futrou config init", "futrou config init -f futrou.yaml"},
	"config pull":   {"futrou config pull", "futrou config pull --project demo"},
	"config schema": {"futrou config schema"},
	"init":          {"futrou init config", "futrou init mcp", "futrou init skills"},
	"init mcp":      {"futrou init mcp"},
	"init skills":   {"futrou init skills"},
	"init config":   {"futrou init config", "futrou init config -f futrou.yaml"},

	"project":        {"futrou project ls", "futrou project create demo"},
	"project ls":     {"futrou project ls", "futrou project ls --workspace acme"},
	"project show":   {"futrou project show demo"},
	"project create": {"futrou project create demo", "futrou project create demo --workspace acme"},
	"project update": {"futrou project update demo --name demo-2"},
	"project rm":     {"futrou project rm demo"},

	"server":         {"futrou server ls", "futrou server shell <id>"},
	"server shell":   {"futrou server shell <id>", "futrou server shell <id> --detached", "futrou server shell --attach <shell-id>"},
	"server exec":    {"futrou server exec <id> -- uname -a"},
	"server ls":      {"futrou server ls", "futrou server ls --workspace acme"},
	"server show":    {"futrou server show <id>"},
	"server create":  {"futrou server create --name node-1 --region europe"},
	"server update":  {"futrou server update <id> --name node-2"},
	"server rm":      {"futrou server rm <id>"},
	"server metrics": {"futrou server metrics <id>"},
	"server logs":    {"futrou server logs <id>", "futrou server logs <id> --live"},

	"serverlet":                  {"futrou serverlet ls", "futrou serverlet create web", "futrou serverlet env set web PORT=8080"},
	"serverlet ls":               {"futrou serverlet ls", "futrou serverlet ls -p demo", "futrou serverlet ls -w acme"},
	"serverlet show":             {"futrou serverlet show web"},
	"serverlet create":           {"futrou serverlet create web", "futrou serverlet create 1 2 3 --cpu 0.5", "futrou serverlet create web --image nginx:latest --cpu 0.5 --ram 512M", "futrou serverlet create web -p demo"},
	"serverlet update":           {"futrou serverlet update web api --cpu 1", "futrou serverlet update web --image nginx:1.27", "futrou serverlet update web --cpu 1 --ram 1G"},
	"serverlet rm":               {"futrou serverlet rm web", "futrou serverlet rm 1 2 -p demo"},
	"serverlet start":            {"futrou serverlet start web"},
	"serverlet stop":             {"futrou serverlet stop web"},
	"serverlet restart":          {"futrou serverlet restart web"},
	"serverlet wake":             {"futrou serverlet wake web"},
	"serverlet logs":             {"futrou serverlet logs web", "futrou serverlet logs web --live"},
	"serverlet metrics":          {"futrou serverlet metrics web"},
	"serverlet instance":         {"futrou serverlet instance ls web"},
	"serverlet instance ls":      {"futrou serverlet instance ls web"},
	"serverlet instance start":   {"futrou serverlet instance start web <instance-id>"},
	"serverlet instance stop":    {"futrou serverlet instance stop web <instance-id>"},
	"serverlet instance restart": {"futrou serverlet instance restart web <instance-id>"},
	"serverlet instance logs":    {"futrou serverlet instance logs web <instance-id>"},
	"serverlet instance metrics": {"futrou serverlet instance metrics web <instance-id>"},
	"serverlet env":              {"futrou serverlet env ls web", "futrou serverlet env set web PORT=8080", "futrou serverlet env set web --secret API_KEY=abc123"},
	"serverlet env ls":           {"futrou serverlet env ls web", "futrou serverlet env ls web --log-format json"},
	"serverlet env set":          {"futrou serverlet env set web PORT=8080 NODE_ENV=production", "futrou serverlet env set web --secret DATABASE_URL=postgres://user:pass@db/app"},
	"serverlet env rm":           {"futrou serverlet env rm web PORT", "futrou serverlet env rm web PORT NODE_ENV"},
	"serverlet env replace":      {"futrou serverlet env replace web PORT=8080 --secret API_KEY=abc123", "futrou serverlet env replace web"},
	"serverlet shell":            {"futrou serverlet shell web", "futrou serverlet shell web --instance <instance-id>", "futrou serverlet shell web --detached", "futrou serverlet shell --attach <shell-id>"},
	"serverlet exec":             {"futrou serverlet exec web -- ls -la", "futrou serverlet exec web --instance <instance-id> -- cat /etc/os-release"},

	"network":         {"futrou network ls", "futrou network create backend"},
	"network ls":      {"futrou network ls", "futrou network ls --project demo"},
	"network show":    {"futrou network show <id>"},
	"network create":  {"futrou network create backend", "futrou network create backend --project demo"},
	"network update":  {"futrou network update <id> --name backend-2"},
	"network rm":      {"futrou network rm <id>"},
	"network devices": {"futrou network devices <id>"},
	"network metrics": {"futrou network metrics <id>"},

	"proxy":           {"futrou proxy ls", "futrou proxy create --domain www.example.com --target web"},
	"proxy ls":        {"futrou proxy ls", "futrou proxy ls --project demo"},
	"proxy show":      {"futrou proxy show <id>"},
	"proxy create":    {"futrou proxy create www.example.com api.example.com --target web --https", "futrou proxy create tcp.example.com --target db:5432 --type tcp --port 5432"},
	"proxy update":    {"futrou proxy update <id> --target web:8080"},
	"proxy rm":        {"futrou proxy rm <id>"},
	"proxy purge":     {"futrou proxy purge <id>"},
	"proxy metrics":   {"futrou proxy metrics <id>"},
	"proxy logs":      {"futrou proxy logs <id>", "futrou proxy logs <id> --search error --limit 50"},
	"proxy logs tail": {"futrou proxy logs tail <id>"},

	"dns":               {"futrou dns ls", "futrou dns create example.com"},
	"dns ls":            {"futrou dns ls", "futrou dns ls --project demo"},
	"dns show":          {"futrou dns show <id>"},
	"dns create":        {"futrou dns create example.com"},
	"dns update":        {"futrou dns update <id> --name example.org"},
	"dns rm":            {"futrou dns rm <id>"},
	"dns metrics":       {"futrou dns metrics <id>"},
	"dns logs":          {"futrou dns logs <id>", "futrou dns logs <id> --search error"},
	"dns logs tail":     {"futrou dns logs tail <id>"},
	"dns record":        {"futrou dns record ls <zone-id>"},
	"dns record ls":     {"futrou dns record ls <zone-id>"},
	"dns record show":   {"futrou dns record show <zone-id> <record-id>"},
	"dns record create": {"futrou dns record create <zone-id> --name www --type A --value 203.0.113.10"},
	"dns record update": {"futrou dns record update <zone-id> <record-id> --value 203.0.113.11"},
	"dns record rm":     {"futrou dns record rm <zone-id> <record-id>"},

	"storage":               {"futrou storage ls", "futrou storage create data --size 10"},
	"storage ls":            {"futrou storage ls", "futrou storage ls --project demo"},
	"storage show":          {"futrou storage show <id>"},
	"storage create":        {"futrou storage create 1 2 --size 1GB", "futrou storage create --name data --size 10", "futrou storage create data -p demo"},
	"storage update":        {"futrou storage update 1 2 --size 512M"},
	"storage rm":            {"futrou storage rm 1 2"},
	"storage instance":      {"futrou storage instance ls <id>"},
	"storage instance ls":   {"futrou storage instance ls <id>"},
	"storage metrics":       {"futrou storage metrics <id>"},
	"storage logs":          {"futrou storage logs <id>"},
	"storage file":          {"futrou storage file ls <id> /", "futrou storage file upload <id> ./local.txt /remote.txt"},
	"storage file ls":       {"futrou storage file ls <id> /", "futrou storage file ls <id> /data"},
	"storage file info":     {"futrou storage file info <id> /data/file.txt"},
	"storage file download": {"futrou storage file download <id> /data/file.txt ./file.txt"},
	"storage file upload":   {"futrou storage file upload <id> ./local.txt /data/file.txt"},
	"storage file mkdir":    {"futrou storage file mkdir <id> /data/new"},
	"storage file move":     {"futrou storage file move <id> /data/a.txt /data/b.txt"},
	"storage file rm":       {"futrou storage file rm <id> /data/file.txt"},
	"storage sync":          {"futrou storage sync <id> ./local-dir /data"},

	"statico":                  {"futrou statico ls", "futrou statico deploy --include ./dist:./ docs"},
	"statico ls":               {"futrou statico ls", "futrou statico ls --project demo"},
	"statico show":             {"futrou statico show docs"},
	"statico rm":               {"futrou statico rm docs"},
	"statico deploy":           {"futrou statico deploy --include ./dist:./ docs", "futrou statico deploy --dry-run --include . docs"},
	"statico version":          {"futrou statico version ls docs"},
	"statico version ls":       {"futrou statico version ls docs"},
	"statico version activate": {"futrou statico version activate docs <version>"},
	"statico download":         {"futrou statico download docs ./site"},

	"logs":    {"futrou logs web", "futrou logs web --live", "futrou logs web --search error --limit 100", "futrou logs --type proxy --ls"},
	"upgrade": {"futrou upgrade"},
	"schema":  {"futrou schema"},
	"version": {"futrou version"},
	"license": {"futrou license"},
}

// examplesFor is the "Examples:" section of the help of the command with this
// help name ("Futrou CLI serverlet env set"), or "" when it has none.
func examplesFor(helpName string) string {
	path := strings.TrimSpace(strings.TrimPrefix(helpName, constants.Name))
	lines := commandExamples[path]
	if len(lines) == 0 {
		return ""
	}
	return "\n\nExamples:\n   " + strings.Join(lines, "\n   ") + "\n"
}

// usageFor is the "Usage:" line of the command help: the command, its options
// and its arguments.
func usageFor(helpName, argsUsage string, hasSubcommands bool) string {
	if line := usageLine(strings.Fields(strings.TrimSpace(strings.TrimPrefix(helpName, constants.Name)))); line != "" {
		return "\nUsage:\n   " + line + "\n"
	}
	line := "futrou " + strings.TrimSpace(strings.TrimPrefix(helpName, constants.Name))
	switch {
	case hasSubcommands:
		line += " <command> [options]"
	default:
		line += " [options]"
		if argsUsage != "" {
			line += " " + argsUsage
		}
	}
	return "\nUsage:\n   " + line + "\n"
}
