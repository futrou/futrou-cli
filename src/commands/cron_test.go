package commands

import (
	"net/http"
	"strings"
	"testing"
)

const (
	cronTestID        = "00000000-0000-4000-8000-500000000123"
	cronTestWorkspace = "11111111-1111-1111-1111-111111111111"
	cronTestProject   = "22222222-2222-2222-2222-222222222222"
)

func fixtureCron() map[string]any {
	return map[string]any{
		"id":        cronTestID,
		"name":      "ping",
		"type":      "http",
		"method":    "GET",
		"url":       "https://example.com/health",
		"schedule":  "*/5 * * * *",
		"timeout":   20,
		"enabled":   true,
		"createdAt": "2026-01-01T00:00:00Z",
	}
}

func TestCronList(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/crons", respond(200, []interface{}{fixtureCron()}))

	out, err := runArgs(t, ts, "cron", "ls", "--workspace", cronTestWorkspace, "--project", cronTestProject)
	assertNoError(t, err)
	assertContains(t, out, cronTestID)
	assertContains(t, out, "ping")
	assertContains(t, out, "*/5 * * * *")
}

func TestCronList_legacyPluralName(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/crons", respond(200, []interface{}{fixtureCron()}))

	out, err := runArgs(t, ts, "crons", "list", "--workspace", cronTestWorkspace, "--project", cronTestProject)
	assertNoError(t, err)
	assertContains(t, out, "ping")
}

func TestCronList_requiresAuth(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgsNoAuth(t, ts, "cron", "ls")
	assertError(t, err)
}

func TestCronShow(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/crons/"+cronTestID, respond(200, fixtureCron()))

	out, err := runArgs(t, ts, "cron", "show", cronTestID)
	assertNoError(t, err)
	assertContains(t, out, "ping")
}

func TestCronShow_missingName(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "cron", "show")
	assertError(t, err)
}

func TestCronCreate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/crons", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureCron())(w, r)
	})

	out, err := runArgs(t, ts, "cron", "create", "ping",
		"--workspace", cronTestWorkspace, "--project", cronTestProject,
		"--schedule", "*/5 * * * *",
		"--url", "https://example.com/health",
		"--method", "get",
		"--header", "Authorization: Bearer abc",
		"--header", "X-Env:prod",
		"--body", `{"a":1}`,
		"--timeout", "30",
		"--region", "33333333-3333-3333-3333-333333333333",
	)
	assertNoError(t, err)
	assertContains(t, out, "created")

	if received["name"] != "ping" || received["schedule"] != "*/5 * * * *" || received["url"] != "https://example.com/health" {
		t.Errorf("name, schedule and url are sent: %v", received)
	}
	if received["method"] != "GET" {
		t.Errorf("the method is sent in capitals: %v", received["method"])
	}
	headers, _ := received["headers"].(map[string]interface{})
	if headers["Authorization"] != "Bearer abc" || headers["X-Env"] != "prod" {
		t.Errorf("headers are sent as a map: %v", received["headers"])
	}
	if received["body"] != `{"a":1}` || received["timeout"].(float64) != 30 || received["regionId"] != "33333333-3333-3333-3333-333333333333" {
		t.Errorf("body, timeout and region are sent: %v", received)
	}
	if received["workspaceId"] != cronTestWorkspace || received["projectId"] != cronTestProject {
		t.Errorf("a new cron is created in a workspace and project: %v", received)
	}
	if _, set := received["enabled"]; set {
		t.Errorf("enabled is left to Cloud when it is not given: %v", received["enabled"])
	}
}

// Cloud refuses a cron without a method, so the CLI sends the one --method names as its default.
func TestCronCreate_defaultsToHead(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/crons", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureCron())(w, r)
	})
	_, err := runArgs(t, ts, "cron", "create", "ping", "--schedule", "0 * * * *", "--url", "https://example.com")
	assertNoError(t, err)
	if received["method"] != "HEAD" {
		t.Errorf("method %v, want HEAD", received["method"])
	}
}

