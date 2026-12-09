package commands

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"futrou-cli/src/statico/mock"
)

func TestDeployCreatesEveryDeclaredResourceWithYes(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{
  "serverlets": [{"name":"web","image":"nginx:latest","cpu": 0.5}],
  "storages": [{"name":"data","size": 10}]
}`), 0644); err != nil {
		t.Fatal(err)
	}

	ts := newTestServer(t)
	var created []string
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	ts.on("POST", "/v2/serverlets", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		decodeBody(r, &body)
		if body["name"] != "web" || body["image"] != "nginx:latest" {
			t.Errorf("unexpected serverlet payload: %#v", body)
		}
		created = append(created, "serverlet")
		writeJSON(w, map[string]any{"id": "00000000-0000-4000-8000-100000000001"})
	})
	ts.on("POST", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		decodeBody(r, &body)
		if body["name"] != "data" || body["size"] != float64(10) {
			t.Errorf("unexpected storage payload: %#v", body)
		}
		created = append(created, "storage")
		writeJSON(w, map[string]any{"id": "storage-1"})
	})

	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Pending changes:")
	assertContains(t, out, "Applied 2 change(s).")
	if strings.Join(created, ",") != "serverlet,storage" {
		t.Fatalf("expected both creates, got %#v", created)
	}
}

func TestDeployReportsUpToDateWithoutPrompt(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"serverlets":[{"name":"web","image":"nginx:latest","cpu": 0.5}]}`), 0644); err != nil {
		t.Fatal(err)
	}

	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{
		map[string]any{"id": "00000000-0000-4000-8000-100000000001", "name": "web", "image": "nginx:latest", "cpu": 0.5},
	}))

	out, err := runArgs(t, ts, "deploy")
	assertNoError(t, err)
	assertContains(t, out, "No changes. Your Futrou infrastructure is up to date.")
	if strings.Contains(out, "Apply these changes?") {
		t.Fatalf("must not prompt when there are no changes: %s", out)
	}
}

func TestDeployDestroyDeletesMatchingDeclaredResources(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"serverlets":[{"name":"web"}]}`), 0644); err != nil {
		t.Fatal(err)
	}

	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{map[string]any{"id": "00000000-0000-4000-8000-100000000001", "name": "web"}}))
	deleted := false
	ts.on("DELETE", "/v2/serverlets/00000000-0000-4000-8000-100000000001", func(w http.ResponseWriter, r *http.Request) {
		deleted = true
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "deploy", "--destroy", "-y")
	assertNoError(t, err)
	assertContains(t, out, "Applied 1 change(s).")
	if !deleted {
		t.Fatal("expected declared serverlet to be deleted")
	}
}

func TestDeploy_ciWithoutTokenFailsFast(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"serverlets":[]}`), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("CI", "true")
	t.Setenv("FUTROU_API_TOKEN", "")
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	browserOpened := false
	prevOpen := openBrowserFunc
	openBrowserFunc = func(string) { browserOpened = true }
	t.Cleanup(func() { openBrowserFunc = prevOpen })

	_, err := captureRun([]string{"futrou", "--api-url", "https://unused.example.com", "deploy", "--yes"})
	if err == nil {
		t.Fatal("expected error when CI=true and no token is available")
	}
	if !strings.Contains(err.Error(), "CI environment requires") {
		t.Fatalf("error = %v, want mention of CI requiring a token", err)
	}
	if browserOpened {
		t.Fatal("deploy must not attempt an interactive login under CI")
	}
}

func withWorkingDirectory(t *testing.T, dir string) {
	t.Helper()
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })
}

// withStdin replaces os.Stdin with the given text for the test.
func withStdin(t *testing.T, text string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = orig; f.Close() })
}

func writeDeployConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"storages":[{"name":"data","size": 10}]}`), 0644); err != nil {
		t.Fatal(err)
	}
}

func deployServer(t *testing.T) (*testServer, *int) {
	ts := newTestServer(t)
	creates := 0
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	ts.on("POST", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		creates++
		writeJSON(w, map[string]any{"id": "storage-1"})
	})
	return ts, &creates
}

func TestDeployConfirmation(t *testing.T) {
	for name, tc := range map[string]struct {
		stdin   string
		applied bool
	}{
		"y applies":        {"y\n", true},
		"yes applies":      {"yes\n", true},
		"YES applies":      {"YES\n", true},
		"enter cancels":    {"\n", false},
		"n cancels":        {"n\n", false},
		"no input cancels": {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			writeDeployConfig(t)
			t.Setenv("CI", "")
			withStdin(t, tc.stdin)
			ts, creates := deployServer(t)

			out, err := runArgs(t, ts, "deploy")
			assertNoError(t, err)
			assertContains(t, out, "Apply these changes? [y/N]")
			if tc.applied && *creates != 1 {
				t.Fatalf("expected the change to be applied, got %d creates", *creates)
			}
			if !tc.applied {
				assertContains(t, out, "Cancelled.")
				if *creates != 0 {
					t.Fatalf("nothing should be applied, got %d creates", *creates)
				}
			}
		})
	}
}

func TestDeployYesAndCIApplyWithoutPrompt(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		ci   string
	}{
		"--yes": {[]string{"deploy", "--yes"}, ""},
		"-y":    {[]string{"deploy", "-y"}, ""},
		"CI":    {[]string{"deploy"}, "true"},
		"up":    {[]string{"up", "-y"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			writeDeployConfig(t)
			t.Setenv("CI", tc.ci)
			withStdin(t, "")
			ts, creates := deployServer(t)

			out, err := runArgs(t, ts, tc.args...)
			assertNoError(t, err)
			if strings.Contains(out, "[y/N]") {
				t.Fatalf("must not prompt: %s", out)
			}
			if *creates != 1 {
				t.Fatalf("expected the change to be applied, got %d creates", *creates)
			}
		})
	}
}

func TestDeployDryRunOnlyShowsPlan(t *testing.T) {
	writeDeployConfig(t)
	ts, creates := deployServer(t)

	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertContains(t, out, "Create (1)")
	if *creates != 0 || strings.Contains(out, "Applied") {
		t.Fatalf("dry run must not apply anything: %s", out)
	}
}

func TestDeployRejectsInvalidConfigBeforeCallingAPI(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"serverlets":[{"name":"web","ports":[{"port":70000}],"networks":[1]}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t) // any request fails the test

	_, err := runArgs(t, ts, "deploy", "--yes")
	assertError(t, err)
	assertContains(t, err.Error(), "serverlets")
}

func TestDeployShowsUpdateAndDeleteDetails(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"serverlets":[{"name":"web","image":"nginx:2","cpu": 0.5}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	var patched map[string]any
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{map[string]any{"id": "00000000-0000-4000-8000-100000000001", "name": "web", "image": "nginx:1", "cpu": 0.5}}))
	ts.on("PATCH", "/v2/serverlets/00000000-0000-4000-8000-100000000001", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &patched)
		respond(http.StatusOK, map[string]any{"id": "00000000-0000-4000-8000-100000000001"})(w, r)
	})

	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Update (1)")
	assertPlanLine(t, out, "image nginx:1 → nginx:2")
	if patched["image"] != "nginx:2" || len(patched) != 1 {
		t.Fatalf("only the changed field must be sent, got %#v", patched)
	}
}

func TestDeployJSONPrintsAppliedPlan(t *testing.T) {
	writeDeployConfig(t)
	ts, creates := deployServer(t)
	out, err := runArgs(t, ts, "--log-format", "json", "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "storage")
	if *creates != 1 {
		t.Fatalf("expected one create, got %d", *creates)
	}
}

func TestDeployApplyFailureIsReported(t *testing.T) {
	writeDeployConfig(t)
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	ts.on("POST", "/v2/storages", respond(http.StatusUnprocessableEntity, fixtureAPIError("quota exceeded")))
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertError(t, err)
	assertContains(t, err.Error(), "quota exceeded")
}

func TestDeployReadsYAMLConfig(t *testing.T) {
	for _, name := range []string{"futrou.yaml", "futrou.yml"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			if err := os.WriteFile(filepath.Join(dir, name), []byte("networks:\n  - name: backend\n    ipv4: 10.0.0.0/24\nserverlets:\n  - name: web\n    image: nginx:latest\n    networks: [backend]\n    ports:\n      - port: 8080\n"), 0644); err != nil {
				t.Fatal(err)
			}
			ts := newTestServer(t)
			var created []string
			var serverlet map[string]any
			ts.on("GET", "/v2/networks", respond(http.StatusOK, []any{}))
			ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{}))
			ts.on("POST", "/v2/networks", func(w http.ResponseWriter, r *http.Request) {
				created = append(created, "network")
				writeJSON(w, map[string]any{"id": "00000000-0000-4000-8000-200000000001"})
			})
			ts.on("POST", "/v2/serverlets", func(w http.ResponseWriter, r *http.Request) {
				created = append(created, "serverlet")
				decodeBody(r, &serverlet)
				writeJSON(w, map[string]any{"id": "00000000-0000-4000-8000-100000000001"})
			})

			out, err := runArgs(t, ts, "deploy", "--yes")
			assertNoError(t, err)
			assertContains(t, out, "Using config: "+name)
			if strings.Join(created, ",") != "network,serverlet" {
				t.Fatalf("created = %v", created)
			}
			if nets, _ := serverlet["networks"].([]any); len(nets) != 1 || nets[0] != "backend" {
				t.Fatalf("unexpected serverlet payload: %#v", serverlet)
			}
			if data, _ := os.ReadFile(filepath.Join(dir, name)); !strings.HasPrefix(string(data), "networks:") {
				t.Fatalf("a config without a project has nothing to refresh and must stay untouched, got: %s", data)
			}
		})
	}
}

func TestDeployInvalidYAMLFailsBeforeCallingAPI(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.yaml"), []byte("serverlets: [unclosed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t) // any request fails the test
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertError(t, err)
	assertContains(t, err.Error(), "futrou.yaml")
}

func TestDeployAppliesProjectRegion(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.yaml"), []byte("region: europe\nserverlets:\n  - name: web\n    image: nginx\nstorages:\n  - name: data\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	bodies := map[string]map[string]any{}
	ts.on("GET", "/v2/regions", respond(http.StatusOK, []any{map[string]any{"id": "reg-eu", "name": "europe"}}))
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	for _, resource := range []string{"serverlets", "storages"} {
		ts.on("POST", "/v2/"+resource, func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			decodeBody(r, &body)
			bodies[resource] = body
			writeJSON(w, map[string]any{"id": resource + "-1"})
		})
	}

	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	for _, resource := range []string{"serverlets", "storages"} {
		if bodies[resource]["regionId"] != "reg-eu" {
			t.Errorf("%s payload = %#v, want regionId reg-eu", resource, bodies[resource])
		}
	}
}

func TestDeployUnknownRegionStopsBeforeChanges(t *testing.T) {
	writeDeployConfigWithRegion(t, "mars")
	ts := newTestServer(t)
	ts.on("GET", "/v2/regions", respond(http.StatusOK, []any{map[string]any{"id": "reg-eu", "name": "europe"}}))
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertError(t, err)
	assertContains(t, err.Error(), `region "mars" not found`)
}

func writeDeployConfigWithRegion(t *testing.T, region string) {
	t.Helper()
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(`{"region":"`+region+`","storages":[{"name":"data"}]}`), 0644); err != nil {
		t.Fatal(err)
	}
}

// projectMocks answers the API calls a config pull makes for project "demo".
func projectMocks(ts *testServer, serverlets []any) {
	ts.on("GET", "/v2/workspaces", respond(http.StatusOK, []any{map[string]any{"id": "ws-1", "name": "acme"}}))
	ts.on("GET", "/v2/workspaces/ws-1", respond(http.StatusOK, map[string]any{"id": "ws-1", "name": "acme"}))
	ts.on("GET", "/v2/projects", respond(http.StatusOK, []any{map[string]any{"id": "proj-1", "name": "demo", "workspaceId": "ws-1"}}))
	for _, path := range []string{"/v2/networks", "/v2/dns", "/v2/proxies", "/v2/storages", "/v2/crons", "/v2/staticos"} {
		ts.on("GET", path, respond(http.StatusOK, []any{}))
	}
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, serverlets))
}

func TestDeployRefreshesTheConfigInItsOwnFormat(t *testing.T) {
	for name, content := range map[string]string{
		"futrou.json": `{"workspace":"acme","project":"demo","region":"europe","serverlets":[{"name":"web","image":"nginx"}]}`,
		"futrou.yaml": "workspace: acme\nproject: demo\nregion: europe\nserverlets:\n  - name: web\n    image: nginx\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			ts := newTestServer(t)
			created := false
			projectMocks(ts, nil)
			ts.on("GET", "/v2/regions", respond(http.StatusOK, []any{map[string]any{"id": "reg-eu", "name": "europe"}}))
			ts.on("POST", "/v2/serverlets", func(w http.ResponseWriter, r *http.Request) {
				created = true
				// From now on the serverlet exists, so the refresh pulls it.
				projectMocks(ts, []any{map[string]any{"id": "00000000-0000-4000-8000-100000000001", "name": "web", "image": "nginx", "regionId": "reg-eu"}})
				writeJSON(w, map[string]any{"id": "00000000-0000-4000-8000-100000000001"})
			})

			_, err := runArgs(t, ts, "deploy", "--yes")
			assertNoError(t, err)
			if !created {
				t.Fatal("the serverlet should have been created")
			}
			data, _ := os.ReadFile(filepath.Join(dir, name))
			text := string(data)
			if name == "futrou.json" && !strings.HasPrefix(text, "{") {
				t.Fatalf("a .json config must stay JSON: %s", text)
			}
			if name == "futrou.yaml" && strings.HasPrefix(text, "{") {
				t.Fatalf("a .yaml config must stay YAML: %s", text)
			}
			for _, want := range []string{"region", "europe"} {
				if !strings.Contains(text, want) {
					t.Errorf("the config should contain %q:\n%s", want, text)
				}
			}
			if strings.Contains(text, "locks") {
				t.Errorf("the locks belong in the lock file, not the config:\n%s", text)
			}
			lock, _ := os.ReadFile(filepath.Join(dir, name+".lock"))
			if !strings.HasPrefix(string(lock), "{") || !strings.Contains(string(lock), `"serial": 1`) || !strings.Contains(string(lock), "serverlets.web") {
				t.Errorf("%s.lock should record the serverlet:\n%s", name, lock)
			}
		})
	}
}

func TestDeployDoesNotRewriteJavaScriptConfigs(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not found")
	}
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	source := `export default { workspace: "acme", project: "demo", storages: [{ name: "data" }] };`
	if err := os.WriteFile(filepath.Join(dir, "futrou.mjs"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	projectMocks(ts, nil)
	ts.on("POST", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"id": "00000000-0000-4000-8000-500000000001"})
	})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if data, _ := os.ReadFile(filepath.Join(dir, "futrou.mjs")); string(data) != source {
		t.Fatalf("a JavaScript config is code and must not be rewritten: %s", data)
	}
}

func TestDeployShowsDNSZoneAndRecordChanges(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	config := `{"dns":[{"domain":"example.com","name":"example.com","ttl":0,"priority":0,"records":[` +
		`{"name":"www","type":"A","value":"192.0.2.2","ttl":300,"priority":0},{"name":"api","type":"A","value":"192.0.2.3","ttl":300,"priority":0}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns", respond(http.StatusOK, []any{map[string]any{"id": "00000000-0000-4000-8000-300000000099", "domain": "example.com", "name": "example.com", "ttl": 0, "priority": 0}}))
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000099/records", respond(http.StatusOK, []any{
		map[string]any{"id": "r-1", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0},
		map[string]any{"id": "r-2", "name": "old", "type": "A", "value": "192.0.2.9", "ttl": 300, "priority": 0},
	}))

	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertContains(t, out, "dns zone")
	assertPlanLine(t, out, "record ")
	assertPlanLine(t, out, "value 192.0.2.1 → 192.0.2.2")
}

