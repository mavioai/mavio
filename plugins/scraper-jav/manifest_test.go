package main

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/plugin/manifest"
)

// TestManifest checks the manifest is valid and its disabled sites are the
// registered ones.
func TestManifest(t *testing.T) {
	m, err := manifest.Load(".")
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if m.GetId() != ID {
		t.Errorf("id: got = %s, want = %s", m.GetId(), ID)
	}
	var schema struct {
		Properties struct {
			Disabled struct {
				Items struct {
					Enum []string `json:"enum"`
				} `json:"items"`
			} `json:"disabled"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(m.GetConfigSchema()), &schema); err != nil {
		t.Fatal(err)
	}
	var names []string
	for name := range sites() {
		names = append(names, name)
	}
	slices.Sort(names)
	got := slices.Sorted(slices.Values(schema.Properties.Disabled.Items.Enum))
	if !slices.Equal(got, names) {
		t.Errorf("disabled sites: got = %v, want = %v", got, names)
	}
}
