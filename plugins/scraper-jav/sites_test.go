package main

import (
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/routes"
)

// TestSitesCoverRoutes checks every site a chain names is registered.
func TestSitesCoverRoutes(t *testing.T) {
	s := sites()
	for system, chain := range routes.Chains {
		for _, name := range chain {
			if s[name] == nil {
				t.Errorf("%s: site %s: got = none, want = registered", system, name)
			}
		}
	}
}
