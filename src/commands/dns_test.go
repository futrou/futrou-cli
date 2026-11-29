package commands

import (
	"net/http"
	"testing"
)

func TestDNSList(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns", respond(200, []interface{}{fixtureDNSZone()}))

	out, err := runArgs(t, ts, "dns", "list", "--workspace", "11111111-1111-1111-1111-111111111111", "--project", "22222222-2222-2222-2222-222222222222")
	assertNoError(t, err)
	assertContains(t, out, "00000000-0000-4000-8000-300000000789")
	assertContains(t, out, "example.com")
}

func TestDNSList_requiresAuth(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgsNoAuth(t, ts, "dns", "list")
	assertError(t, err)
}

func TestDNSGet(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000789", respond(200, fixtureDNSZone()))

	out, err := runArgs(t, ts, "dns", "get", "00000000-0000-4000-8000-300000000789")
	assertNoError(t, err)
	assertContains(t, out, "00000000-0000-4000-8000-300000000789")
}

func TestDNSGet_missingID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "get")
	assertError(t, err)
}

func TestDNSGet_apiError(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-800000000001", respond(404, fixtureAPIError("not found")))

	_, err := runArgs(t, ts, "dns", "get", "00000000-0000-4000-8000-800000000001")
	assertError(t, err)
}

func TestDNSCreate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/dns", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureDNSZone())(w, r)
	})

	out, err := runArgs(t, ts, "dns", "create", "--workspace", "11111111-1111-1111-1111-111111111111", "--project", "22222222-2222-2222-2222-222222222222", "--name", "example.com")
	assertNoError(t, err)
	assertContains(t, out, "created")
	if received["domain"] != "example.com" {
		t.Errorf("expected domain=example.com, got %v", received["domain"])
	}
	if received["workspaceId"] != "11111111-1111-1111-1111-111111111111" || received["projectId"] != "22222222-2222-2222-2222-222222222222" {
		t.Errorf("a new zone is created in a workspace and project: %v", received)
	}
}

func TestDNSCreate_requiresAuth(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgsNoAuth(t, ts, "dns", "create", "--workspace", "11111111-1111-1111-1111-111111111111", "--project", "22222222-2222-2222-2222-222222222222", "--name", "x.com")
	assertError(t, err)
}

func TestDNSUpdate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("PATCH", "/v2/dns/00000000-0000-4000-8000-300000000789", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(200, fixtureDNSZone())(w, r)
	})

	out, err := runArgs(t, ts, "dns", "update", "--name", "new.com", "00000000-0000-4000-8000-300000000789")
	assertNoError(t, err)
	assertContains(t, out, "updated")
	if received["name"] != "new.com" {
		t.Errorf("expected name=new.com, got %v", received["name"])
	}
}

func TestDNSUpdate_missingID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "update")
	assertError(t, err)
}

func TestDNSUpdate_noFields(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "update", "00000000-0000-4000-8000-300000000789")
	assertError(t, err)
}

func TestDNSDelete(t *testing.T) {
	ts := newTestServer(t)
	called := false
	ts.on("DELETE", "/v2/dns/00000000-0000-4000-8000-300000000789", func(w http.ResponseWriter, r *http.Request) {
		called = true
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "dns", "delete", "00000000-0000-4000-8000-300000000789")
	assertNoError(t, err)
	assertContains(t, out, "deleted")
	if !called {
		t.Error("DELETE was not called")
	}
}

func TestDNSDelete_missingID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "delete")
	assertError(t, err)
}

func TestDNSDelete_apiError(t *testing.T) {
	ts := newTestServer(t)
	ts.on("DELETE", "/v2/dns/00000000-0000-4000-8000-800000000001", respond(404, fixtureAPIError("not found")))

	_, err := runArgs(t, ts, "dns", "delete", "00000000-0000-4000-8000-800000000001")
	assertError(t, err)
}

