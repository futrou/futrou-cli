package commands

import (
	"strings"
	"testing"
)

func TestSingularNamesAndHiddenPlurals(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets", respond(200, []interface{}{}))
	ts.on("GET", "/v2/proxies", respond(200, []interface{}{}))
	for _, args := range [][]string{{"serverlet", "ls"}, {"serverlets", "ls"}, {"serverlet", "list"}, {"proxy", "ls"}, {"proxies", "list"}} {
		if _, err := runArgs(t, ts, append(args, "--workspace", "11111111-1111-1111-1111-111111111111", "--project", "22222222-2222-2222-2222-222222222222")...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	out, _ := runArgs(t, ts, "--help")
	if strings.Contains(out, "\n   serverlets") || strings.Contains(out, "\n   proxies") {
		t.Fatalf("plural aliases should be hidden:\n%s", out)
	}
}

func TestShowIsCanonicalWithGetAndInspectAliases(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/serverlets/00000000-0000-4000-8000-100000000001", respond(200, map[string]any{"id": "00000000-0000-4000-8000-100000000001", "name": "web-detail"}))
	ts.on("GET", "/v2/networks/00000000-0000-4000-8000-200000000001", respond(200, map[string]any{"id": "00000000-0000-4000-8000-200000000001", "name": "net-detail"}))
	ts.on("GET", "/v2/servers/00000000-0000-4000-8000-600000000001", respond(200, map[string]any{"id": "00000000-0000-4000-8000-600000000001", "name": "srv-detail"}))
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000099/records/r-1", respond(200, map[string]any{"id": "r-1", "name": "rec-detail"}))

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"serverlet", "show", "00000000-0000-4000-8000-100000000001"}, "web-detail"},
		{[]string{"serverlet", "inspect", "00000000-0000-4000-8000-100000000001"}, "web-detail"},
		{[]string{"serverlet", "get", "00000000-0000-4000-8000-100000000001"}, "web-detail"},
		{[]string{"serverlets", "inspect", "00000000-0000-4000-8000-100000000001"}, "web-detail"},
		{[]string{"network", "show", "00000000-0000-4000-8000-200000000001"}, "net-detail"},
		{[]string{"network", "inspect", "00000000-0000-4000-8000-200000000001"}, "net-detail"},
		{[]string{"server", "show", "00000000-0000-4000-8000-600000000001"}, "srv-detail"},
		{[]string{"server", "inspect", "00000000-0000-4000-8000-600000000001"}, "srv-detail"},
		{[]string{"dns", "record", "show", "00000000-0000-4000-8000-300000000099", "r-1"}, "rec-detail"},
		{[]string{"dns", "record", "inspect", "00000000-0000-4000-8000-300000000099", "r-1"}, "rec-detail"},
	} {
		out, err := runArgs(t, ts, c.args...)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		assertContains(t, out, c.want)
	}

	out, _ := runArgs(t, ts, "serverlet", "--help")
	assertContains(t, out, "show")
	if strings.Contains(out, "\n   get") || strings.Contains(out, "\n   inspect") {
		t.Fatalf("get and inspect should be hidden aliases:\n%s", out)
	}
}