func TestDeployCreatesNeededServerletsFirst(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	config := "serverlets:\n  - name: web\n    image: nginx\n    needs: [db:healthy]\n  - name: db\n    image: postgres\n    healthcheck: pg_isready\n"
	if err := os.WriteFile(filepath.Join(dir, "futrou.yaml"), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	var created []string
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{}))
	ts.on("POST", "/v2/serverlets", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		decodeBody(r, &body)
		created = append(created, body["name"].(string))
		writeJSON(w, map[string]any{"id": "sl-" + body["name"].(string)})
	})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if strings.Join(created, ",") != "db,web" {
		t.Fatalf("created = %v, want db before web", created)
	}
}

func TestDeployRejectsInvalidNeedsBeforeCallingAPI(t *testing.T) {
	for name, config := range map[string]string{
		"undeclared": "serverlets:\n  - name: web\n    needs: [db]\n",
		"cycle":      "serverlets:\n  - name: a\n    needs: [b]\n  - name: b\n    needs: [a]\n",
		"status":     "serverlets:\n  - name: db\n  - name: web\n    needs: [\"db:ready\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			if err := os.WriteFile(filepath.Join(dir, "futrou.yaml"), []byte(config), 0644); err != nil {
				t.Fatal(err)
			}
			ts := newTestServer(t) // any request fails the test
			_, err := runArgs(t, ts, "deploy", "--yes")
			assertError(t, err)
			assertContains(t, err.Error(), "serverlets")
		})
	}
}

const composeProject = `# no name: the project is not set
services:
  db:
    image: postgres:17
    x-futrou: {cpu: 0.5}
  web:
    image: nginx:latest
    restart: always
    depends_on:
      db: {condition: service_healthy}
    ports: ["80:8080"]
    x-futrou: {cpu: 0.5}
`

func TestDeployDockerComposeProject(t *testing.T) {
	for _, name := range []string{"docker-compose.yml", "compose.yaml"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			if err := os.WriteFile(filepath.Join(dir, name), []byte(composeProject), 0644); err != nil {
				t.Fatal(err)
			}
			ts := newTestServer(t)
			var created []string
			bodies := map[string]map[string]any{}
			ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{}))
			ts.on("POST", "/v2/serverlets", func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				decodeBody(r, &body)
				created = append(created, body["name"].(string))
				bodies[body["name"].(string)] = body
				writeJSON(w, map[string]any{"id": "00000000-0000-4000-8000-100000000001"})
			})

			out, err := runArgs(t, ts, "deploy", "--yes")
			assertNoError(t, err)
			assertContains(t, out, "Using config: "+name)
			assertContains(t, out, "restart")
			if strings.Join(created, ",") != "db,web" {
				t.Fatalf("created = %v, want db before web", created)
			}
			web := bodies["web"]
			if web["image"] != "nginx:latest" || web["cpu"] != 0.5 {
				t.Errorf("unexpected web payload: %#v", web)
			}
			if needs, _ := web["needs"].([]any); len(needs) != 1 || needs[0] != "db:healthy" {
				t.Errorf("needs = %#v", web["needs"])
			}
			if data, _ := os.ReadFile(filepath.Join(dir, name)); string(data) != composeProject {
				t.Fatalf("the Compose file must never be rewritten:\n%s", data)
			}
		})
	}
}

func TestDeployPrefersFutrouConfigOverDockerCompose(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(composeProject), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "futrou.yaml"), []byte("storages:\n  - name: data\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertContains(t, out, "Using config: futrou.yaml")
	assertContains(t, out, "storage")
}

func TestDeployInvalidDockerComposeFailsBeforeCallingAPI(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services:\n  web:\n    image: x\n    depends_on: [web]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t) // any request fails the test
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertError(t, err)
	assertContains(t, err.Error(), "docker-compose.yml")
}

func TestDownWithDockerComposeProject(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	compose := "name: demo\nx-futrou: {workspace: \"" + downWorkspaceID + "\"}\nservices:\n  web:\n    image: x\n"
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(compose), 0644); err != nil {
		t.Fatal(err)
	}
	ts, deleted := downServer(t)
	_, err := runArgs(t, ts, "down", "--yes")
	assertNoError(t, err)
	if len(*deleted) != 8 {
		t.Fatalf("expected the project to be torn down, got %v", *deleted)
	}
}

func TestDeployKeyedYAMLCollections(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	config := "serverlets:\n  web:\n    image: nginx\n    needs: [db]\n  db:\n    image: postgres\nstorages:\n  data: {size: 10}\n"
	if err := os.WriteFile(filepath.Join(dir, "futrou.yaml"), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}
	ts := newTestServer(t)
	var created []string
	ts.on("GET", "/v2/serverlets", respond(http.StatusOK, []any{}))
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	for _, resource := range []string{"serverlets", "storages"} {
		ts.on("POST", "/v2/"+resource, func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			decodeBody(r, &body)
			created = append(created, resource+":"+body["name"].(string))
			writeJSON(w, map[string]any{"id": "x"})
		})
	}
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if strings.Join(created, ",") != "serverlets:db,serverlets:web,storages:data" {
		t.Fatalf("created = %v", created)
	}
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

// storageServer mocks a workspace "acme" holding the projects main, prod, dev
// and qa, all empty, and records the storages that get created.
func storageServer(t *testing.T) (*testServer, *[]string) {
	ts := newTestServer(t)
	var created []string
	ts.on("GET", "/v2/workspaces", respond(http.StatusOK, []any{map[string]any{"id": "ws-1", "name": "acme"}}))
	ts.on("GET", "/v2/workspaces/ws-1", respond(http.StatusOK, map[string]any{"id": "ws-1", "name": "acme"}))
	var projects []any
	for _, name := range []string{"main", "prod", "dev", "qa", "shop-prod"} {
		projects = append(projects, map[string]any{"id": "proj-" + name, "name": name, "workspaceId": "ws-1"})
	}
	ts.on("GET", "/v2/projects", respond(http.StatusOK, projects))
	for _, path := range []string{"/v2/networks", "/v2/serverlets", "/v2/dns", "/v2/proxies", "/v2/crons", "/v2/staticos"} {
		ts.on("GET", path, respond(http.StatusOK, []any{}))
	}
	ts.on("GET", "/v2/storages", respond(http.StatusOK, []any{}))
	ts.on("POST", "/v2/storages", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		decodeBody(r, &body)
		created = append(created, body["name"].(string))
		writeJSON(w, map[string]any{"id": "00000000-0000-4000-8000-500000000001"})
	})
	return ts, &created
}

