package commands

import (
	"github.com/urfave/cli/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const servicesConfig = `{
  "workspace": "acme", "project": "demo",
  "env": {"A": "top", "B": "top"},
  "secrets": {"S": "top-secret"},
  "commands": {
    "install": "echo top >> installs.txt",
    "build": "echo top >> builds.txt",
    "dev": "echo \"top $A $B $S\"",
    "start": "echo \"start $A $B\""
  },
  "serverlets": [
    {"name": "api", "image": "x", "env": {"B": "api"}, "commands": {"install": "echo api >> installs.txt", "build": "echo api >> builds.txt", "dev": "echo \"api $A $B $S\""}},
    {"name": "worker", "image": "x"}
  ],
  "statico": {"docs": {"env": {"A": "docs"}, "commands": {"build": "echo docs >> builds.txt", "dev": "echo \"docs $A $B\""}}}
}`

func TestInstallAndBuildRunTheProjectOnceAndEachServiceWithItsOwn(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	dir := buildProject(t, servicesConfig, map[string]string{"index.html": "i"})
	captureCommandOutput(t)
	_, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	if got := strings.Join(lines(filepath.Join(dir, "installs.txt")), ","); got != "top,api" {
		t.Fatalf("installs = %s", got)
	}
	if got := strings.Join(lines(filepath.Join(dir, "builds.txt")), ","); got != "top,api,docs" {
		t.Fatalf("builds = %s", got)
	}
}

func TestSkipFlagsSkipEveryInstallAndBuild(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	dir := buildProject(t, servicesConfig, map[string]string{"index.html": "i"})
	captureCommandOutput(t)
	_, err := runArgs(t, ts, "plan", "--skip-install", "--skip-build")
	assertNoError(t, err)
	for _, name := range []string{"installs.txt", "builds.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Fatalf("%s was written although it was skipped", name)
		}
	}
}

func TestDevRunsTheProjectAndTheServicesTogetherWithTheirEnv(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, servicesConfig, map[string]string{"index.html": "i"})
	out, _ := captureCommandOutput(t)
	_, err := runArgs(t, ts, "dev", "--skip-install")
	assertNoError(t, err)
	got := out.String()
	// the project's env alone, then the service's on top; the lines say whose they are
	for _, want := range []string{"[project] top top top top-secret\n", "[api] api top api top-secret\n", "[docs] docs docs top\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("dev output lacks %q:\n%s", want, got)
		}
	}
}

func TestStartRunsOnlyTheProjectCommandWhenNoServiceHasItsOwn(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, servicesConfig, map[string]string{"index.html": "i"})
	out, _ := captureCommandOutput(t)
	_, err := runArgs(t, ts, "start", "--skip-install")
	assertNoError(t, err)
	if !strings.Contains(out.String(), "Running: echo \"start $A $B\"\nstart top top\n") {
		t.Fatalf("output = %q", out)
	}
}

func TestDevFailsWithoutACommandAndWhenOneFails(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, `{"commands": {"build": "true"}}`, nil)
	captureCommandOutput(t)
	if _, err := runArgs(t, ts, "dev"); err == nil || !strings.Contains(err.Error(), "no commands.dev") {
		t.Fatalf("err = %v", err)
	}
	buildProject(t, `{"commands": {"dev": "exit 4"}}`, nil)
	if _, err := runArgs(t, ts, "dev"); err == nil || !strings.Contains(err.Error(), "exit status 4") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildGetsNoEnv(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	dir := buildProject(t, `{"env": {"ONLY_FOR_DEV": "1"}, "commands": {"build": "echo \"[$ONLY_FOR_DEV]\" > env.txt"}}`, nil)
	captureCommandOutput(t)
	_, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	data, _ := os.ReadFile(filepath.Join(dir, "env.txt"))
	if string(data) != "[]\n" {
		t.Fatalf("build env = %q", data)
	}
}

func TestInstallRunsAgainWhenALockFileChanges(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	dir := buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"install": "echo i >> installs.txt"}}`, map[string]string{"index.html": "i", "package-lock.json": "1"})
	captureCommandOutput(t)
	run := func() int {
		_, err := runArgs(t, ts, "plan")
		assertNoError(t, err)
		return len(lines(filepath.Join(dir, "installs.txt")))
	}
	if run() != 1 || run() != 1 {
		t.Fatal("an unchanged lock file must not install again")
	}
	os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte("2"), 0o644)
	if run() != 2 {
		t.Fatal("a changed lock file must install again")
	}
}