func TestCronCreate_several(t *testing.T) {
	ts := newTestServer(t)
	var names []string
	ts.on("POST", "/v2/crons", func(w http.ResponseWriter, r *http.Request) {
		var received map[string]interface{}
		decodeBody(r, &received)
		names = append(names, received["name"].(string))
		respond(201, fixtureCron())(w, r)
	})

	_, err := runArgs(t, ts, "cron", "create", "a", "b",
		"--workspace", cronTestWorkspace, "--project", cronTestProject,
		"--schedule", "0 * * * *", "--url", "https://example.com")
	assertNoError(t, err)
	if strings.Join(names, ",") != "a,b" {
		t.Errorf("one cron is created for every name: %v", names)
	}
}

func TestCronCreate_paused(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/crons", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureCron())(w, r)
	})

	_, err := runArgs(t, ts, "cron", "create", "ping",
		"--workspace", cronTestWorkspace, "--project", cronTestProject,
		"--schedule", "0 * * * *", "--url", "https://example.com", "--enabled=false")
	assertNoError(t, err)
	if received["enabled"] != false {
		t.Errorf("--enabled=false creates a paused cron: %v", received["enabled"])
	}
}

func TestCronCreate_needsScheduleAndURL(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "cron", "create", "ping", "--workspace", cronTestWorkspace, "--project", cronTestProject, "--url", "https://example.com")
	assertError(t, err)
	_, err = runArgs(t, ts, "cron", "create", "ping", "--workspace", cronTestWorkspace, "--project", cronTestProject, "--schedule", "0 * * * *")
	assertError(t, err)
}

func TestCronCreate_badHeader(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "cron", "create", "ping",
		"--workspace", cronTestWorkspace, "--project", cronTestProject,
		"--schedule", "0 * * * *", "--url", "https://example.com", "--header", "no-colon")
	assertError(t, err)
	assertContains(t, err.Error(), "Name: value")
}

func TestCronUpdate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("PATCH", "/v2/crons/"+cronTestID, func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(200, fixtureCron())(w, r)
	})

	out, err := runArgs(t, ts, "cron", "update", cronTestID, "--schedule", "0 3 * * *", "--timeout", "60", "--enabled=false")
	assertNoError(t, err)
	assertContains(t, out, "updated")
	if received["schedule"] != "0 3 * * *" || received["timeout"].(float64) != 60 || received["enabled"] != false {
		t.Errorf("only the given settings are sent: %v", received)
	}
	if _, set := received["url"]; set {
		t.Errorf("a setting that was not given is not sent: %v", received)
	}
}

func TestCronPauseAndResume(t *testing.T) {
	for verb, want := range map[string]bool{"pause": false, "resume": true} {
		ts := newTestServer(t)
		var received map[string]interface{}
		ts.on("PATCH", "/v2/crons/"+cronTestID, func(w http.ResponseWriter, r *http.Request) {
			decodeBody(r, &received)
			respond(200, fixtureCron())(w, r)
		})

		_, err := runArgs(t, ts, "cron", verb, cronTestID)
		assertNoError(t, err)
		if received["enabled"] != want {
			t.Errorf("%s sends enabled=%v, got %v", verb, want, received["enabled"])
		}
	}
}

func TestCronRm(t *testing.T) {
	ts := newTestServer(t)
	deleted := false
	ts.on("DELETE", "/v2/crons/"+cronTestID, func(w http.ResponseWriter, r *http.Request) {
		deleted = true
		respondEmpty(w, r)
	})

	_, err := runArgs(t, ts, "cron", "rm", cronTestID)
	assertNoError(t, err)
	if !deleted {
		t.Errorf("the cron is deleted")
	}
}

func TestCronMetrics(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/crons/"+cronTestID+"/metrics", respond(200, map[string]interface{}{"executions": 12}))

	out, err := runArgs(t, ts, "cron", "metrics", cronTestID)
	assertNoError(t, err)
	assertContains(t, out, "Executions:")
}

func TestCronLogs(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/crons/"+cronTestID+"/logs", respond(200, []interface{}{map[string]string{"message": "GET https://example.com 200 in 31ms"}}))

	out, err := runArgs(t, ts, "cron", "logs", "--live=false", cronTestID)
	assertNoError(t, err)
	assertContains(t, out, "200 in 31ms")
}

func TestCronLogs_tail(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/crons/"+cronTestID+"/logs/tail", respond(200, []interface{}{map[string]string{"message": "latest run"}}))

	out, err := runArgs(t, ts, "cron", "logs", "tail", cronTestID)
	assertNoError(t, err)
	assertContains(t, out, "latest run")
}