func TestDeployProjectSelectsTheMatchingConfigFile(t *testing.T) {
	files := map[string]string{
		"futrou.json":      `{"workspace":"acme","project":"main","storages":[{"name":"from-json"}]}`,
		"futrou.prod.json": `{"workspace":"acme","storages":[{"name":"from-prod"}]}`,
		"futrou.dev.yaml":  "workspace: acme\nstorages:\n  from-dev: {}\n",
	}
	for name, tc := range map[string]struct {
		args []string
		file string
		want string
	}{
		"no project uses futrou.json":    {[]string{"deploy", "--yes"}, "futrou.json", "from-json"},
		"--project prod":                 {[]string{"deploy", "--project", "prod", "--yes"}, "futrou.prod.json", "from-prod"},
		"--project-name prod":            {[]string{"deploy", "--project-name", "prod", "--yes"}, "futrou.prod.json", "from-prod"},
		"--project-name beats --project": {[]string{"deploy", "--project-name", "prod", "--project", "dev", "--yes"}, "futrou.prod.json", "from-prod"},
		"-p dev reads the yaml":          {[]string{"deploy", "-p", "dev", "--yes"}, "futrou.dev.yaml", "from-dev"},
		"unknown project falls back":     {[]string{"deploy", "-p", "qa", "--yes"}, "futrou.json", "from-json"},
		"-f beats the project":           {[]string{"deploy", "-p", "prod", "-f", "futrou.json", "--yes"}, "futrou.json", "from-json"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			writeFiles(t, dir, files)
			ts, created := storageServer(t)
			out, err := runArgs(t, ts, tc.args...)
			assertNoError(t, err)
			assertContains(t, out, "Using config: "+tc.file)
			if strings.Join(*created, ",") != tc.want {
				t.Fatalf("created = %v, want %s", *created, tc.want)
			}
		})
	}
}

func TestDeployWithoutDefaultFilesUsesFutrouJSON(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	writeFiles(t, dir, map[string]string{"futrou.json": `{"workspace":"acme","project":"main","storages":[{"name":"plain"}]}`, "futrou.prod.json": `{"storages":[{"name":"prod"}]}`})
	ts, created := storageServer(t)
	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Using config: futrou.json")
	if strings.Join(*created, ",") != "plain" {
		t.Fatalf("a project file is only used when asked for: %v", *created)
	}
}

func TestDeployProjectDoesNotRewriteTheDefaultConfig(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	main := `{"workspace":"acme","project":"main"}`
	writeFiles(t, dir, map[string]string{
		"futrou.json":      main,
		"futrou.prod.json": `{"workspace":"acme","storages":[{"name":"prod"}]}`,
	})
	ts, _ := storageServer(t)
	_, err := runArgs(t, ts, "deploy", "-p", "prod", "--yes")
	assertNoError(t, err)
	if data, _ := os.ReadFile(filepath.Join(dir, "futrou.json")); string(data) != main {
		t.Fatalf("deploying futrou.prod.json must not touch futrou.json: %s", data)
	}
}

func TestDeployRejectsInvalidProjectNames(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	writeFiles(t, dir, map[string]string{"futrou.json": `{}`})
	ts := newTestServer(t) // any request fails the test
	_, err := runArgs(t, ts, "deploy", "-p", "../etc/passwd", "--yes")
	assertError(t, err)
	assertContains(t, err.Error(), "invalid project name")
}

// lifecycle configs: the same project in every format a user can write it in
var lifecycleConfigs = map[string]string{
	"futrou.json": `{
  "workspace": "acme", "project": "demo", "region": "europe",
  "networks": [{"name": "backend"}],
  "storages": [{"name": "data"}],
  "serverlets": [
    {"name": "web", "image": "nginx:1", "cpu": 0.5, "needs": ["db:healthy"], "networks": ["backend"], "env": {"A": "1"}},
    {"name": "db", "image": "postgres:17", "cpu": 0.5}
  ],
  "proxies": [{"domain": "app.example.com", "target": "web", "port": 8080}],
  "crons": [{"name": "nightly"}]
}`,
	"futrou.yaml": `
workspace: acme
project: demo
region: europe
networks: [{name: backend}]
storages: [{name: data}]
serverlets:
  - {name: web, image: "nginx:1", cpu: 0.5, needs: ["db:healthy"], networks: [backend], env: {A: "1"}}
  - {name: db, image: "postgres:17", cpu: 0.5}
proxies: [{domain: app.example.com, target: web, port: 8080}]
crons: [{name: nightly}]
`,
	"keyed|futrou.yaml": `
workspace: acme
project: demo
region: europe
networks:
  backend:
storages:
  data:
serverlets:
  web: {image: "nginx:1", cpu: 0.5, needs: ["db:healthy"], networks: [backend], env: {A: "1"}}
  db: {image: "postgres:17", cpu: 0.5}
proxies:
  app.example.com: {target: web, port: 8080}
crons:
  nightly:
`,
	"futrou.mjs": `export default async () => ({
  workspace: "acme", project: "demo", region: "europe",
  networks: [{name: "backend"}],
  storages: [{name: "data"}],
  serverlets: [
    {name: "web", image: "nginx:1", cpu: 0.5, needs: ["db:healthy"], networks: ["backend"], env: {A: "1"}},
    {name: "db", image: "postgres:17", cpu: 0.5},
  ],
  proxies: [{domain: "app.example.com", target: "web", port: 8080}],
  crons: [{name: "nightly"}],
});`,
}

func TestDeployLifecycleInEveryConfigFormat(t *testing.T) {
	for label, content := range lifecycleConfigs {
		file := label[strings.Index(label, "|")+1:]
		t.Run(label, func(t *testing.T) {
			if strings.HasSuffix(file, ".mjs") {
				if _, err := exec.LookPath("node"); err != nil {
					t.Skip("node not found")
				}
			}
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			ts, cloud := newCloudServer(t)

			// 1. first deploy creates everything, dependencies first
			out, err := runArgs(t, ts, "deploy", "--yes")
			assertNoError(t, err)
			assertContains(t, out, "Applied 6 change(s).")
			got := cloud.mutations()
			if len(got) != 7 || got[0] != "POST /v2/networks" || got[1] != "POST /v2/serverlets" {
				t.Fatalf("mutations = %v", got)
			}
			if names := cloud.named("/v2/serverlets"); strings.Join(names, ",") != "db,web" {
				t.Fatalf("db must be created before web, which needs it: %v", names)
			}
			for _, item := range cloud.items["/v2/serverlets"] {
				if item["regionId"] != "reg-eu" {
					t.Errorf("serverlet %v did not get the project region: %v", item["name"], item)
				}
			}

			// 2. deploying again changes nothing
			before := len(cloud.mutations())
			out, err = runArgs(t, ts, "deploy", "--yes")
			assertNoError(t, err)
			assertContains(t, out, "No changes")
			if len(cloud.mutations()) != before {
				t.Fatalf("a no-op deploy must not mutate: %v", cloud.mutations()[before:])
			}
		})
	}
}

