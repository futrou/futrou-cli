package deployer

import (
	"encoding/json"
	"fmt"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildPlanDNSRecordsUpdateCreateAndDelete(t *testing.T) {
	zones := []map[string]interface{}{{"id": "dz-1", "domain": "example.com", "name": "example.com", "ttl": 0, "priority": 0}}
	for name, tc := range map[string]struct {
		remote  []map[string]interface{}
		desired []config.DNSRecordConfig
		want    map[ActionType]int
	}{
		"more desired than remote creates": {
			remote:  []map[string]interface{}{{"id": "r-1", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0}},
			desired: []config.DNSRecordConfig{{Name: "www", Type: "A", Value: "192.0.2.2", TTL: 300}, {Name: "api", Type: "A", Value: "192.0.2.3", TTL: 300}},
			want:    map[ActionType]int{Update: 1, Create: 1},
		},
		"fewer desired than remote deletes": {
			remote: []map[string]interface{}{
				{"id": "r-1", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0},
				{"id": "r-2", "name": "old", "type": "A", "value": "192.0.2.9", "ttl": 300, "priority": 0},
			},
			desired: []config.DNSRecordConfig{{Name: "www", Type: "A", Value: "192.0.2.1", TTL: 300}},
			want:    map[ActionType]int{Delete: 1},
		},
		"identical records need no changes": {
			remote:  []map[string]interface{}{{"id": "r-1", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0}},
			desired: []config.DNSRecordConfig{{Name: "www", Type: "A", Value: "192.0.2.1", TTL: 300}},
			want:    map[ActionType]int{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ts := routedServer(t, map[string]interface{}{"/v2/dns": zones, "/v2/dns/dz-1/records": tc.remote})
			defer ts.Close()
			cfg := &config.Config{DNS: []config.DNSConfig{{Domain: "example.com", Name: "example.com", Records: tc.desired}}}
			plan, err := BuildPlan(apiclient.NewApiClientWithToken(ts.URL, "token"), cfg, false)
			if err != nil {
				t.Fatal(err)
			}
			counts := map[ActionType]int{}
			for _, action := range plan.Actions {
				if action.Resource == "dns record" {
					counts[action.Type]++
				}
			}
			for kind, n := range tc.want {
				if counts[kind] != n {
					t.Errorf("%s actions = %d, want %d (%#v)", kind, counts[kind], n, plan.Actions)
				}
			}
			if len(counts) != len(tc.want) {
				t.Errorf("unexpected record actions: %v, want %v", counts, tc.want)
			}
		})
	}
}

func TestApplyResolvesDNSRecordIDsByNameAndType(t *testing.T) {
	var calls []recordedCall
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, recordedCall{r.Method, r.URL.Path})
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			json.NewEncoder(w).Encode([]map[string]string{{"id": "r-mx", "name": "@", "type": "MX"}, {"id": "r-a", "name": "@", "type": "A"}})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{})
	}))
	defer ts.Close()
	plan := &Plan{Actions: []Action{{Type: Delete, Resource: "dns record", Name: "example.com / @ A", Path: "/v2/dns/dz-1/records"}}}
	if err := Apply(apiclient.NewApiClientWithToken(ts.URL, "token"), plan); err != nil {
		t.Fatal(err)
	}
	if last := calls[len(calls)-1]; last != (recordedCall{"DELETE", "/v2/dns/dz-1/records/r-a"}) {
		t.Fatalf("calls = %v", calls)
	}
}

