package utils

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var sizePattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?|\.[0-9]+)\s*([a-z]*)$`)

// memoryUnits is the size of every accepted unit in MB. Units are binary: 1G and 1GB are 1024 MB, like 1GiB.
var memoryUnits = map[string]float64{
	"b": 1.0 / (1 << 20),
	"k": 1.0 / 1024, "kb": 1.0 / 1024, "kib": 1.0 / 1024,
	"m": 1, "mb": 1, "mib": 1,
	"g": 1 << 10, "gb": 1 << 10, "gib": 1 << 10,
	"t": 1 << 20, "tb": 1 << 20, "tib": 1 << 20,
}

// ParseMemoryMB reads a memory size as whole megabytes. A number without a unit is MB and has to be whole; with a
// unit (B, K, M, G or T, optionally followed by B or iB, in any case, a space allowed) it may have decimals and is
// rounded to the nearest MB: "512", "512M", "512MiB", "1.5 gb". The result is at least 1.
func ParseMemoryMB(text string) (int, error) {
	invalid := fmt.Errorf("%q is not a memory size: use MB (512) or a unit (512M, 512MiB, 1.5G)", text)
	match := sizePattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(text)))
	if match == nil {
		return 0, invalid
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, invalid
	}
	if unit := match[2]; unit != "" {
		factor, ok := memoryUnits[unit]
		if !ok {
			return 0, invalid
		}
		value = math.Round(value * factor)
	} else if value != math.Trunc(value) {
		return 0, fmt.Errorf("%q: a number without a unit is whole MB", text)
	}
	if value < 1 || value > math.MaxInt32 {
		return 0, fmt.Errorf("%q: memory must be between 1 MB and %d MB", text, math.MaxInt32)
	}
	return int(value), nil
}

// ParseCPU reads a number of CPU cores written as text, such as "0.5" or "2".
func ParseCPU(text string) (float64, error) {
	trimmed := strings.TrimSpace(text)
	value, err := strconv.ParseFloat(trimmed, 64)
	if !sizePattern.MatchString(trimmed) || err != nil || value <= 0 || math.IsInf(value, 0) {
		return 0, fmt.Errorf("%q is not a number of CPU cores, such as 0.5 or 2", text)
	}
	return value, nil
}

// ParseStorageGB reads a storage size as gigabytes. A number without a unit is
// GB and may have decimals ("1", "0.5"); with a unit (B, K, M, G or T, optionally
// followed by B or iB, in any case) it is converted ("1GB", "512M", "1.5 GiB").
// Units are binary, as for memory. Cloud keeps three decimals, so more are
// rounded; the result must be at least 0.001.
func ParseStorageGB(text string) (float64, error) {
	invalid := fmt.Errorf("%q is not a storage size: use GB (1, 0.5) or a unit (512M, 1GB, 1.5GiB)", text)
	match := sizePattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(text)))
	if match == nil {
		return 0, invalid
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, invalid
	}
	if unit := match[2]; unit != "" {
		factor, ok := memoryUnits[unit]
		if !ok {
			return 0, invalid
		}
		value = value * factor / 1024
	}
	value = math.Round(value*1000) / 1000
	if value < 0.001 || math.IsInf(value, 0) {
		return 0, fmt.Errorf("%q: a storage is at least 0.001 GB", text)
	}
	return value, nil
}
