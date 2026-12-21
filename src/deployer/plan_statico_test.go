package deployer

import (
	"reflect"
	"strings"
	"testing"
)

func TestOnlyKeysKeepsTheFieldsOfTheWebsiteNotItsVersionSettings(t *testing.T) {
	payload := onlyKeys(map[string]interface{}{
		"name": "docs", "public": true, "regionId": "r", "projectId": "p", "workspaceId": "w",
		"include": map[string]interface{}{"x": true}, "htmlToFolders": false, "defaultFile": "/i", "defaultStatus": 200,
		"fallbackFile": "/f", "fallbackStatus": 404, "redirects": []interface{}{},
	}, staticoWebsiteKeys)
	want := map[string]interface{}{"name": "docs", "public": true, "regionId": "r", "projectId": "p", "workspaceId": "w"}
	if !reflect.DeepEqual(payload, want) {
		t.Fatalf("payload = %v", payload)
	}
	if got := onlyKeys(map[string]interface{}{"include": 1}, staticoWebsiteKeys); len(got) != 0 {
		t.Fatalf("payload = %v", got)
	}
}

func TestStaticoIsADeployedResourceTornDownBeforeServerlets(t *testing.T) {
	found := false
	for _, spec := range resources {
		if spec.resource == "statico" {
			found = true
			if spec.path != "/v2/staticos" || spec.nameKey != "name" || !spec.regional {
				t.Fatalf("spec = %+v", spec)
			}
		}
	}
	if !found || lockGroup("statico") != "statico" {
		t.Fatal("statico is not a deployed resource")
	}
	if order := strings.Join(teardownOrder, ","); !strings.Contains(order, "proxy,statico,serverlet") {
		t.Fatalf("teardown order = %s", order)
	}
}
