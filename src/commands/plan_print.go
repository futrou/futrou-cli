package commands

import (
	"fmt"
	"sort"
	"strings"

	"futrou-cli/src/deployer"
)

// planField is a line below a resource of the plan: a field that is set or
// changed, or a note of the action (what a website's files change).
type planField struct{ key, value string }

// printDeployPlan shows what a deploy or a down would change, as aligned
// columns: the kind of the resource and its name on one line, and below it
// its fields, their values starting in one column.
//
//	Create (2)
//	  + project   futrou-www
//	  + statico   futrou-www
//	      include   397 to upload (24.2 MiB), 0 to delete
func printDeployPlan(plan *deployer.Plan) {
	fmt.Println("Pending changes:")
	actions := deployer.SortedActions(plan)
	width := 0
	for _, action := range actions {
		kind, indent := planKind(action)
		if n := len(kind) + indent; n > width {
			width = n
		}
	}
	printPlanSection(plan, "Create", colorGreen, "+", actions, deployer.Create, width)
	printPlanSection(plan, "Update", colorYellow, "~", actions, deployer.Update, width)
	printPlanSection(plan, "Delete", colorRed, "-", actions, deployer.Delete, width)
	fmt.Println()
}

// planKind is how a resource is named in the plan and how far it is indented:
// the records of a DNS zone are shown below the zone.
func planKind(action deployer.Action) (string, int) {
	if action.Resource == "dns record" {
		return "record", 2
	}
	return action.Resource, 0
}

func printPlanSection(plan *deployer.Plan, title, color, marker string, actions []deployer.Action, kind deployer.ActionType, width int) {
	count := 0
	for _, action := range actions {
		if action.Type == kind {
			count++
		}
	}
	if count == 0 {
		return
	}
	fmt.Printf("\n%s%s (%d)%s\n", color, title, count, colorReset)
	printedZones := map[string]bool{}
	for _, action := range actions {
		if action.Type != kind {
			continue
		}
		name := action.Name
		if action.Resource == "dns record" {
			zone, record := name, name
			if parts := strings.SplitN(name, " / ", 2); len(parts) == 2 {
				zone, record = parts[0], parts[1]
			}
			if !printedZones[zone] {
				printedZones[zone] = true
				printPlanLine(color, marker, "dns zone", 0, zone, width)
			}
			name = record
		}
		resource, indent := planKind(action)
		printPlanLine(color, marker, resource, indent, name, width)
		printPlanFields(color, planFields(plan, action), indent)
	}
}

// printPlanLine is the line of a resource: its marker, its kind padded to the
// widest kind of the plan, and its name.
func printPlanLine(color, marker, kind string, indent int, name string, width int) {
	fmt.Printf("  %s%s%s %-*s  %s%s\n", strings.Repeat(" ", indent), color+marker, "", width-indent, kind, name, colorReset)
}

// planFields are the lines below a resource, in the order they are shown:
// the workspace and the project of a new resource, then its other fields or the
// changes of an updated one, sorted by name, then the notes of the action.
func planFields(plan *deployer.Plan, action deployer.Action) []planField {
	var fields []planField
	switch action.Type {
	case deployer.Create:
		// the workspace and the project come first, by name; their IDs are not shown
		if _, ok := action.Payload["workspaceId"]; ok && plan.Workspace != "" {
			fields = append(fields, planField{"workspace", plan.Workspace})
		}
		if _, ok := action.Payload["projectId"]; ok && plan.Project != "" {
			fields = append(fields, planField{"project", plan.Project})
		}
		for _, key := range sortedKeys(action.Payload) {
			if key != "name" && key != "domain" && key != "workspaceId" && key != "projectId" {
				fields = append(fields, planField{key, fmt.Sprint(action.Payload[key])})
			}
		}
	case deployer.Update:
		for _, key := range sortedKeys(action.Changes) {
			fields = append(fields, planField{key, fmt.Sprintf("%v → %v", action.Previous[key], action.Changes[key])})
		}
	default:
		return nil
	}
	for _, line := range action.Details {
		// "include: 397 to upload" is a field of the website, other notes stand alone
		if key, value, ok := strings.Cut(line, ": "); ok && action.Resource == "statico" {
			fields = append(fields, planField{key, value})
		} else {
			fields = append(fields, planField{"", line})
		}
	}
	return fields
}

func printPlanFields(color string, fields []planField, indent int) {
	keyWidth := 0
	for _, f := range fields {
		if len(f.key) > keyWidth {
			keyWidth = len(f.key)
		}
	}
	for _, f := range fields {
		if f.key == "" {
			fmt.Printf("  %s    %s%s%s\n", strings.Repeat(" ", indent), color, f.value, colorReset)
			continue
		}
		fmt.Printf("  %s    %s%-*s  %s%s\n", strings.Repeat(" ", indent), color, keyWidth, f.key, f.value, colorReset)
	}
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// printAppliedSummary lists what was done, in the order it was done, in the
// columns of the plan, below the final message.
//
//	✓ Applied 2 change(s).
//	  + project   futrou-www
//	  + statico   futrou-www
func printAppliedSummary(plan *deployer.Plan) {
	width := 0
	for _, action := range plan.Actions {
		kind, indent := planKind(action)
		if n := len(kind) + indent; n > width {
			width = n
		}
	}
	for _, action := range plan.Actions {
		marker, color := "+", colorGreen
		switch action.Type {
		case deployer.Update:
			marker, color = "~", colorYellow
		case deployer.Delete:
			marker, color = "-", colorRed
		}
		name := action.Name
		if action.Resource == "dns record" {
			if _, record, ok := strings.Cut(name, " / "); ok {
				name = record
			}
		}
		kind, indent := planKind(action)
		printPlanLine(color, marker, kind, indent, name, width)
	}
}