func TestDNSLogs(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000789/logs", respond(200, []interface{}{map[string]string{"message": "query received"}}))

	out, err := runArgs(t, ts, "dns", "logs", "--live=false", "00000000-0000-4000-8000-300000000789")
	assertNoError(t, err)
	assertContains(t, out, "query received")
}

func TestDNSLogs_missingID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "logs")
	assertError(t, err)
}

func TestDNSLogs_withFlags(t *testing.T) {
	ts := newTestServer(t)
	var gotQuery string
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000789/logs", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		respond(200, []interface{}{})(w, r)
	})

	_, err := runArgs(t, ts, "dns", "logs", "--live=false", "--offset", "10", "--limit", "50", "--search", "error", "00000000-0000-4000-8000-300000000789")
	assertNoError(t, err)
	assertContains(t, gotQuery, "offset=10")
	assertContains(t, gotQuery, "limit=50")
	assertContains(t, gotQuery, "search=error")
}

func TestDNSLogsTail(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000789/logs/tail", respond(200, []interface{}{map[string]string{"message": "recent entry"}}))

	out, err := runArgs(t, ts, "dns", "logs", "tail", "00000000-0000-4000-8000-300000000789")
	assertNoError(t, err)
	assertContains(t, out, "recent entry")
}

func TestDNSLogsTail_missingID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "logs", "tail")
	assertError(t, err)
}

// --- DNS Records ---

func TestDNSRecordsList(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000789/records", respond(200, []interface{}{fixtureDNSRecord()}))

	out, err := runArgs(t, ts, "dns", "records", "list", "00000000-0000-4000-8000-300000000789")
	assertNoError(t, err)
	assertContains(t, out, "rec-001")
	assertContains(t, out, "1.2.3.4")
}

func TestDNSRecordsList_missingZoneID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "records", "list")
	assertError(t, err)
}

func TestDNSRecordsList_requiresAuth(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgsNoAuth(t, ts, "dns", "records", "list", "00000000-0000-4000-8000-300000000789")
	assertError(t, err)
}

func TestDNSRecordsGet(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns/00000000-0000-4000-8000-300000000789/records/rec-001", respond(200, fixtureDNSRecord()))

	out, err := runArgs(t, ts, "dns", "records", "get", "00000000-0000-4000-8000-300000000789", "rec-001")
	assertNoError(t, err)
	assertContains(t, out, "rec-001")
	assertContains(t, out, "1.2.3.4")
}

func TestDNSRecordsGet_missingArgs(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "records", "get", "00000000-0000-4000-8000-300000000789")
	assertError(t, err)
}

func TestDNSRecordsCreate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/dns/00000000-0000-4000-8000-300000000789/records", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureDNSRecord())(w, r)
	})

	out, err := runArgs(t, ts, "dns", "records", "create",
		"--name", "www",
		"--type", "A",
		"--value", "1.2.3.4",
		"--ttl", "600",
		"00000000-0000-4000-8000-300000000789",
	)
	assertNoError(t, err)
	assertContains(t, out, "created")

	if received["name"] != "www" {
		t.Errorf("expected name=www, got %v", received["name"])
	}
	if received["type"] != "A" {
		t.Errorf("expected type=A, got %v", received["type"])
	}
	if received["value"] != "1.2.3.4" {
		t.Errorf("expected value=1.2.3.4, got %v", received["value"])
	}
	if received["ttl"].(float64) != 600 {
		t.Errorf("expected ttl=600, got %v", received["ttl"])
	}
}

func TestDNSRecordsCreate_withPriority(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("POST", "/v2/dns/00000000-0000-4000-8000-300000000789/records", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(201, fixtureDNSRecord())(w, r)
	})

	_, err := runArgs(t, ts, "dns", "records", "create",
		"--name", "mail",
		"--type", "MX",
		"--value", "mail.example.com",
		"--priority", "10",
		"00000000-0000-4000-8000-300000000789",
	)
	assertNoError(t, err)
	if received["priority"].(float64) != 10 {
		t.Errorf("expected priority=10, got %v", received["priority"])
	}
}

