package commands

import (
	"fmt"
	"futrou-cli/src/apiclient"
	"futrou-cli/src/utils"
	"math"
	"net/url"
	"sort"
	"strconv"
	"sync"

	"github.com/urfave/cli/v2"
)

// storageSizeField is the "size" of a storage from --size: GB, or with a unit.
func storageSizeField(c *cli.Context) (map[string]interface{}, error) {
	fields := map[string]interface{}{}
	if c.IsSet("size") {
		size, err := utils.ParseStorageGB(c.String("size"))
		if err != nil {
			return nil, fmt.Errorf("--size: %w", err)
		}
		fields["size"] = size
	}
	return fields, nil
}

// withStorageUsage adds "usage", how much of a storage is used ("1.2 GiB (8%)"), to
// every row of a listing. The list does not carry it: it is the latest sample in the
// metrics of each storage, read with a few requests at a time. A storage whose
// metrics cannot be read shows "-".
func withStorageUsage(client *apiclient.ApiClient, rows []interface{}) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, row := range rows {
		storage, ok := row.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := storage["id"].(string)
		if id == "" {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			var metrics map[string]interface{}
			if _, err := client.RequestInto("GET", "/v2/storages/"+url.PathEscape(id)+"/metrics", nil, &metrics); err == nil {
				if usage, ok := storageUsage(metrics); ok {
					storage["usage"] = usage
				}
			}
		}()
	}
	wg.Wait()
}

// storageUsage reads the used and total bytes of the latest sample from the
// metrics of a storage, which are either the sample itself or one per window
// ("sizeBytes" and "availableBytes" in each).
func storageUsage(metrics map[string]interface{}) (string, bool) {
	candidates := []map[string]interface{}{metrics}
	windows := make([]string, 0, len(metrics))
	for name := range metrics {
		windows = append(windows, name)
	}
	sort.Strings(windows)
	for _, name := range windows {
		if window, ok := metrics[name].(map[string]interface{}); ok {
			candidates = append(candidates, window)
		}
	}
	for _, candidate := range candidates {
		size, sizeOK := candidate["sizeBytes"].(float64)
		available, availableOK := candidate["availableBytes"].(float64)
		if !sizeOK || !availableOK || size <= 0 {
			continue
		}
		used := max(size-available, 0)
		return fmt.Sprintf("%s (%d%%)", sizeInGB(used), int(math.Round(used/size*100))), true
	}
	return "", false
}

// sizeInGB writes a number of bytes as "1.2 GiB", or in MiB below one gibibyte.
func sizeInGB(bytes float64) string {
	const mb, gb = 1 << 20, 1 << 30
	switch {
	case bytes >= gb:
		return trimFloat1(bytes/gb) + " GiB"
	case bytes >= mb:
		return trimFloat1(bytes/mb) + " MiB"
	case bytes > 0:
		return "<1 MiB"
	}
	return "0 GiB"
}

func trimFloat1(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}
