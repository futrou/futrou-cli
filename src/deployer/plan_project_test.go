package deployer

import (
	"testing"

	"futrou-cli/src/config"
)

func TestPlanProjectCreatesAProjectThatDoesNotExist(t *testing.T) {
	f := projectFake(t)
	plan, err := BuildPlan(f.client(), &config.Config{Workspace: "acme", Project: "fresh", Networks: []config.NetworkConfig{{Name: "backend"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := actionKinds(plan); len(got) != 2 || got[0] != "create project fresh" || got[1] != "create network backend" {
		t.Fatalf("the project is created before what goes in it: %v", got)
	}
	if plan.Actions[0].Payload["workspaceId"] != "ws-1" || plan.Actions[0].Path != "/v2/projects" {
		t.Fatalf("the project is created in the workspace: %+v", plan.Actions[0])
	}
}

func TestPlanProjectLeavesAnExistingProjectAlone(t *testing.T) {
	f := projectFake(t)
	plan, err := BuildPlan(f.client(), &config.Config{Workspace: "acme", Project: "demo"}, false)
	if err != nil || len(plan.Actions) != 0 {
		t.Fatalf("plan = %v, err = %v", actionKinds(plan), err)
	}
}

func TestPlanProjectDestroyingAProjectThatDoesNotExistPlansNothing(t *testing.T) {
	f := projectFake(t)
	plan, err := BuildPlan(f.client(), &config.Config{Workspace: "acme", Project: "ghost", Networks: []config.NetworkConfig{{Name: "backend"}}}, true)
	if err != nil || len(plan.Actions) != 0 {
		t.Fatalf("plan = %v, err = %v", actionKinds(plan), err)
	}
}

func TestPlanProjectWithoutAProjectPlansNoProjectAction(t *testing.T) {
	f := projectFake(t)
	plan, err := BuildPlan(f.client(), &config.Config{Workspace: "acme", Networks: []config.NetworkConfig{{Name: "backend"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range plan.Actions {
		if action.Resource == "project" {
			t.Fatalf("no project is declared: %v", actionKinds(plan))
		}
	}
}

func TestPlanProjectFailsWhenTheProjectCannotBeRead(t *testing.T) {
	f := projectFake(t)
	f.fail("GET", "/v2/projects", 500)
	if _, err := BuildPlan(f.client(), &config.Config{Workspace: "acme", Project: "demo"}, false); err == nil {
		t.Fatal("a project that cannot be read must stop the plan")
	}
}

// A project the lock file knows under its old name is renamed, with what is in it kept.
func TestPlanProjectRenamesAProjectByItsLock(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "renamed", Locks: map[string]string{"project": config.LockHash("proj-1")}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Type != Update || plan.Actions[0].Resource != "project" {
		t.Fatalf("plan = %v", actionKinds(plan))
	}
	action := plan.Actions[0]
	if action.RemoteName != "demo" || action.ID != "proj-1" || action.Changes["name"] != "renamed" || action.Previous["name"] != "demo" {
		t.Fatalf("the project demo is renamed to renamed: %+v", action)
	}
	if plan.renamedProjectID != "proj-1" {
		t.Fatalf("what is declared in the project is planned in the renamed project: %q", plan.renamedProjectID)
	}
}

func TestPlanProjectWithAnUnknownLockCreatesTheProject(t *testing.T) {
	f := projectFake(t)
	cfg := &config.Config{Workspace: "acme", Project: "fresh", Locks: map[string]string{"project": config.LockHash("another-project")}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil || len(plan.Actions) != 1 || plan.Actions[0].Type != Create || plan.Actions[0].Resource != "project" {
		t.Fatalf("plan = %v, err = %v", actionKinds(plan), err)
	}
}
