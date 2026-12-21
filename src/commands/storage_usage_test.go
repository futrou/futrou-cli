package commands

import (
	"strings"
	"testing"
)

func TestStorageUsageReadsTheLatestSample(t *testing.T) {
	const gb = float64(1 << 30)
	for name, tc := range map[string]struct {
		metrics map[string]any
		want    string
		ok      bool
	}{
		"the sample itself":    {map[string]any{"sizeBytes": 15 * gb, "availableBytes": 10 * gb}, "5 GiB (33%)", true},
		"one per window":       {map[string]any{"1h": map[string]any{"sizeBytes": 10 * gb, "availableBytes": 8.8 * gb}, "24h": map[string]any{}}, "1.2 GiB (12%)", true},
		"empty":                {map[string]any{}, "", false},
		"no size":              {map[string]any{"sizeBytes": 0.0, "availableBytes": 0.0}, "", false},
		"megabytes":            {map[string]any{"sizeBytes": gb, "availableBytes": gb - 300*(1<<20)}, "300 MiB (29%)", true},
		"nothing used":         {map[string]any{"sizeBytes": gb, "availableBytes": gb}, "0 GiB (0%)", true},
		"less than a megabyte": {map[string]any{"sizeBytes": gb, "availableBytes": gb - 1000}, "<1 MiB (0%)", true},
		"available over size":  {map[string]any{"sizeBytes": gb, "availableBytes": 2 * gb}, "0 GiB (0%)", true},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := storageUsage(tc.metrics)
			if got != tc.want || ok != tc.ok {
				t.Errorf("storageUsage = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestStorageListShowsTheUsageOfEachStorage(t *testing.T) {
	const gb = float64(1 << 30)
	ts := newTestServer(t)
	ts.on("GET", "/v2/storages", respond(200, []any{
		map[string]any{"id": "a", "name": "data", "size": 15, "createdAt": "2026-11-29T00:39:00+01:00"},
		map[string]any{"id": "b", "name": "other", "size": 100},
		map[string]any{"id": "c", "name": "broken", "size": 1},
	}))
	ts.on("GET", "/v2/storages/a/metrics", respond(200, map[string]any{"sizeBytes": 15 * gb, "availableBytes": 12 * gb}))
	ts.on("GET", "/v2/storages/b/metrics", respond(200, map[string]any{"24h": map[string]any{"sizeBytes": 100 * gb, "availableBytes": 50 * gb}}))
	ts.on("GET", "/v2/storages/c/metrics", respond(500, map[string]any{"message": "boom"}))
	out, err := runArgs(t, ts, "storage", "ls", "-w", "11111111-1111-1111-1111-111111111111")
	assertNoError(t, err)
	assertContains(t, out, "USAGE")
	assertContains(t, out, "3 GiB (20%)")
	assertContains(t, out, "50 GiB (50%)")
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "broken") && !strings.Contains(line, " -  ") {
			t.Errorf("a storage without metrics shows -: %q", line)
		}
	}
	out, err = runArgs(t, ts, "--log-format", "json", "storage", "ls", "-w", "11111111-1111-1111-1111-111111111111")
	assertNoError(t, err)
	if strings.Contains(out, "usage") {
		t.Errorf("JSON is the API's own answer: %s", out)
	}
}
