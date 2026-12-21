package deployer

import "futrou-cli/src/validators"

// orderByNeeds sorts serverlets so that every serverlet comes after the ones
// it needs ("db" or "db:healthy" entries); with reverse it comes before them,
// which is the order for deleting. Serverlets that do not depend on each
// other keep their relative order, and unknown or cyclic needs are ignored
// (the config validator rejects them before a deploy gets here).
func orderByNeeds(items []map[string]interface{}, reverse bool) []map[string]interface{} {
	byName := map[string]int{}
	for i, item := range items {
		byName[stringValue(item["name"])] = i
	}
	ordered := make([]map[string]interface{}, 0, len(items))
	state := make([]int, len(items)) // 1 = visiting, 2 = done
	var visit func(i int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		needs, _ := items[i]["needs"].([]interface{})
		for _, entry := range needs {
			text, _ := entry.(string)
			name, _, err := validators.ParseNeed(text)
			if err != nil {
				continue
			}
			if j, ok := byName[name]; ok {
				visit(j)
			}
		}
		state[i] = 2
		ordered = append(ordered, items[i])
	}
	for i := range items {
		visit(i)
	}
	if reverse {
		for l, r := 0, len(ordered)-1; l < r; l, r = l+1, r-1 {
			ordered[l], ordered[r] = ordered[r], ordered[l]
		}
	}
	return ordered
}
