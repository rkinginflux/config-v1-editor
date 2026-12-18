package main

import (
	"strings"
	"testing"
)

func TestReindexConfigValues(t *testing.T) {
	raw := `[data]
  dir = "/var/lib/influxdb/data"
  wal-dir = "/var/lib/influxdb/wal"
  index-version = "tsi1"

[http]
  bind-address = ":8086"
`
	values := reindexConfigValues(raw)
	if values["dir"] != "/var/lib/influxdb/data" {
		t.Fatalf("unexpected data dir: %q", values["dir"])
	}
	if values["wal-dir"] != "/var/lib/influxdb/wal" {
		t.Fatalf("unexpected wal dir: %q", values["wal-dir"])
	}
	if values["index-version"] != "tsi1" {
		t.Fatalf("unexpected index version: %q", values["index-version"])
	}
	if _, ok := values["bind-address"]; ok {
		t.Fatal("non-data section leaked into reindex config")
	}
}

func TestReindexRelativePath(t *testing.T) {
	cases := []struct {
		path  string
		mount string
		want  string
	}{
		{"/var/lib/influxdb/data", "/var/lib/influxdb", "data"},
		{"/var/lib/influxdb/wal/", "/var/lib/influxdb/", "wal"},
		{"/var/lib/influxdb", "/var/lib/influxdb", "."},
		{"/mnt/other/data", "/var/lib/influxdb", ""},
		{"", "/var/lib/influxdb", ""},
	}
	for _, tc := range cases {
		if got := reindexRelativePath(tc.path, tc.mount); got != tc.want {
			t.Errorf("reindexRelativePath(%q, %q) = %q, want %q", tc.path, tc.mount, got, tc.want)
		}
	}
}

func TestFindReindexPVC(t *testing.T) {
	pvcs := []string{
		"influxdb-enterprise-v1-data-data-influxdb-enterprise-v1-data-0",
		"influxdb-enterprise-v1-data-data-influxdb-enterprise-v1-data-1",
	}
	got := findReindexPVC(pvcs, "influxdb-enterprise-v1-data", 1)
	if got != pvcs[1] {
		t.Fatalf("findReindexPVC() = %q, want %q", got, pvcs[1])
	}
	if missing := findReindexPVC(pvcs, "influxdb-enterprise-v1-data", 2); missing != "" {
		t.Fatalf("expected missing PVC for ordinal 2, got %q", missing)
	}
}

func TestReindexLabelSelector(t *testing.T) {
	got := reindexLabelSelector(map[string]string{"b": "2", "a": "1"})
	if got != "a=1,b=2" {
		t.Fatalf("reindexLabelSelector() = %q", got)
	}
}

func TestSetINIValue(t *testing.T) {
	raw := `[data]
  dir = "/var/lib/influxdb/data"
  wal-dir = "/var/lib/influxdb/wal"
`
	updated := setINIValue(raw, "data", "index-version", "tsi1")
	if !strings.Contains(updated, `index-version = "tsi1"`) {
		t.Fatalf("missing inserted index-version:\n%s", updated)
	}
	if !strings.Contains(updated, `dir = "/var/lib/influxdb/data"`) {
		t.Fatalf("existing data settings were lost:\n%s", updated)
	}

	updated = setINIValue(updated, "data", "cache-max-memory-size", "2147483648")
	updated = setINIValue(updated, "data", "index-version", "tsi1")
	if strings.Count(updated, "index-version") != 1 {
		t.Fatalf("index-version should not be duplicated:\n%s", updated)
	}
	if !strings.Contains(updated, "cache-max-memory-size = 2147483648") {
		t.Fatalf("missing cache setting:\n%s", updated)
	}

	withNewSection := setINIValue("[meta]\n  dir = \"/meta\"\n", "data", "index-version", "tsi1")
	if !strings.Contains(withNewSection, "[data]\n  index-version = \"tsi1\"") {
		t.Fatalf("missing new data section:\n%s", withNewSection)
	}
}

func TestParseReindexBytes(t *testing.T) {
	cases := map[string]int64{
		"131072": 131072,
		"128k":   131072,
		"128KB":  131072,
		"2M":     2 * 1024 * 1024,
		"1g":     1024 * 1024 * 1024,
	}
	for input, want := range cases {
		got, ok := parseReindexBytes(input)
		if !ok || got != want {
			t.Errorf("parseReindexBytes(%q) = %d, %v; want %d, true", input, got, ok, want)
		}
	}
	if _, ok := parseReindexBytes("not-a-size"); ok {
		t.Fatal("expected invalid size to fail")
	}
}
