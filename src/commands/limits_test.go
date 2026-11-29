package commands

import (
	"strings"
	"testing"
)

func TestLimitsShowsTheLimitsOfTheDefaultWorkspace(t *testing.T) {
	ts := newTestServer(t)
	loggedInConfig(t, ts.URL, "11111111-1111-1111-1111-111111111111")
	ts.on("GET", "/v2/workspaces/11111111-1111-1111-1111-111111111111/limits", respond(200, map[string]any{"serverlets": 10, "storage": 5, "features": []any{"a"}}))
	ts.on("GET", "/v2/workspaces/11111111-1111-1111-1111-111111111111", respond(200, map[string]any{"name": "acme"}))
	out, err := captureRun([]string{"futrou", "--api-url", ts.URL, "limits"})
	assertNoError(t, err)
	assertContains(t, out, "Limits of workspace acme (used / limit):")
	assertContains(t, out, "Features")
	assertContains(t, out, `["a"]`)
}

func TestLimitsOfANamedWorkspace(t *testing.T) {
	ts, _ := newCloudServer(t)
	ts.on("GET", "/v2/workspaces/ws-1/limits", respond(200, map[string]any{"serverlets": 3}))
	out, err := runArgs(t, ts, "limits", "-w", "acme")
	assertNoError(t, err)
	assertContains(t, out, "Limits of workspace acme (used / limit):")
	assertContains(t, out, "Serverlets  3")
	_, err = runArgs(t, ts, "limits", "--workspace", "ghost")
	assertError(t, err)
}

func TestLimitsJSON(t *testing.T) {
	ts, _ := newCloudServer(t)
	ts.on("GET", "/v2/workspaces/ws-1/limits", respond(200, map[string]any{"serverlets": 3}))
	out, err := runArgs(t, ts, "--log-format", "json", "limits", "-w", "acme")
	assertNoError(t, err)
	assertContains(t, out, `\"serverlets\": 3`)
}

func TestLimitsReportsAnAPIFailure(t *testing.T) {
	ts, _ := newCloudServer(t)
	ts.on("GET", "/v2/workspaces/ws-1/limits", respond(403, map[string]any{"message": "Forbidden"}))
	_, err := runArgs(t, ts, "limits", "-w", "acme")
	assertError(t, err)
}

func TestLimitsTextIsReadable(t *testing.T) {
	if got := limitsText("acme", nil); got != "Limits of workspace acme: none\n" {
		t.Errorf("got %q", got)
	}
	got := limitsText("karto", map[string]any{
		"aiAgentSessionResetAt": "2026-11-29T03:45:47.341Z",
		"aiAgentTokensLimit":    5e+06, "aiAgentTokensUsed": 0.0,
		"aiAgentUsdLimit": 1.5, "aiAgentUsdUsed": 0.0,
		"apiTokensLimit": 1000.0, "apiTokensUsed": 13.0,
		"storageLimit": 50.0, "storagesUsed": 4.0,
		"usersLimit": 10.0, "usersUsed": 5.0,
		"serverletsLimit": 50.0, "serverletsUsed": 3.0,
	})
	collapsed := strings.Join(strings.Split(got, "\n"), "\n")
	for strings.Contains(collapsed, "  ") {
		collapsed = strings.ReplaceAll(collapsed, "  ", " ")
	}
	for _, want := range []string{
		"Limits of workspace karto (used / limit):",
		"AI agent tokens 0 / 5,000,000",
		"AI agent USD $0.00 / $1.50",
		"API tokens 13 / 1,000",
		"Storage 4 / 50",
		"Users 5 / 10",
		"Serverlets 3 / 50",
		"AI agent session reset at 2026-11-29 03:45 UTC",
	} {
		if !strings.Contains(collapsed, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "e+") || strings.Contains(got, "sLimit") || strings.Contains(got, "Used") {
		t.Errorf("raw names and exponents must not show:\n%s", got)
	}
}

func TestLimitHelpers(t *testing.T) {
	for in, want := range map[string]string{"aiAgentTokens": "AI agent tokens", "apiTokens": "API tokens", "dns": "DNS", "serverlets": "Serverlets", "storage": "Storage"} {
		if got := limitName(in); got != want {
			t.Errorf("limitName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[float64]string{0: "0", 999: "999", 1000: "1,000", 5e6: "5,000,000", 1234567.891: "1,234,567.89", 1.5: "1.5", -2500: "-2,500"} {
		if got := limitNumber("x", in); got != want {
			t.Errorf("limitNumber(%v) = %q, want %q", in, got, want)
		}
	}
	if got := limitNumber("aiAgentUsd", 12.5); got != "$12.50" {
		t.Errorf("money = %q", got)
	}
	if got := limitNumber("x", nil); got != "-" {
		t.Errorf("nil = %q", got)
	}
}

func TestWorkspaceCommandsAreGone(t *testing.T) {
	ts := newTestServer(t)
	for _, args := range [][]string{{"workspace", "ls"}, {"workspaces", "list"}, {"workspace", "user", "ls"}} {
		if _, err := runArgs(t, ts, args...); err == nil {
			t.Errorf("futrou %s must not exist any more", strings.Join(args, " "))
		}
	}
}