func TestDeployUpdatesChangedResourcesAndDeletesRemovedOnes(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	path := filepath.Join(dir, "futrou.json")
	if err := os.WriteFile(path, []byte(lifecycleConfigs["futrou.json"]), 0644); err != nil {
		t.Fatal(err)
	}
	ts, cloud := newCloudServer(t)
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	mark := len(cloud.mutations())

	changed := strings.NewReplacer(`"nginx:1"`, `"nginx:2"`, `, "env": {"A": "1"}`, `, "env": {"A": "2"}`).Replace(lifecycleConfigs["futrou.json"])
	changed = strings.Replace(changed, `,
  "crons": [{"name": "nightly"}]`, "", 1) // the cron is removed from the config
	if err := os.WriteFile(path, []byte(changed), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertContains(t, out, "Update (1)")
	assertContains(t, out, "Delete (1)")
	assertContains(t, out, "nginx:2")
	if len(cloud.mutations()) != mark {
		t.Fatalf("--dry-run must not change anything: %v", cloud.mutations()[mark:])
	}

	out, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Applied 2 change(s).")
	if names := cloud.named("/v2/crons"); len(names) != 0 {
		t.Fatalf("the removed cron must be deleted: %v", names)
	}
	for _, item := range cloud.items["/v2/serverlets"] {
		if item["name"] == "web" && item["image"] != "nginx:2" {
			t.Fatalf("web was not updated: %v", item)
		}
	}
	// the env is a variable of the serverlet, not a field of it
	if vars := cloud.items["/v2/variables"]; len(vars) != 1 || vars[0]["key"] != "A" || vars[0]["maskedValue"] != "2" {
		t.Fatalf("the variable A must now be 2: %v", vars)
	}
	for _, call := range cloud.mutations()[mark:] {
		if strings.HasPrefix(call, "POST") {
			t.Fatalf("nothing must be recreated: %v", cloud.mutations()[mark:])
		}
	}
}

func TestDeployRenameThroughLocksUpdatesInsteadOfRecreating(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	path := filepath.Join(dir, "futrou.json")
	if err := os.WriteFile(path, []byte(lifecycleConfigs["futrou.json"]), 0644); err != nil {
		t.Fatal(err)
	}
	ts, cloud := newCloudServer(t)
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)

	saved, _ := os.ReadFile(path)
	locks, _ := os.ReadFile(path + ".lock")
	if strings.Contains(string(saved), `"locks"`) {
		t.Fatalf("the locks belong in futrou.json.lock:\n%s", saved)
	}
	for _, lock := range []string{`"serverlets.web"`, `"networks.backend"`, `"storages.data"`, `"crons.nightly"`, `"proxies.app.example.com"`} {
		if !strings.Contains(string(locks), lock) {
			t.Fatalf("the lock file must record %s:\n%s", lock, locks)
		}
	}
	if strings.Contains(string(saved), "0001-01-01") {
		t.Fatalf("zero timestamps leaked into the config:\n%s", saved)
	}
	// Rename in the file; the lock stays under the old key until the next
	// deploy, and the lock hash is what ties the new name to the old resource.
	renamed := strings.Replace(string(saved), `"name": "web"`, `"name": "frontend"`, 1)
	renamed = strings.Replace(renamed, `"serverlets.web"`, `"serverlets.frontend"`, 1)
	renamed = strings.ReplaceAll(renamed, `"web"`, `"frontend"`)
	if err := os.WriteFile(path, []byte(renamed), 0644); err != nil {
		t.Fatal(err)
	}
	// the lock keeps the old key; the lock hash is what ties the new name to the old resource
	mark := len(cloud.mutations())
	_, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	for _, call := range cloud.mutations()[mark:] {
		if strings.HasPrefix(call, "POST") || strings.HasPrefix(call, "DELETE") {
			t.Fatalf("a rename is a PATCH, got %v", cloud.mutations()[mark:])
		}
	}
	if names := cloud.named("/v2/serverlets"); strings.Join(names, ",") != "db,frontend" {
		t.Fatalf("serverlets = %v", names)
	}
}

func TestLockFileIsMadeByDeployAndDeletedWhenNothingExists(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	path := filepath.Join(dir, "futrou.json")
	lockPath := path + ".lock"
	if err := os.WriteFile(path, []byte(lifecycleConfigs["futrou.json"]), 0644); err != nil {
		t.Fatal(err)
	}
	ts, _ := newCloudServer(t)
	exists := func() bool { _, err := os.Stat(lockPath); return err == nil }

	if _, err := runArgs(t, ts, "plan"); err != nil || exists() {
		t.Fatalf("plan must not make the lock file (%v)", err)
	}
	if _, err := runArgs(t, ts, "deploy", "--yes"); err != nil || !exists() {
		t.Fatalf("deploy makes the lock file (%v)", err)
	}
	data, _ := os.ReadFile(lockPath)
	for _, want := range []string{`"$comment"`, `"serial": 1`, `"serverlets.web"`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("lock file lacks %s:\n%s", want, data)
		}
	}
	// nothing is left after a destroy, so the lock file goes
	if _, err := runArgs(t, ts, "deploy", "--destroy", "--yes"); err != nil || exists() {
		t.Fatalf("a deploy that destroys everything deletes the lock file (%v)", err)
	}
	if _, err := runArgs(t, ts, "deploy", "--yes"); err != nil || !exists() {
		t.Fatalf("deploy makes it again (%v)", err)
	}
	if _, err := runArgs(t, ts, "down", "--yes"); err != nil || exists() {
		t.Fatalf("down deletes the lock file (%v)", err)
	}
}

func TestDeployWorksWithoutALockFileButCannotSeeRenames(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	path := filepath.Join(dir, "futrou.json")
	if err := os.WriteFile(path, []byte(lifecycleConfigs["futrou.json"]), 0644); err != nil {
		t.Fatal(err)
	}
	ts, cloud := newCloudServer(t)
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	saved, _ := os.ReadFile(path)
	if err := os.Remove(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	// without the lock file only names are compared: the rename is a create and a delete
	renamed := strings.ReplaceAll(string(saved), `"web"`, `"frontend"`)
	if err := os.WriteFile(path, []byte(renamed), 0644); err != nil {
		t.Fatal(err)
	}
	mark := len(cloud.mutations())
	_, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	var creates, deletes int
	for _, call := range cloud.mutations()[mark:] {
		if strings.HasPrefix(call, "POST /v2/serverlets") {
			creates++
		}
		if strings.HasPrefix(call, "DELETE /v2/serverlets") {
			deletes++
		}
	}
	if creates != 1 || deletes != 1 {
		t.Fatalf("a rename without locks is a create and a delete, got %v", cloud.mutations()[mark:])
	}
}

func TestDeployThenDestroyAndDown(t *testing.T) {
	for _, mode := range []string{"destroy", "down"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(lifecycleConfigs["futrou.json"]), 0644); err != nil {
				t.Fatal(err)
			}
			ts, cloud := newCloudServer(t)
			// an unrelated serverlet of another project stays
			cloud.add("/v2/serverlets", map[string]any{"id": "other-1", "name": "other", "projectId": "proj-2"})
			_, err := runArgs(t, ts, "deploy", "--yes")
			assertNoError(t, err)

			if mode == "destroy" {
				out, err := runArgs(t, ts, "deploy", "--destroy", "--yes")
				assertNoError(t, err)
				assertContains(t, out, "Delete (6)")
				if len(cloud.items["/v2/projects"]) != 1 {
					t.Fatal("--destroy keeps the project")
				}
			} else {
				_, err := runArgs(t, ts, "down", "--yes")
				assertNoError(t, err)
				if len(cloud.items["/v2/projects"]) != 0 {
					t.Fatal("down deletes the project")
				}
			}
			for _, path := range []string{"/v2/networks", "/v2/storages", "/v2/proxies", "/v2/crons", "/v2/staticos"} {
				if len(cloud.items[path]) != 0 {
					t.Errorf("%s still holds %v", path, cloud.items[path])
				}
			}
			if names := cloud.named("/v2/serverlets"); mode == "destroy" && strings.Join(names, ",") != "other" {
				t.Fatalf("only the declared serverlets are destroyed: %v", names)
			}
		})
	}
}

