package core

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ImportListMonitor is how the titles an import list adds are wanted.
type ImportListMonitor string

// Import list monitoring options.
const (
	// ListMonitorNone adds titles as unmonitored virtual items.
	ListMonitorNone ImportListMonitor = "none"
	// ListMonitorWanted adds titles as monitored, wanted items.
	ListMonitorWanted ImportListMonitor = "wanted"
)

// Valid reports whether m is a known option.
func (m ImportListMonitor) Valid() bool { return m == ListMonitorNone || m == ListMonitorWanted }

// ImportList adds the titles of an external list to a library
// periodically, as Radarr's and Sonarr's import lists. A list bound to a
// Subject (a person, a studio or a collection) is a follow.
type ImportList struct {
	ID ID
	// Kind is the kind of the items it adds: KindMovie or KindSeries.
	Kind ItemKind
	Name string
	// Plugin, List and Params are the source: the plugin's ID, the kind of
	// list it provides, and parameters its list source's schema declares.
	Plugin string
	List   string
	Params map[string]string
	// Subject is the person, studio or collection the list follows; zero
	// for a list that follows none.
	Subject ID
	// LibraryID, QualityProfileID and Tags are given to the items it adds.
	LibraryID        ID
	QualityProfileID ID
	Tags             []string
	Monitor          ImportListMonitor
	// SearchOnAdd searches for wanted titles as they are added.
	SearchOnAdd bool
	// After skips titles released before it; zero skips none.
	After time.Time
	// Filters are filters the list source declares, by name.
	Filters map[string]string
	Enabled bool
	// LastSyncedAt is when the list was last synced; LastError why the
	// last sync failed or paused, empty when it succeeded.
	LastSyncedAt time.Time
	LastError    string
	// CreatedAt is set by the repository when zero.
	CreatedAt time.Time
}

// IsFollow reports whether the list follows a subject.
func (l *ImportList) IsFollow() bool { return !l.Subject.IsZero() }

// Validate checks the list's invariants.
func (l *ImportList) Validate() error {
	switch {
	case l.ID.IsZero():
		return fmt.Errorf("%w: import list requires an ID", ErrInvalid)
	case l.Kind != KindMovie && l.Kind != KindSeries:
		return fmt.Errorf("%w: import list of kind %q", ErrInvalid, l.Kind)
	case strings.TrimSpace(l.Name) == "":
		return fmt.Errorf("%w: import list %s has no name", ErrInvalid, l.ID)
	case l.Plugin == "" || l.List == "":
		return fmt.Errorf("%w: import list %s has no source", ErrInvalid, l.ID)
	case l.LibraryID.IsZero():
		return fmt.Errorf("%w: import list %s has no library", ErrInvalid, l.ID)
	case !l.Monitor.Valid():
		return fmt.Errorf("%w: import list %s has unknown monitoring %q", ErrInvalid, l.ID, l.Monitor)
	case l.Monitor == ListMonitorWanted && l.QualityProfileID.IsZero():
		return fmt.Errorf("%w: import list %s wants titles without a quality profile", ErrInvalid, l.ID)
	}
	return nil
}

// ImportListQuery selects import lists, ordered by name.
type ImportListQuery struct {
	// Subject restricts results to the lists following it.
	Subject ID
	// Follows restricts results to follows, or to lists that are not.
	Follows *bool
	// Enabled restricts results to enabled lists.
	Enabled bool
}

// ImportListRepository stores import lists.
type ImportListRepository interface {
	// Get returns ErrNotFound for an unknown list.
	Get(ctx context.Context, id ID) (ImportList, error)
	List(ctx context.Context, q ImportListQuery) ([]ImportList, error)
	Create(ctx context.Context, l *ImportList) error
	Update(ctx context.Context, l *ImportList) error
	Delete(ctx context.Context, id ID) error
	// SetSubject points the lists following from to to, as merging people
	// and studios does.
	SetSubject(ctx context.Context, from, to ID) error
}