func TestPlanApplyDNSZoneThenRecords(t *testing.T) {
	f := projectFake(t)
	cfg := fullConfig()
	cfg.Networks, cfg.Storages, cfg.Serverlets, cfg.Proxies, cfg.Crons = nil, nil, nil, nil, nil
	// A zone that does not exist yet is created without its records; the
	// records are planned by the next deploy, once the zone has an ID.
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil || len(plan.Actions) != 1 || plan.Actions[0].Resource != "dns zone" || plan.Actions[0].Type != Create {
		t.Fatalf("first plan = %v, %v", actionKinds(plan), err)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	plan, err = BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := actionKinds(plan); len(got) != 2 || !strings.HasPrefix(got[0], "create dns record") {
		t.Fatalf("records plan = %v", got)
	}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	zoneID := f.collections["/v2/dns"][0]["id"].(string)
	if len(f.records[zoneID]) != 2 {
		t.Fatalf("records after apply = %v", f.records[zoneID])
	}
	again, err := BuildPlan(f.client(), cfg, false)
	if err != nil || len(again.Actions) != 0 {
		t.Fatalf("second plan must be empty: %v, %v", actionKinds(again), err)
	}
}

func TestApplyDNSRecordsThroughTheRecordsEndpoint(t *testing.T) {
	f := newFakeAPI(t)
	f.seed("/v2/dns", map[string]interface{}{"id": "z-1", "domain": "example.com", "name": "example.com"})
	f.seedRecord("z-1", map[string]interface{}{"id": "r-old", "name": "old", "type": "A", "value": "192.0.2.9", "ttl": 300})
	f.seedRecord("z-1", map[string]interface{}{"id": "r-www", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300})
	path := "/v2/dns/z-1/records"
	plan := &Plan{Actions: []Action{
		{Type: Create, Resource: "dns record", Name: "example.com / api A", Payload: map[string]interface{}{"name": "api", "type": "A", "value": "192.0.2.2", "ttl": 300}, Path: path},
		{Type: Update, Resource: "dns record", Name: "example.com / www A", ID: "r-www", Changes: map[string]interface{}{"value": "192.0.2.5"}, Path: path},
		{Type: Delete, Resource: "dns record", Name: "example.com / old A", Path: path},
	}}
	if err := Apply(f.client(), plan); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range f.records["z-1"] {
		names = append(names, fmt.Sprintf("%v=%v", r["name"], r["value"]))
	}
	if strings.Join(names, ",") != "www=192.0.2.5,api=192.0.2.2" {
		t.Fatalf("records = %v", names)
	}
}

// dnsFake is a fake API that knows the workspace "acme", the one the DNS configs below declare.
func dnsFake(t *testing.T) *fakeAPI {
	f := newFakeAPI(t)
	f.seed("/v2/workspaces", map[string]interface{}{"id": "ws-1", "name": "acme"})
	return f
}

func TestPlanDNSRecordsEdgeCases(t *testing.T) {
	zoneCfg := func(records ...config.DNSRecordConfig) *config.Config {
		return &config.Config{Workspace: "acme", DNS: []config.DNSConfig{{Domain: "example.com", Name: "example.com", Records: records}}}
	}
	zone := map[string]interface{}{"id": "z-1", "domain": "example.com", "name": "example.com", "ttl": 0, "priority": 0}
	t.Run("duplicate name and type match by declaration order", func(t *testing.T) {
		f := dnsFake(t)
		f.seed("/v2/dns", zone)
		f.seedRecord("z-1", map[string]interface{}{"id": "a1", "name": "@", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0})
		f.seedRecord("z-1", map[string]interface{}{"id": "a2", "name": "@", "type": "A", "value": "192.0.2.2", "ttl": 300, "priority": 0})
		plan, err := BuildPlan(f.client(), zoneCfg(
			config.DNSRecordConfig{Name: "@", Type: "A", Value: "192.0.2.1", TTL: 300},
			config.DNSRecordConfig{Name: "@", Type: "A", Value: "192.0.2.7", TTL: 300},
		), false)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Actions) != 1 || plan.Actions[0].ID != "a2" || plan.Actions[0].Changes["value"] != "192.0.2.7" {
			t.Fatalf("plan = %#v", plan.Actions)
		}
	})
	t.Run("SOA value is managed by the provider", func(t *testing.T) {
		f := dnsFake(t)
		f.seed("/v2/dns", zone)
		f.seedRecord("z-1", map[string]interface{}{"id": "soa", "name": "@", "type": "SOA", "value": "ns1 admin 7", "ttl": 3600, "priority": 0})
		plan, err := BuildPlan(f.client(), zoneCfg(config.DNSRecordConfig{Name: "@", Type: "SOA", Value: "ns1 admin 1", TTL: 3600}), false)
		if err != nil || len(plan.Actions) != 0 {
			t.Fatalf("an SOA serial change is not a plan: %v, %v", actionKinds(plan), err)
		}
		plan, _ = BuildPlan(f.client(), zoneCfg(config.DNSRecordConfig{Name: "@", Type: "SOA", Value: "ns1 admin 1", TTL: 60}), false)
		if len(plan.Actions) != 1 || plan.Actions[0].Changes["ttl"] == nil || plan.Actions[0].Changes["value"] != nil {
			t.Fatalf("other SOA fields still update: %#v", plan.Actions)
		}
	})
	t.Run("locks pair records with their remote ids", func(t *testing.T) {
		f := dnsFake(t)
		f.seed("/v2/dns", zone)
		f.seedRecord("z-1", map[string]interface{}{"id": "rid", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0})
		cfg := zoneCfg(config.DNSRecordConfig{Name: "www", Type: "A", Value: "192.0.2.2", TTL: 300})
		cfg.Locks = map[string]string{"dns.example\\.com.records.www.A": config.LockHash("rid")}
		plan, err := BuildPlan(f.client(), cfg, false)
		if err != nil || len(plan.Actions) != 1 || plan.Actions[0].ID != "rid" || plan.Actions[0].Type != Update {
			t.Fatalf("plan = %#v, %v", plan.Actions, err)
		}
	})
	t.Run("an unmatched lock never adopts another record", func(t *testing.T) {
		f := dnsFake(t)
		f.seed("/v2/dns", zone)
		f.seedRecord("z-1", map[string]interface{}{"id": "rid", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0})
		cfg := zoneCfg(config.DNSRecordConfig{Name: "www", Type: "A", Value: "192.0.2.1", TTL: 300})
		cfg.Locks = map[string]string{"dns.example\\.com.records.www.A": config.LockHash("someone-else")}
		plan, _ := BuildPlan(f.client(), cfg, false)
		if got := strings.Join(actionKinds(plan), "|"); got != "create dns record example.com / www A|delete dns record example.com / www A" {
			t.Fatalf("plan = %s", got)
		}
	})
	t.Run("errors", func(t *testing.T) {
		f := dnsFake(t)
		f.seed("/v2/dns", zone)
		f.fail("GET", "/v2/dns/z-1/records", 500)
		if _, err := BuildPlan(f.client(), zoneCfg(config.DNSRecordConfig{Name: "a", Type: "A", Value: "1.1.1.1"}), false); err == nil || !strings.Contains(err.Error(), "listing DNS records") {
			t.Fatalf("error = %v", err)
		}
		g := dnsFake(t)
		g.seed("/v2/dns", zone)
		g.fail("GET", "/v2/dns", 500)
		if _, err := BuildPlan(g.client(), zoneCfg(), false); err == nil {
			t.Fatal("a failing zone listing must fail the plan")
		}
		if _, err := resolveDNSZoneID(f.client(), map[string]interface{}{"domain": "missing.example"}, &planWorkspace{client: f.client(), cfg: &config.Config{Workspace: "acme"}}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("error = %v", err)
		}
		if _, err := resolveDNSZoneID(g.client(), map[string]interface{}{"domain": "example.com"}, &planWorkspace{client: g.client(), cfg: &config.Config{Workspace: "acme"}}); err == nil || !strings.Contains(err.Error(), "listing DNS zones") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestDNSRecordLockKeyEscapesAndNumbersDuplicates(t *testing.T) {
	seen := map[string]int{}
	rec := map[string]interface{}{"name": "a.b", "type": "TXT"}
	if got := dnsRecordLockKey("example.com", rec, seen); got != `dns.example\.com.records.a\.b.TXT` {
		t.Fatalf("key = %s", got)
	}
	if got := dnsRecordLockKey("example.com", rec, seen); got != `dns.example\.com.records.a\.b.TXT[1]` {
		t.Fatalf("second key = %s", got)
	}
	if got := dnsRecordLockKey("example.com", rec, seen); !strings.HasSuffix(got, "[2]") {
		t.Fatalf("third key = %s", got)
	}
}

func TestFindDNSRecord(t *testing.T) {
	remote := []map[string]interface{}{{"id": "1", "name": "www", "type": "A"}, {"id": "2", "name": "www", "type": "A"}, {"id": "3", "name": "mx", "type": "MX"}}
	desired := []map[string]interface{}{{"name": "www", "type": "A"}, {"name": "www", "type": "A"}, {"name": "mx", "type": "MX"}}
	if got := findDNSRecord(remote, desired, 0, map[string]interface{}{"id": "3", "name": "x", "type": "A"}); got["id"] != "3" {
		t.Fatalf("by id = %v", got)
	}
	if got := findDNSRecord(remote, desired, 1, desired[1]); got["id"] != "2" {
		t.Fatalf("duplicates match by index = %v", got)
	}
	if got := findDNSRecord(remote, desired, 2, desired[2]); got["id"] != "3" {
		t.Fatalf("unique by name and type = %v", got)
	}
	if got := findDNSRecord(remote, desired, 0, map[string]interface{}{"name": "none", "type": "A"}); got != nil {
		t.Fatalf("no match = %v", got)
	}
}

// The API refuses a zone list that names no workspace; the lookup of a zone before its
// records are planned must send the plan's workspace like every other listing.
func TestResolveDNSZoneIDListsInTheWorkspace(t *testing.T) {
	f := dnsFake(t)
	f.seed("/v2/dns", map[string]interface{}{"id": "z-1", "domain": "example.com", "workspaceId": "ws-1"})
	w := &planWorkspace{client: f.client(), cfg: &config.Config{Workspace: "acme"}}
	id, err := resolveDNSZoneID(f.client(), map[string]interface{}{"domain": "example.com"}, w)
	if err != nil || id != "z-1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	none := &planWorkspace{client: f.client(), cfg: &config.Config{}}
	if _, err := resolveDNSZoneID(f.client(), map[string]interface{}{"domain": "example.com"}, none); err == nil || !strings.Contains(err.Error(), "workspaceId") {
		t.Fatalf("a list without a workspace must be refused like the real API, got %v", err)
	}
}

// The API refuses to delete the SOA record of a zone, so an undeclared one is left alone.
func TestPlanDNSRecordsNeverDeletesTheSOARecord(t *testing.T) {
	f := dnsFake(t)
	f.seed("/v2/dns", map[string]interface{}{"id": "z-1", "domain": "example.com", "name": "example.com", "ttl": 0, "priority": 0, "workspaceId": "ws-1"})
	f.seedRecord("z-1", map[string]interface{}{"id": "soa", "name": "@", "type": "SOA", "value": "ns1 admin 1 2 3 4 5", "ttl": 300, "priority": 0})
	f.seedRecord("z-1", map[string]interface{}{"id": "old", "name": "old", "type": "A", "value": "192.0.2.9", "ttl": 300, "priority": 0})
	f.seedRecord("z-1", map[string]interface{}{"id": "keep", "name": "www", "type": "A", "value": "192.0.2.1", "ttl": 300, "priority": 0})
	cfg := &config.Config{Workspace: "acme", DNS: []config.DNSConfig{{Domain: "example.com", Name: "example.com", Records: []config.DNSRecordConfig{{Name: "www", Type: "A", Value: "192.0.2.1", TTL: 300}}}}}
	plan, err := BuildPlan(f.client(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range plan.Actions {
		if action.Type == Delete && strings.Contains(action.Name, "SOA") {
			t.Fatalf("the SOA record must not be deleted: %v", actionKinds(plan))
		}
	}
	if got := strings.Join(actionKinds(plan), "|"); !strings.Contains(got, "delete dns record example.com / old A") {
		t.Fatalf("other undeclared records are still deleted, got %s", got)
	}
}

// Records are the config's only when it lists them; Cloud's own name servers and ownership record stay.
func TestPlanDNSRecordsNeverRemovesWhatCloudCreated(t *testing.T) {
	remote := []map[string]interface{}{
		{"id": "ns", "name": "@", "type": "NS", "value": "ns.futrou.com", "ttl": 300},
		{"id": "own", "name": "_futrou", "type": "TXT", "value": "ws-1", "ttl": 300},
		{"id": "old", "name": "old", "type": "A", "value": "192.0.2.9", "ttl": 300},
	}
	routes := map[string]interface{}{"/v2/dns/z-1/records": remote}
	ts := routedServer(t, routes)
	defer ts.Close()
	client := apiclient.NewApiClientWithToken(ts.URL, "t")
	plan := &Plan{}
	if err := planDNSRecords(client, plan, map[string]interface{}{"domain": "example.com"}, "z-1", nil); err != nil || len(plan.Actions) != 0 {
		t.Fatalf("a zone without records: %v, %v", plan.Actions, err)
	}
	zone := map[string]interface{}{"domain": "example.com", "records": []interface{}{
		map[string]interface{}{"name": "www", "type": "A", "value": "192.0.2.1"},
	}}
	if err := planDNSRecords(client, plan, zone, "z-1", nil); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, a := range plan.Actions {
		got = append(got, string(a.Type)+" "+a.ID+" "+a.Name)
	}
	// the config's record takes the place of the one it no longer lists
	if len(plan.Actions) != 1 || plan.Actions[0].ID != "old" {
		t.Fatalf("actions = %v", got)
	}
	for _, a := range plan.Actions {
		if a.ID == "ns" || a.ID == "own" {
			t.Fatalf("Cloud's record is changed: %v", got)
		}
	}
}