func TestDeployFailuresStopCleanly(t *testing.T) {
	for name, tc := range map[string]struct {
		method, path string
		status       int
		wantOut      string
	}{
		"creating a network is rejected": {"POST", "/v2/networks", 422, `create network "backend"`},
		"serverlet creation fails":       {"POST", "/v2/serverlets", 500, `create serverlet`},
		"listing serverlets fails":       {"GET", "/v2/serverlets", 503, "serverlets"},
		"regions are down":               {"GET", "/v2/regions", 500, "regions"},
		"projects are down":              {"GET", "/v2/projects", 500, "projects"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withWorkingDirectory(t, dir)
			path := filepath.Join(dir, "futrou.json")
			if err := os.WriteFile(path, []byte(lifecycleConfigs["futrou.json"]), 0644); err != nil {
				t.Fatal(err)
			}
			ts, cloud := newCloudServer(t)
			cloud.fail(tc.method, tc.path, tc.status)
			_, err := runArgs(t, ts, "deploy", "--yes")
			if err == nil || !strings.Contains(err.Error(), tc.wantOut) {
				t.Fatalf("error = %v, want %q", err, tc.wantOut)
			}
			after, _ := os.ReadFile(path)
			if string(after) != lifecycleConfigs["futrou.json"] {
				t.Fatalf("a failed deploy must leave the config untouched:\n%s", after)
			}
		})
	}
}

func TestDeployWarnsWhenTheConfigRefreshFails(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	path := filepath.Join(dir, "futrou.json")
	original := `{"workspace":"acme","project":"demo","serverlets":[{"name":"web","image":"nginx"}]}`
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	ts, cloud := newCloudServer(t)
	// the API breaks right after the serverlet was created, before the refresh
	ts.on("POST", "/v2/serverlets", func(w http.ResponseWriter, r *http.Request) {
		ts.fallback(w, r)
		cloud.fail("GET", "/v2/crons", 500)
	})
	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Applied 1 change(s).")
	assertContains(t, out, "lock file was not refreshed")
	if after, _ := os.ReadFile(path); string(after) != original {
		t.Fatalf("a failed refresh must leave the config alone:\n%s", after)
	}
}

func TestDeployWithDNSZoneIsATwoStepProcess(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	config := `{"workspace":"acme","project":"demo","dns":[{"domain":"example.com","name":"example.com","ttl":300,"priority":0,
	  "records":[{"name":"www","type":"A","value":"192.0.2.1","ttl":300},{"name":"@","type":"MX","value":"mail.example.com","ttl":300,"priority":10}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}
	ts, cloud := newCloudServer(t)

	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Applied 1 change(s).") // the zone

	if saved, _ := os.ReadFile(filepath.Join(dir, "futrou.json")); !strings.Contains(string(saved), `"records"`) || !strings.Contains(string(saved), "mail.example.com") {
		t.Fatalf("the deploy must not drop declared records from the config:\n%s", saved)
	}
	out, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertPlanLine(t, out, "record ")
	assertContains(t, out, "Applied 2 change(s).")
	zone := cloud.items["/v2/dns"][0]["id"].(string)
	if len(cloud.records[zone]) != 2 {
		t.Fatalf("records = %v", cloud.records[zone])
	}

	// a record changes, one is removed, one is added
	changed := strings.Replace(config, `"192.0.2.1"`, `"192.0.2.99"`, 1)
	changed = strings.Replace(changed, `,{"name":"@","type":"MX","value":"mail.example.com","ttl":300,"priority":10}`, `,{"name":"api","type":"A","value":"192.0.2.3","ttl":300}`, 1)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(changed), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertPlanLine(t, out, "record ")
	assertContains(t, out, "192.0.2.99")

	_, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	var values []string
	for _, r := range cloud.records[zone] {
		values = append(values, fmt.Sprint(r["name"], "=", r["value"]))
	}
	if strings.Join(values, ",") != "www=192.0.2.99,api=192.0.2.3" {
		t.Fatalf("records = %v", values)
	}
	out, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "No changes")
}

// ---- deploy and down with statico websites ----

const staticoProject = `{"workspace": "acme", "project": "demo", "region": "europe",
  "statico": {"docs": {"include": {"./dist": "./", "./dist/*.map": false}, "htmlToFolders": false, "fallbackFile": "/index.html", "fallbackStatus": 200}}}`

func TestDeployCreatesTheWebsiteAndUploadsItsFiles(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "i", "dist/a.js": "js", "dist/a.js.map": "m"})

	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertContains(t, out, "Create (1)")
	assertPlanLine(t, out, "include 2 files to upload")
	if strings.Contains(out, "Upload (") {
		t.Fatalf("there is no separate upload step in the plan:\n%s", out)
	}
	if len(fake.Staticos) != 0 {
		t.Fatal("a dry run created the website")
	}
	if _, err := os.Stat(".futrou"); err == nil {
		t.Fatal("a dry run stages nothing")
	}

	out, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "docs: version v1 is live (2 uploaded, 0 deleted, 0 unchanged)\n  Version published at: https://"+mock.PublicDomain(fake.Statico("docs")))
	assertPlanLine(t, ansi.ReplaceAllString(out, ""), "✓ Applied 1 change(s). + statico docs")
	assertContains(t, out, "Uploaded 2 files")
	if strings.Contains(out, "uploading a.js") {
		t.Fatalf("a file is shown without --debug:\n%s", out)
	}
	got := fake.ActiveFiles("docs")
	if len(got) != 2 || got["index.html"] != "i" || got["a.js"] != "js" {
		t.Fatalf("served = %v", got)
	}
	created := fake.Created[0]
	if created["projectId"] != "proj-1" || created["regionId"] != "reg-eu" {
		t.Fatalf("create body = %v", created)
	}
	for _, key := range []string{"include", "htmlToFolders", "fallbackFile", "fallbackStatus", "defaultFile", "redirects"} {
		if _, sent := created[key]; sent {
			t.Fatalf("version option %q was sent to the API with the website: %v", key, created)
		}
	}
	if v := fake.Statico("docs").Versions[0]; v.Extra["fallbackFile"] != "/index.html" || v.Extra["fallbackStatus"] != float64(200) {
		t.Fatalf("answers = %v", v.Extra)
	}
	if _, err := os.Stat(".futrou"); !os.IsNotExist(err) {
		t.Fatal(".futrou must be empty (and removed) after a deploy that worked")
	}
}

func TestDeployUploadsAgainOnlyWhenTheFilesChange(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	dir := writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "i"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)

	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "No changes")
	if len(fake.Statico("docs").Versions) != 1 {
		t.Fatal("a deploy of unchanged files created a version")
	}

	writeTree(t, dir, map[string]string{"dist/index.html": "changed", "dist/new.html": "n"})
	out, err = runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertContains(t, out, "Update (1)")
	assertPlanLine(t, out, "~ statico docs")
	assertPlanLine(t, out, "include 2 files to upload")
	if strings.Contains(out, "regionId") {
		t.Fatalf("only the files changed, not the website:\n%s", out)
	}
	_, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if got := fake.ActiveFiles("docs"); got["index.html"] != "changed" || got["new.html"] != "n" || len(fake.Statico("docs").Versions) != 2 {
		t.Fatalf("served = %v, versions = %d", got, len(fake.Statico("docs").Versions))
	}
}

func TestDeployChangesOfTheWebsiteAndOfItsFilesAreOneAction(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	dir := writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "i"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	config := `{"workspace": "acme", "project": "demo", "region": "europe", "statico": {"docs": {"public": false, "include": {"./dist": "./"}, "htmlToFolders": false}}}`
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTree(t, dir, map[string]string{"dist/index.html": "v2"})
	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Applied 1 change(s)")
	if fake.Statico("docs").Public || fake.ActiveFiles("docs")["index.html"] != "v2" {
		t.Fatalf("public = %v served = %v", fake.Statico("docs").Public, fake.ActiveFiles("docs"))
	}
}

func TestDeployChangedAnswersAloneMakeANewVersion(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	dir := writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "i"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	config := `{"workspace": "acme", "project": "demo", "region": "europe", "statico": {"docs": {"include": {"./dist": "./", "./dist/*.map": false}, "htmlToFolders": false,
		"fallbackFile": "/index.html", "fallbackStatus": 200, "redirects": [{"from": "/old", "to": "/new", "statusCode": 301}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertPlanLine(t, out, "redirects 1")
	_, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	redirects, _ := fake.Statico("docs").Versions[1].Extra["redirects"].([]interface{})
	if len(redirects) != 1 || len(fake.Statico("docs").Versions) != 2 {
		t.Fatalf("redirects = %v versions = %d", redirects, len(fake.Statico("docs").Versions))
	}
	out, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "No changes")
}

func TestDeployUsesTheRedirectsFileOfTheFolder(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "i", "dist/_redirects": "/old /new 301\n/blog/* /news/:splat\n"})
	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertPlanLine(t, out, "redirects 2")
	_, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if _, served := fake.ActiveFiles("docs")["_redirects"]; served {
		t.Fatal("_redirects must not be uploaded")
	}
	if redirects, _ := fake.Statico("docs").Versions[0].Extra["redirects"].([]interface{}); len(redirects) != 2 {
		t.Fatalf("redirects = %v", fake.Statico("docs").Versions[0].Extra)
	}
}

func TestDeployWarnsAboutRedirectLinesItCannotConvert(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "i", "dist/_redirects": "/a /b 200\n/c /d\n"})
	out, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	assertPlanLine(t, out, "warning _redirects line 1")
	assertPlanLine(t, out, "redirects 1")
}

