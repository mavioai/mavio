package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// StudioKind is what a studio is to the items it is credited on.
type StudioKind string

// Studio kinds.
const (
	// StudioGeneric is a production company.
	StudioGeneric StudioKind = "studio"
	// StudioNetwork is a series' television network or streaming service.
	StudioNetwork StudioKind = "network"
	// StudioMaker and StudioLabel are a JAV work's maker (メーカー) and
	// label (レーベル).
	StudioMaker StudioKind = "maker"
	StudioLabel StudioKind = "label"
)

// StudioKinds lists every studio kind.
var StudioKinds = []StudioKind{StudioGeneric, StudioNetwork, StudioMaker, StudioLabel}

// Valid reports whether k is a known studio kind.
func (k StudioKind) Valid() bool { return slices.Contains(StudioKinds, k) }

// Studio is a company credited on items: a movie's production company, a
// series' network, a JAV work's maker or label. Its logo is an image of
// kind ImageLogo owned by its ID.
type Studio struct {
	ID           ID
	Kind         StudioKind
	Name         string
	OriginalName string
	// Aliases are other names of the studio, which match it as its name
	// does; merging makes the merged studio's names aliases of the target.
	Aliases     []string
	ExternalIDs map[Provider]string
	// CreatedAt is set by the repository when zero.
	CreatedAt time.Time
}

// Validate checks the studio's invariants.
func (s *Studio) Validate() error {
	switch {
	case s.ID.IsZero():
		return fmt.Errorf("%w: studio requires an ID", ErrInvalid)
	case strings.TrimSpace(s.Name) == "":
		return fmt.Errorf("%w: studio %s has no name", ErrInvalid, s.ID)
	case !s.Kind.Valid():
		return fmt.Errorf("%w: studio %s has unknown kind %q", ErrInvalid, s.ID, s.Kind)
	}
	for _, a := range s.Aliases {
		if strings.TrimSpace(a) == "" {
			return fmt.Errorf("%w: studio %s has an empty alias", ErrInvalid, s.ID)
		}
	}
	return nil
}

// Names returns the studio's name, original name and aliases, each once.
func (s *Studio) Names() []string {
	names := []string{s.Name}
	for _, n := range append([]string{s.OriginalName}, s.Aliases...) {
		if n != "" && !slices.ContainsFunc(names, func(m string) bool { return strings.EqualFold(m, n) }) {
			names = append(names, n)
		}
	}
	return names
}

// StudioRef is a studio as metadata gives it, before it is matched to an
// entity.
type StudioRef struct {
	Kind         StudioKind
	Name         string
	OriginalName string
	ExternalIDs  map[Provider]string
}

// StudioQuery selects studios, ordered by name.
type StudioQuery struct {
	// Kinds restricts results to these kinds.
	Kinds []StudioKind
	// Search matches names, original names and aliases containing it,
	// ignoring case.
	Search string
	Limit  int // zero means MaxPageSize
	Offset int
}

// Validate checks the query's bounds.
func (q *StudioQuery) Validate() error {
	if q.Limit < 0 || q.Limit > MaxPageSize || q.Offset < 0 {
		return fmt.Errorf("%w: page outside 0–%d", ErrInvalid, MaxPageSize)
	}
	return nil
}

// StudioRepository stores studios. Items reference them by Item.StudioIDs.
type StudioRepository interface {
	// Get returns ErrNotFound for an unknown studio.
	Get(ctx context.Context, id ID) (Studio, error)
	// GetMany returns the studios with these IDs that exist, in no order.
	GetMany(ctx context.Context, ids []ID) ([]Studio, error)
	List(ctx context.Context, q StudioQuery) (Page[Studio], error)
	// Create adds a studio; ErrConflict when another studio has one of its
	// external IDs.
	Create(ctx context.Context, s *Studio) error
	// Update replaces a studio; ErrConflict as Create.
	Update(ctx context.Context, s *Studio) error
	// Delete removes a studio and its references from items.
	Delete(ctx context.Context, id ID) error
	// Match finds the studios ref may be, by the first of these that
	// finds any: an external ID, the name or original name, an alias;
	// names match case-insensitively. A studio of another kind matches
	// only by external ID.
	Match(ctx context.Context, ref StudioRef) ([]Studio, error)
	// Merge points the items of source to target, adds source's names
	// and external IDs to target, and deletes source.
	Merge(ctx context.Context, sourceID, targetID ID) error
}
