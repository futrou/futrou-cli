package commands

import (
	"regexp"
	"strings"
	"testing"

	"futrou-cli/src/deployer"
)

var ansi = regexp.MustCompile(`\033\[[0-9;]*m`)

func TestPlanIsAlignedInColumns(t *testing.T) {
	plan := &deployer.Plan{Workspace: "acme", Project: "futrou-www", Actions: []deployer.Action{
		{Type: deployer.Create, Resource: "project", Name: "futrou-www", Payload: map[string]interface{}{"name": "futrou-www", "workspaceId": "ws-1"}},
		{Type: deployer.Create, Resource: "statico", Name: "futrou-www", Payload: map[string]interface{}{"name": "futrou-www", "workspaceId": "ws-1", "projectId": "p-1", "regionId": "reg-1"}, Details: []string{"include: 397 files to upload (24.2 MiB), 0 files to delete", "redirects: 2"}},
		{Type: deployer.Update, Resource: "serverlet", Name: "web", Changes: map[string]interface{}{"image": "nginx:2", "cpu": 1}, Previous: map[string]interface{}{"image": "nginx:1", "cpu": 0.5}},
		{Type: deployer.Update, Resource: "dns record", Name: "example.com / www A", Changes: map[string]interface{}{"value": "2"}, Previous: map[string]interface{}{"value": "1"}},
		{Type: deployer.Delete, Resource: "network", Name: "old"},
	}}
	out := ansi.ReplaceAllString(captureStdout(t, func() { printDeployPlan(plan) }), "")
	want := `Pending changes:

Create (2)
  + project    futrou-www
      workspace  acme
  + statico    futrou-www
      workspace  acme
      project    futrou-www
      regionId   reg-1
      include    397 files to upload (24.2 MiB), 0 files to delete
      redirects  2

Update (2)
  ~ dns zone   example.com
    ~ record   www A
        value  1 → 2
  ~ serverlet  web
      cpu    0.5 → 1
      image  nginx:1 → nginx:2

Delete (1)
  - network    old

`
	if strings.TrimRight(out, " \n") != strings.TrimRight(want, " \n") {
		t.Fatalf("plan =\n%s\nwant\n%s", out, want)
	}
}
