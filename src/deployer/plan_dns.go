package deployer

import (
	"encoding/json"
	"fmt"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/config"
	"strings"
)

// resolveDNSZoneID is the ID of the zone that desired declares, found by its domain.
func resolveDNSZoneID(client *apiclient.ApiClient, desired map[string]interface{}) (string, error) {
	var zones []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/dns", nil, &zones); err != nil {
		return "", fmt.Errorf("listing DNS zones: %w", err)
	}
	zone := findRemote(zones, desired, "domain")
	if zone == nil || stringValue(zone["id"]) == "" {
		return "", fmt.Errorf("DNS zone %q not found", itemName(desired, "domain"))
	}
	return stringValue(zone["id"]), nil
}

// planDNSRecords reconciles records separately from their zone. Records are
// intentionally not sent to the zone endpoint, because the API exposes them
// through /v2/dns/<zone>/records.
func planDNSRecords(client *apiclient.ApiClient, plan *Plan, desiredZone map[string]interface{}, zoneID string, locks map[string]string) error {
	desired, err := arrayMaps(desiredZone["records"])
	if err != nil {
		return fmt.Errorf("reading DNS records: %w", err)
	}
	var remote []map[string]interface{}
	if _, err := client.RequestInto("GET", "/v2/dns/"+zoneID+"/records", nil, &remote); err != nil {
		return fmt.Errorf("listing DNS records: %w", err)
	}
	matchedRemote := map[string]bool{}
	seen := map[string]int{}
	for index, record := range desired {
		name := itemName(desiredZone, "domain") + " / " + itemName(record, "name") + " " + stringValue(record["type"])
		lockKey := dnsRecordLockKey(itemName(desiredZone, "domain"), record, seen)
		available := make([]map[string]interface{}, 0, len(remote))
		for _, candidate := range remote {
			if !matchedRemote[stringValue(candidate["id"])] {
				available = append(available, candidate)
			}
		}
		var match map[string]interface{}
		if fingerprint := locks[lockKey]; fingerprint != "" {
			for _, candidate := range available {
				if config.LockHash(stringValue(candidate["id"])) == fingerprint {
					match = candidate
					break
				}
			}
		}
		if match == nil && len(locks) == 0 {
			match = findDNSRecord(available, desired, index, record)
		}
		if match == nil && len(locks) == 0 && index < len(remote) {
			match = remote[index]
		}
		if match != nil {
			matchedRemote[stringValue(match["id"])] = true
		}
		path := "/v2/dns/" + zoneID + "/records"
		payload := writablePayload(record)
		if match == nil {
			plan.Actions = append(plan.Actions, Action{Type: Create, Resource: "dns record", Name: name, Payload: payload, Path: path})
			continue
		}
		if changes := changedFields(payload, match); len(changes) > 0 {
			if stringValue(record["type"]) == "SOA" {
				delete(changes, "value")
			}
			if len(changes) == 0 {
				continue
			}
			plan.Actions = append(plan.Actions, Action{Type: Update, Resource: "dns record", Name: name, ID: stringValue(match["id"]), Changes: changes, Previous: previousFields(changes, match), Path: path})
		}
	}
	for _, record := range remote {
		if !matchedRemote[stringValue(record["id"])] && stringValue(record["id"]) != "" {
			name := itemName(desiredZone, "domain") + " / " + itemName(record, "name") + " " + stringValue(record["type"])
			plan.Actions = append(plan.Actions, Action{Type: Delete, Resource: "dns record", Name: name, ID: stringValue(record["id"]), Path: "/v2/dns/" + zoneID + "/records"})
		}
	}
	return nil
}

func dnsRecordLockKey(zone string, record map[string]interface{}, seen map[string]int) string {
	escape := func(value string) string { return strings.NewReplacer("\\", "\\\\", ".", "\\.").Replace(value) }
	key := "dns." + escape(zone) + ".records." + escape(stringValue(record["name"])) + "." + escape(stringValue(record["type"]))
	seen[key]++
	if seen[key] > 1 {
		key += fmt.Sprintf("[%d]", seen[key]-1)
	}
	return key
}

func previousFields(changes, remote map[string]interface{}) map[string]interface{} {
	previous := map[string]interface{}{}
	for key := range changes {
		previous[key] = remote[key]
	}
	return previous
}

func arrayMaps(value interface{}) ([]map[string]interface{}, error) {
	if value == nil {
		return nil, nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var result []map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func findDNSRecord(remote, desiredRecords []map[string]interface{}, index int, desired map[string]interface{}) map[string]interface{} {
	if id := stringValue(desired["id"]); id != "" {
		for _, item := range remote {
			if id == stringValue(item["id"]) {
				return item
			}
		}
	}
	// DNS allows duplicate name/type records (for example multiple A values).
	// Their declaration order is therefore the stable fallback identity.
	duplicates := 0
	for _, record := range desiredRecords {
		if itemName(record, "name") == itemName(desired, "name") && stringValue(record["type"]) == stringValue(desired["type"]) {
			duplicates++
		}
	}
	if duplicates > 1 && index < len(remote) {
		return remote[index]
	}
	for _, item := range remote {
		if itemName(item, "name") == itemName(desired, "name") && stringValue(item["type"]) == stringValue(desired["type"]) {
			return item
		}
	}
	return nil
}
