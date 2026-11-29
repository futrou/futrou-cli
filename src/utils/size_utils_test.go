package utils

import "testing"

func TestParseMemoryMB(t *testing.T) {
	for text, want := range map[string]int{
		"1": 1, "512": 512, " 512 ": 512, "512.0": 512,
		"512m": 512, "512M": 512, "512mb": 512, "512MB": 512, "512Mb": 512, "512mib": 512, "512MiB": 512, "512 MiB": 512,
		"1g": 1024, "1G": 1024, "1gb": 1024, "1GB": 1024, "1gib": 1024, "1GiB": 1024, "1.5G": 1536, ".5g": 512,
		"1t": 1 << 20, "1TiB": 1 << 20, "2048k": 2, "2048KB": 2, "2048KiB": 2, "1048576b": 1, "1073741824B": 1024,
		"1.4M": 1, "1.6M": 2,
	} {
		if got, err := ParseMemoryMB(text); err != nil || got != want {
			t.Errorf("ParseMemoryMB(%q) = %d, %v; want %d", text, got, err, want)
		}
	}
	for _, text := range []string{"", " ", "M", "abc", "-1", "-1m", "0", "0M", "1.5", "100k", "1b", "512x", "512 M B", "512ib", "512bb", "1e9", "NaN", "Inf", "1,5G", "999999999999t"} {
		if got, err := ParseMemoryMB(text); err == nil {
			t.Errorf("ParseMemoryMB(%q) = %d, want an error", text, got)
		}
	}
}

func TestParseCPU(t *testing.T) {
	for text, want := range map[string]float64{"0.5": 0.5, ".25": 0.25, "1": 1, " 2 ": 2, "16.5": 16.5} {
		if got, err := ParseCPU(text); err != nil || got != want {
			t.Errorf("ParseCPU(%q) = %v, %v; want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"", "0", "-1", "half", "1 core", "500m", "NaN", "Inf", "1e3", "0x2"} {
		if got, err := ParseCPU(text); err == nil {
			t.Errorf("ParseCPU(%q) = %v, want an error", text, got)
		}
	}
}

func TestParseStorageGB(t *testing.T) {
	for text, want := range map[string]float64{
		"1": 1, "10": 10, "0.5": 0.5, " 2 ": 2,
		"1GB": 1, "1gb": 1, "1G": 1, "1GiB": 1, "1.5 GB": 1.5,
		"512M": 0.5, "512MB": 0.5, "1024MiB": 1, "1T": 1024,
		"1048576K": 1, "0.0015": 0.002, "1MB": 0.001,
	} {
		got, err := ParseStorageGB(text)
		if err != nil || got != want {
			t.Errorf("ParseStorageGB(%q) = %v, %v; want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"", "abc", "-1", "0", "0GB", "1XB", "1 2", "1e3", "0.0001", "1B"} {
		if got, err := ParseStorageGB(text); err == nil {
			t.Errorf("ParseStorageGB(%q) = %v, want an error", text, got)
		}
	}
}