func TestDNSRecordsCreate_missingZoneID(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "records", "create",
		"--name", "www", "--type", "A", "--value", "1.2.3.4")
	assertError(t, err)
}

func TestDNSRecordsUpdate(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("PATCH", "/v2/dns/00000000-0000-4000-8000-300000000789/records/rec-001", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(200, fixtureDNSRecord())(w, r)
	})

	out, err := runArgs(t, ts, "dns", "records", "update",
		"--value", "5.6.7.8",
		"00000000-0000-4000-8000-300000000789", "rec-001",
	)
	assertNoError(t, err)
	assertContains(t, out, "updated")
	if received["value"] != "5.6.7.8" {
		t.Errorf("expected value=5.6.7.8, got %v", received["value"])
	}
}

func TestDNSRecordsUpdate_missingArgs(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "records", "update", "00000000-0000-4000-8000-300000000789")
	assertError(t, err)
}

func TestDNSRecordsUpdate_noFields(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "records", "update", "00000000-0000-4000-8000-300000000789", "rec-001")
	assertError(t, err)
}

func TestDNSRecordsUpdate_ttl(t *testing.T) {
	ts := newTestServer(t)
	var received map[string]interface{}
	ts.on("PATCH", "/v2/dns/00000000-0000-4000-8000-300000000789/records/rec-001", func(w http.ResponseWriter, r *http.Request) {
		decodeBody(r, &received)
		respond(200, fixtureDNSRecord())(w, r)
	})

	_, err := runArgs(t, ts, "dns", "records", "update", "--ttl", "3600", "00000000-0000-4000-8000-300000000789", "rec-001")
	assertNoError(t, err)
	if received["ttl"].(float64) != 3600 {
		t.Errorf("expected ttl=3600, got %v", received["ttl"])
	}
}

func TestDNSRecordsDelete(t *testing.T) {
	ts := newTestServer(t)
	called := false
	ts.on("DELETE", "/v2/dns/00000000-0000-4000-8000-300000000789/records/rec-001", func(w http.ResponseWriter, r *http.Request) {
		called = true
		respondEmpty(w, r)
	})

	out, err := runArgs(t, ts, "dns", "records", "delete", "00000000-0000-4000-8000-300000000789", "rec-001")
	assertNoError(t, err)
	assertContains(t, out, "deleted")
	if !called {
		t.Error("DELETE was not called")
	}
}

func TestDNSRecordsDelete_missingArgs(t *testing.T) {
	ts := newTestServer(t)
	_, err := runArgs(t, ts, "dns", "records", "delete", "00000000-0000-4000-8000-300000000789")
	assertError(t, err)
}

func TestDNSRecordsDelete_apiError(t *testing.T) {
	ts := newTestServer(t)
	ts.on("DELETE", "/v2/dns/00000000-0000-4000-8000-300000000789/records/00000000-0000-4000-8000-800000000001", respond(404, fixtureAPIError("not found")))

	_, err := runArgs(t, ts, "dns", "records", "delete", "00000000-0000-4000-8000-300000000789", "00000000-0000-4000-8000-800000000001")
	assertError(t, err)
}

// The API names a zone by "domain"; the listing must show it (not an empty NAME).
func TestDNSListShowsTheDomainOfAZone(t *testing.T) {
	ts := newTestServer(t)
	ts.on("GET", "/v2/dns", respond(200, []interface{}{map[string]any{"id": "00000000-0000-4000-8000-300000000001", "domain": "zone.example.org", "createdAt": "2026-01-01T00:00:00Z"}}))
	out, err := runArgs(t, ts, "dns", "ls", "--workspace", "11111111-1111-1111-1111-111111111111", "--project", "22222222-2222-2222-2222-222222222222")
	assertNoError(t, err)
	assertContains(t, out, "zone.example.org")
}
