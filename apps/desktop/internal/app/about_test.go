package app

import (
	"slices"
	"testing"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

func TestStudiosByKind(t *testing.T) {
	maker, label := libraryv1.StudioKind_STUDIO_KIND_MAKER, libraryv1.StudioKind_STUDIO_KIND_LABEL
	for _, tc := range []struct {
		name                                string
		studios                             []string
		kinds                               []libraryv1.StudioKind
		wantStudios, wantMakers, wantLabels []string
	}{
		{"JAV work", []string{"S1 NO.1 STYLE", "S1 NO.1 STYLE"}, []libraryv1.StudioKind{maker, label}, nil, []string{"S1 NO.1 STYLE"}, []string{"S1 NO.1 STYLE"}},
		{"movie", []string{"A24"}, []libraryv1.StudioKind{libraryv1.StudioKind_STUDIO_KIND_STUDIO}, []string{"A24"}, nil, nil},
		{"no kinds", []string{"A24", "Neon"}, nil, []string{"A24", "Neon"}, nil, nil},
	} {
		it := libraryv1.Item_builder{Studios: tc.studios, StudioKinds: tc.kinds}.Build()
		studios, makers, labels := studiosByKind(it)
		if !slices.Equal(studios, tc.wantStudios) || !slices.Equal(makers, tc.wantMakers) || !slices.Equal(labels, tc.wantLabels) {
			t.Errorf("%s: studiosByKind = %v %v %v, want = %v %v %v", tc.name, studios, makers, labels, tc.wantStudios, tc.wantMakers, tc.wantLabels)
		}
	}
}
