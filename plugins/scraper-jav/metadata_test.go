package main

import (
	"slices"
	"testing"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/settle"
)

// TestMetadataStudios names the maker and the label in studios, as their
// credits, for the host to make both studios.
func TestMetadataStudios(t *testing.T) {
	w := work{Work: settle.Work{
		Title: "t", Studio: "S1 NO.1 STYLE", Label: "S1 NO.1 STYLE",
		StudioIDs: map[string]string{"dmm_maker": "3152"}, LabelIDs: map[string]string{"dmm_label": "3474"},
	}, code: "SSIS-001"}
	m := w.metadata("ja", func(...string) string { return "" })
	if got := m.GetStudios(); !slices.Equal(got, []string{"S1 NO.1 STYLE", "S1 NO.1 STYLE"}) {
		t.Errorf("studios = %q, want = the maker's and the label's names", got)
	}
	var kinds []pluginv1.StudioKind
	for _, c := range m.GetStudioCredits() {
		kinds = append(kinds, c.GetKind())
	}
	if want := []pluginv1.StudioKind{pluginv1.StudioKind_STUDIO_KIND_MAKER, pluginv1.StudioKind_STUDIO_KIND_LABEL}; !slices.Equal(kinds, want) {
		t.Errorf("credit kinds = %v, want = %v", kinds, want)
	}
}