func TestDeployIncludeRulesRunInTheOrderOfTheKeys(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	config := `{"workspace": "acme", "project": "demo", "statico": {"docs": {"htmlToFolders": false, "include": {
		"./src/index.js": true,
		"./src/public": "./",
		"./src/public/*.{js,css}": false,
		"./src/public/images/*.{jpg,webp}": true}}}}`
	writeStaticoProject(t, config, map[string]string{
		"src/index.js": "i", "src/public/app.js": "a", "src/public/style.css": "c", "src/public/logo.svg": "l",
		"src/public/images/a.jpg": "j", "src/public/images/b.png": "p"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	want := map[string]string{
		"src/index.js": "i", "logo.svg": "l", "images/a.jpg": "j", "images/b.png": "p", "src/public/images/a.jpg": "j",
	}
	if got := fake.ActiveFiles("docs"); !reflect.DeepEqual(got, want) {
		t.Fatalf("served = %v\nwant     %v", got, want)
	}
}

func TestDeployClearsWhatEarlierRunsLeftInFutrou(t *testing.T) {
	ts, _, _ := deployStaticoServer(t)
	dir := writeStaticoProject(t, `{"workspace": "acme", "project": "demo"}`, nil)
	writeTree(t, dir, map[string]string{".futrou/statico/old/v9/index.html": "stale", ".futrou/tmp/x": "x"})
	if err := os.WriteFile(filepath.Join(dir, ".futrou", ".gitignore"), []byte("*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runArgs(t, ts, "plan")
	assertNoError(t, err)
	entries, _ := os.ReadDir(filepath.Join(dir, ".futrou"))
	if len(entries) != 1 || entries[0].Name() != ".gitignore" {
		t.Fatalf(".futrou holds %v after a deploy; only the .gitignore may stay", entries)
	}
}

func TestDeployKeepsTheStagedFilesOfAFailedUploadUntilTheNextRun(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	dir := writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "v1"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)

	writeTree(t, dir, map[string]string{"dist/index.html": "v2"})
	_ = fake.Statico("docs")
	fake.FailWrites = 500
	_, err = runArgs(t, ts, "deploy", "--yes")
	assertError(t, err)
	if !strings.Contains(err.Error(), `upload statico "docs"`) || !strings.Contains(err.Error(), filepath.Join(".futrou", "statico", "docs", "v2")) {
		t.Fatalf("the error must say where the staged files are: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".futrou", "statico", "docs", "v2", "index.html")); err != nil || string(b) != "v2" {
		t.Fatalf("staged file = %q err = %v", b, err)
	}
	if fake.ActiveFiles("docs")["index.html"] != "v1" {
		t.Fatal("a failed upload changed what is served")
	}

	fake.FailWrites = 0
	_, err = runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if _, err := os.Stat(filepath.Join(dir, ".futrou")); !os.IsNotExist(err) {
		t.Fatal("the next run must clear the leftovers")
	}
	if fake.ActiveFiles("docs")["index.html"] != "v2" {
		t.Fatalf("served = %v", fake.ActiveFiles("docs"))
	}
}

func TestDeployResolvesIncludesRelativeToTheConfigFile(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	dir := writeStaticoProject(t, staticoProject, map[string]string{"site/dist/index.html": "i"})
	nested := filepath.Join(dir, "site")
	if err := os.Rename(filepath.Join(dir, "futrou.json"), filepath.Join(nested, "futrou.json")); err != nil {
		t.Fatal(err)
	}
	_, err := runArgs(t, ts, "deploy", "--yes", "-f", filepath.Join(nested, "futrou.json"))
	assertNoError(t, err)
	if got := fake.ActiveFiles("docs"); got["index.html"] != "i" {
		t.Fatalf("served = %v", got)
	}
}

func TestDeployNeverUploadsTheConfigFileOrFutrou(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	writeStaticoProject(t, `{"workspace": "acme", "project": "demo", "statico": {"docs": {"htmlToFolders": false}}}`, map[string]string{"index.html": "i", ".git/config": "g"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if got := fake.ActiveFiles("docs"); len(got) != 1 || got["index.html"] != "i" {
		t.Fatalf("served = %v", got)
	}
}

func TestDeployFailsBeforeTouchingTheAPIWhenFilesAreMissing(t *testing.T) {
	ts, c, fake := deployStaticoServer(t)
	writeStaticoProject(t, staticoProject, map[string]string{"other.txt": "x"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertError(t, err)
	if !strings.Contains(err.Error(), `statico "docs"`) || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("err = %v", err)
	}
	// the error explains the problem and what to do about it
	for _, want := range []string{"Nothing is at that path", "What to do:", "Build the website first", "relative to the config file"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q:\n%v", want, err)
		}
	}
	if len(c.mutations()) != 0 || len(fake.Staticos) != 0 {
		t.Fatalf("nothing may change when the files cannot be read: %v", c.mutations())
	}
}

func TestDeployValidatesStaticoConfigBeforeTheAPI(t *testing.T) {
	ts, c, _ := deployStaticoServer(t)
	for name, config := range map[string]string{
		"bad status":     `{"workspace": "acme", "project": "demo", "statico": {"a": {"defaultStatus": 204}}}`,
		"include string": `{"workspace": "acme", "project": "demo", "statico": {"a": {"include": "dist"}}}`,
		"include value":  `{"workspace": "acme", "project": "demo", "statico": {"a": {"include": {"./dist": 5}}}}`,
		"include escape": `{"workspace": "acme", "project": "demo", "statico": {"a": {"include": {"./dist": "../x"}}}}`,
		"redirect no to": `{"workspace": "acme", "project": "demo", "statico": {"a": {"redirects": [{"from": "/x"}]}}}`,
		"redirect from":  `{"workspace": "acme", "project": "demo", "statico": {"a": {"redirects": [{"from": "x", "to": "/y"}]}}}`,
		"duplicate":      `{"workspace": "acme", "project": "demo", "statico": [{"name": "a"}, {"name": "a"}]}`,
		"unknown type":   `{"workspace": "acme", "project": "demo", "statico": {"a": {"public": []}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			writeStaticoProject(t, config, map[string]string{"x": "x"})
			_, err := runArgs(t, ts, "deploy", "--yes")
			assertError(t, err)
			if len(c.mutations()) != 0 {
				t.Fatalf("the API was changed: %v", c.mutations())
			}
		})
	}
}

func TestDeployStaticoListFormAndDeletingARemovedWebsite(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	writeStaticoProject(t, `{"workspace": "acme", "project": "demo", "statico": [{"name": "docs", "htmlToFolders": false}]}`, map[string]string{"index.html": "i"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if got := fake.ActiveFiles("docs"); len(got) != 1 || got["index.html"] != "i" {
		t.Fatalf("served = %v", got)
	}

	if err := os.WriteFile("futrou.json", []byte(`{"workspace": "acme", "project": "demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertContains(t, out, "Delete (1)")
	if len(fake.Staticos) != 0 {
		t.Fatal("a website removed from the config was not deleted")
	}
}

func TestDeployCopiesPagesAsFolderIndexes(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	writeStaticoProject(t, `{"workspace": "acme", "project": "demo", "statico": {"docs": {}}}`, map[string]string{"index.html": "home", "about.html": "about", "blog/post.htm": "post"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	got := fake.ActiveFiles("docs")
	if got["about/index.html"] != "about" || got["blog/post/index.html"] != "post" || got["about.html"] != "about" || got["index.html"] != "home" {
		t.Fatalf("served = %v", got)
	}
}

func TestDownDeletesTheWebsites(t *testing.T) {
	ts, _, fake := deployStaticoServer(t)
	writeStaticoProject(t, staticoProject, map[string]string{"dist/index.html": "i"})
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	if len(fake.Staticos) != 1 {
		t.Fatal("setup: the website was not created")
	}
	_, err = runArgs(t, ts, "down", "--yes")
	assertNoError(t, err)
	if len(fake.Staticos) != 0 {
		t.Fatal("down left the website behind")
	}
}

// The printed plan (dry run, confirmation and result) and its JSON never show a
// secret value, from the top of the config or from a serverlet: only the mask.
func TestDeployNeverPrintsSecretValues(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	path := filepath.Join(dir, "futrou.json")
	config := func(project, serverlet string) string {
		return `{"workspace": "acme", "project": "demo", "region": "europe",
  "secrets": {"SENTRY": "` + project + `"},
  "serverlets": [
    {"name": "web", "image": "nginx:1", "cpu": 0.5, "secrets": {"TOKEN": "` + serverlet + `"}},
    {"name": "db", "image": "postgres:17", "cpu": 0.5}
  ]}`
	}
	write := func(project, serverlet string) {
		if err := os.WriteFile(path, []byte(config(project, serverlet)), 0644); err != nil {
			t.Fatal(err)
		}
	}
	const projectOne, serverletOne = "project-secret-one", "serverlet-secret-one"
	const projectTwo, serverletTwo = "project-secret-two", "serverlet-secret-two"
	ts, _ := newCloudServer(t)
	var all strings.Builder
	run := func(args ...string) string {
		t.Helper()
		out, err := runArgs(t, ts, args...)
		assertNoError(t, err)
		all.WriteString(out)
		return out
	}

	write(projectOne, serverletOne)
	out := run("plan")
	assertContains(t, out, "SENTRY=pr**************ne")
	assertContains(t, out, "TOKEN=se****************ne")
	run("deploy", "--yes")

	write(projectTwo, serverletTwo)
	out = run("plan")
	assertContains(t, out, "TOKEN=se****************ne -> se****************wo")
	assertContains(t, out, "SENTRY=pr**************ne -> pr**************wo")
	run("deploy", "--yes")
	run("plan", "--log-format", "json")

	for _, raw := range []string{projectOne, serverletOne, projectTwo, serverletTwo} {
		if strings.Contains(all.String(), raw) {
			t.Errorf("the output shows the secret %q:\n%s", raw, all.String())
		}
	}
}

func TestDeployRenamesAProjectByItsLockInsteadOfCreatingAnother(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	path := filepath.Join(dir, "futrou.json")
	if err := os.WriteFile(path, []byte(lifecycleConfigs["futrou.json"]), 0644); err != nil {
		t.Fatal(err)
	}
	ts, cloud := newCloudServer(t)
	_, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	lock, _ := os.ReadFile(path + ".lock")
	if !strings.Contains(string(lock), `"project": "demo"`) || !strings.Contains(string(lock), `"workspace": "acme"`) {
		t.Fatalf("the lock file must name the workspace and the project:\n%s", lock)
	}
	projects := len(cloud.items["/v2/projects"])

	// the project is renamed in the config
	renamed := strings.Replace(lifecycleConfigs["futrou.json"], `"project": "demo"`, `"project": "website"`, 1)
	if renamed == lifecycleConfigs["futrou.json"] {
		t.Fatal("the fixture does not name the project demo")
	}
	if err := os.WriteFile(path, []byte(renamed), 0644); err != nil {
		t.Fatal(err)
	}
	mark := len(cloud.mutations())
	out, err := runArgs(t, ts, "deploy", "--yes")
	assertNoError(t, err)
	assertPlanLine(t, ansi.ReplaceAllString(out, ""), "~ project website name demo → website")
	for _, call := range cloud.mutations()[mark:] {
		if strings.HasPrefix(call, "POST") || strings.HasPrefix(call, "DELETE") {
			t.Fatalf("a renamed project is a PATCH, got %v", cloud.mutations()[mark:])
		}
	}
	if len(cloud.items["/v2/projects"]) != projects {
		t.Fatalf("no project may be created: %v", cloud.items["/v2/projects"])
	}
	if names := cloud.named("/v2/projects"); strings.Join(names, ",") != "website" {
		t.Fatalf("projects = %v", names)
	}
	if lock, _ := os.ReadFile(path + ".lock"); !strings.Contains(string(lock), `"project": "website"`) {
		t.Fatalf("the lock file must follow the rename:\n%s", lock)
	}
}

func TestDeployExplainsAWorkspaceThatIsNotFound(t *testing.T) {
	dir := t.TempDir()
	withWorkingDirectory(t, dir)
	config := strings.Replace(lifecycleConfigs["futrou.json"], `"workspace": "acme"`, `"workspace": "idk"`, 1)
	if err := os.WriteFile(filepath.Join(dir, "futrou.json"), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}
	ts, _ := newCloudServer(t)
	_, err := runArgs(t, ts, "plan")
	if err == nil {
		t.Fatal("an unknown workspace must fail")
	}
	for _, want := range []string{`Failed to pull configuration from Futrou Cloud: workspace "idk" not found`, "Your workspaces: acme", "remove it to use your current workspace"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q:\n%v", want, err)
		}
	}
}
