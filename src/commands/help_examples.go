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
	"up":            {"futrou up", "futrou up --yes", "futrou up -p staging"},
	"down":          {"futrou down --yes"},
	"plan":          {"futrou plan", "futrou plan -p staging", "futrou plan --down"},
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

	"server":         {"futrou server ls", "futrou server shell node-1"},
	"server shell":   {"futrou server shell node-1", "futrou server shell node-1 --detached", "futrou server shell --attach <shell-id>"},
	"server exec":    {"futrou server exec node-1 -- uname -a"},
	"server ls":      {"futrou server ls", "futrou server ls --workspace acme"},
	"server show":    {"futrou server show node-1"},
	"server create":  {"futrou server create --name node-1 --region europe"},
	"server update":  {"futrou server update node-1 --name node-2"},
	"server rm":      {"futrou server rm node-1"},
	"server metrics": {"futrou server metrics node-1"},
	"server logs":    {"futrou server logs node-1", "futrou server logs node-1 --live"},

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
	"network show":    {"futrou network show backend"},
	"network create":  {"futrou network create backend", "futrou network create backend --project demo"},
	"network update":  {"futrou network update backend --name backend-2"},
	"network rm":      {"futrou network rm backend"},
	"network devices": {"futrou network devices backend"},
	"network metrics": {"futrou network metrics backend"},

	"cron":            {"futrou cron ls", "futrou cron create ping --schedule \"*/5 * * * *\" --url https://example.com/health"},
	"cron ls":         {"futrou cron ls", "futrou cron ls --project demo"},
	"cron show":       {"futrou cron show ping"},
	"cron create":     {"futrou cron create ping --schedule \"*/5 * * * *\" --url https://example.com/health", "futrou cron create report --schedule \"0 6 * * 1\" --method POST --url https://example.com/report --header \"Authorization: Bearer $TOKEN\" --body '{\"week\":true}' --timeout 60"},
	"cron update":     {"futrou cron update ping --schedule \"*/10 * * * *\"", "futrou cron update ping report --timeout 90"},
	"cron rm":         {"futrou cron rm ping"},
	"cron pause":      {"futrou cron pause ping"},
	"cron resume":     {"futrou cron resume ping"},
	"cron metrics":    {"futrou cron metrics ping"},
	"cron logs":       {"futrou cron logs ping", "futrou cron logs ping --search 500 --limit 50"},
	"cron logs tail":  {"futrou cron logs tail ping"},
	"proxy":           {"futrou proxy ls", "futrou proxy create --domain www.example.com --target web"},
	"proxy ls":        {"futrou proxy ls", "futrou proxy ls --project demo"},
	"proxy show":      {"futrou proxy show www.example.com"},
	"proxy create":    {"futrou proxy create www.example.com api.example.com --target web --https", "futrou proxy create tcp.example.com --target db:5432 --type tcp --port 5432"},
	"proxy update":    {"futrou proxy update www.example.com --target web:8080"},
	"proxy rm":        {"futrou proxy rm www.example.com"},
	"proxy purge":     {"futrou proxy purge www.example.com"},
	"proxy metrics":   {"futrou proxy metrics www.example.com"},
	"proxy logs":      {"futrou proxy logs www.example.com", "futrou proxy logs www.example.com --search error --limit 50"},
	"proxy logs tail": {"futrou proxy logs tail www.example.com"},

	"dns":               {"futrou dns ls", "futrou dns create example.com"},
	"dns ls":            {"futrou dns ls", "futrou dns ls --project demo"},
	"dns show":          {"futrou dns show example.com"},
	"dns create":        {"futrou dns create example.com"},
	"dns update":        {"futrou dns update example.com --name example.org"},
	"dns rm":            {"futrou dns rm example.com"},
	"dns metrics":       {"futrou dns metrics example.com"},
	"dns logs":          {"futrou dns logs example.com", "futrou dns logs example.com --search error"},
	"dns logs tail":     {"futrou dns logs tail example.com"},
	"dns record":        {"futrou dns record ls example.com"},
	"dns record ls":     {"futrou dns record ls example.com"},
	"dns record show":   {"futrou dns record show example.com <record-id>"},
	"dns record create": {"futrou dns record create example.com --name www --type A --value 203.0.113.10"},
	"dns record update": {"futrou dns record update example.com <record-id> --value 203.0.113.11"},
	"dns record rm":     {"futrou dns record rm example.com <record-id>"},

	"storage":               {"futrou storage ls", "futrou storage create data --size 10"},
	"storage ls":            {"futrou storage ls", "futrou storage ls --project demo"},
	"storage show":          {"futrou storage show data"},
	"storage create":        {"futrou storage create 1 2 --size 1GB", "futrou storage create --name data --size 10", "futrou storage create data -p demo"},
	"storage update":        {"futrou storage update 1 2 --size 512M"},
	"storage rm":            {"futrou storage rm 1 2"},
	"storage instance":      {"futrou storage instance ls data"},
	"storage instance ls":   {"futrou storage instance ls data"},
	"storage metrics":       {"futrou storage metrics data"},
	"storage logs":          {"futrou storage logs data"},
	"storage file":          {"futrou storage file ls data /", "futrou storage file upload data ./local.txt /remote.txt"},
	"storage file ls":       {"futrou storage file ls data /", "futrou storage file ls data /data"},
	"storage file info":     {"futrou storage file info data /data/file.txt"},
	"storage file download": {"futrou storage file download data /data/file.txt ./file.txt"},
	"storage file upload":   {"futrou storage file upload data ./local.txt /data/file.txt"},
	"storage file mkdir":    {"futrou storage file mkdir data /data/new"},
	"storage file move":     {"futrou storage file move data /data/a.txt /data/b.txt"},
	"storage file rm":       {"futrou storage file rm data /data/file.txt"},
	"storage sync":          {"futrou storage sync data /data ./local-dir"},
	"storage upload":        {"futrou storage upload data /data ./local-dir", "futrou storage upload data"},
	"storage download":      {"futrou storage download data /data ./local-dir", "futrou storage download data"},

	"statico":                  {"futrou statico ls", "futrou statico upload --include ./dist:./ docs"},
	"statico ls":               {"futrou statico ls", "futrou statico ls --project demo"},
	"statico show":             {"futrou statico show docs"},
	"statico rm":               {"futrou statico rm docs"},
	"statico upload":           {"futrou statico upload --include ./dist:./ docs", "futrou statico upload --include ./dist --exclude '*.map' docs"},
	"statico version":          {"futrou statico version ls docs"},
	"statico version ls":       {"futrou statico version ls docs"},
	"statico version activate": {"futrou statico version activate docs <version>"},
	"statico version rm":       {"futrou statico version rm docs --version <version>"},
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
