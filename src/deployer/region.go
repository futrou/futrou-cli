package deployer

import (
	"fmt"
	"futrou-cli/src/apiclient"
	"strings"
)

// ResolveRegionID returns the ID of the region whose ID, name or display name
// equals region (names are matched case-insensitively).
func ResolveRegionID(client *apiclient.ApiClient, region string) (string, error) {
	var regions []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/regions", nil, &regions); err != nil {
		return "", fmt.Errorf("listing regions: %w", err)
	}
	var names []string
	for _, item := range regions {
		id := stringValue(item["id"])
		if id == region {
			return id, nil
		}
		for _, key := range []string{"name", "displayName"} {
			if name := stringValue(item[key]); name != "" {
				if strings.EqualFold(name, region) {
					return id, nil
				}
			}
		}
		if name := stringValue(item["name"]); name != "" {
			names = append(names, name)
		}
	}
	return "", fmt.Errorf("region %q not found (available: %s)", region, strings.Join(names, ", "))
}

// applyRegion sets regionId on every item that does not choose its own.
func applyRegion(items []map[string]interface{}, regionID string) {
	for _, item := range items {
		if stringValue(item["regionId"]) == "" {
			item["regionId"] = regionID
		}
	}
}