func TestSkipInstallFalseRunsTheInstallEvenWhenNothingChanged(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	dir := buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"install": "echo i >> installs.txt"}}`, map[string]string{"index.html": "i", "package-lock.json": "1"})
	out, _ := captureCommandOutput(t)
	count := func(args ...string) int {
		_, err := runArgs(t, ts, args...)
		assertNoError(t, err)
		return len(lines(filepath.Join(dir, "installs.txt")))
	}
	if count("plan") != 1 || count("plan") != 1 {
		t.Fatal("the second run must skip the install")
	}
	if !strings.Contains(out.String(), "Skipping install (lock files unchanged): echo i") {
		t.Fatalf("output = %q", out)
	}
	if count("plan", "--skip-install=false") != 2 {
		t.Fatal("--skip-install=false must run the install")
	}
	if count("plan", "--skip-install") != 2 {
		t.Fatal("--skip-install must not run it")
	}
	if count("plan", "--skip-build=false") != 2 {
		t.Fatal("--skip-build=false runs the build, and leaves the install to its lock files")
	}
}

func TestDeployShowsItsPhasesInOrder(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"build": "echo b"}, "statico": {"docs": {}}}`, map[string]string{"index.html": "i"})
	out, _ := captureCommandOutput(t)
	text, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	_ = out
	all := text
	last := -1
	for _, phase := range []string{"── Build ──", "── Plan ──", "Pending changes:", "── Deploy ──", "── Final ──", "✓ Applied"} {
		i := strings.Index(all, phase)
		if i < 0 || i < last {
			t.Fatalf("%q is missing or out of order in:\n%s", phase, all)
		}
		last = i
	}
}

func TestStepsAndActionsSayWhatWasDone(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"install": "echo i >> i.txt", "build": "echo b"}, "statico": {"docs": {}}}`, map[string]string{"index.html": "i"})
	out, _ := captureCommandOutput(t)
	text, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	for _, want := range []string{"Installing: echo i >> i.txt", "Building: echo b"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the build output lacks %q:\n%s", want, out)
		}
	}
	steps := ansi.ReplaceAllString(out.String(), "")
	for _, pattern := range []string{`✓ Install finished in \S+\n`, `✓ Build finished in \S+\n`} {
		if !regexp.MustCompile(pattern).MatchString(steps) {
			t.Errorf("the output lacks %s:\n%s", pattern, steps)
		}
	}
	plain := ansi.ReplaceAllString(text, "")
	if !strings.Contains(plain, "✓ Created statico docs") {
		t.Errorf("the deploy must say what it created:\n%s", plain)
	}
	if strings.Index(plain, "✓ Created statico docs") > strings.Index(plain, "Created new static version") {
		t.Errorf("the action is reported before its files are uploaded:\n%s", plain)
	}
}

func TestPhasesShowASpinnerMessageOnATerminal(t *testing.T) {
	old := loaderEnabled
	loaderEnabled = func(*cli.Context) bool { return true }
	t.Cleanup(func() { loaderEnabled = old })
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"build": "echo b"}, "statico": {"docs": {}}}`, map[string]string{"index.html": "i"})
	out, _ := captureCommandOutput(t)
	text, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	all := out.String() + ansi.ReplaceAllString(text, "")
	for _, want := range []string{"Building: echo b…", "Planning…", "Creating statico docs…", "Finalizing…"} {
		if !strings.Contains(all, want) {
			t.Errorf("no spinner message %q:\n%s", want, all)
		}
	}
}

func TestBuildPhaseIsNotShownWithoutInstallAndBuildCommands(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"dev": "echo d"}, "statico": {"docs": {}}}`, map[string]string{"index.html": "i"})
	captureCommandOutput(t)
	text, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	if strings.Contains(text, "Build") {
		t.Fatalf("no install or build command, so no Build phase:\n%s", text)
	}
	if !strings.Contains(text, "── Plan ──") {
		t.Fatalf("the Plan phase is missing:\n%s", text)
	}
	// and a service with its own build command shows it
	buildProject(t, `{"workspace": "acme", "project": "demo", "statico": {"docs": {"commands": {"build": "echo b"}}}}`, map[string]string{"index.html": "i"})
	out, _ := captureCommandOutput(t)
	text, err = runArgs(t, ts, "plan")
	assertNoError(t, err)
	if !strings.Contains(text, "── Build ──") || !strings.Contains(out.String(), "Building [docs]: echo b") {
		t.Fatalf("a service's own build command is a Build phase:\n%s\n%s", text, out)
	}
}

func TestAFailedStepSaysSoWithHowLongItTook(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"install": "exit 2", "build": "echo b"}, "statico": {"docs": {}}}`, map[string]string{"index.html": "i"})
	out, _ := captureCommandOutput(t)
	_, err := runArgs(t, ts, "plan")
	if err == nil || !strings.Contains(err.Error(), "install command") {
		t.Fatalf("err = %v", err)
	}
	if steps := ansi.ReplaceAllString(out.String(), ""); !regexp.MustCompile(`✗ Install failed in \S+\n`).MatchString(steps) {
		t.Fatalf("output:\n%s", steps)
	}
	buildProject(t, `{"workspace": "acme", "project": "demo", "commands": {"build": "exit 3"}, "statico": {"docs": {}}}`, map[string]string{"index.html": "i"})
	out, _ = captureCommandOutput(t)
	if _, err := runArgs(t, ts, "plan"); err == nil || !strings.Contains(err.Error(), "build command") {
		t.Fatalf("err = %v", err)
	}
	if steps := ansi.ReplaceAllString(out.String(), ""); !regexp.MustCompile(`✗ Build failed in \S+\n`).MatchString(steps) {
		t.Fatalf("output:\n%s", steps)
	}
}
