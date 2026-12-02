package core

import (
	"fmt"
	"slices"
	"time"
)

// MaxPageSize is the largest Limit a query may request.
const MaxPageSize = 1000

// ItemQuery selects and orders items. Zero-valued fields do not filter.
type ItemQuery struct {
	// LibraryIDs restricts results to these libraries; callers apply the
	// user's library access here.
	LibraryIDs []ID
	// ParentID restricts results to children of an item; with Recursive, to
	// all descendants.
	ParentID  ID
	Recursive bool
	// MemberOf restricts results to the items linked into a collection or
	// playlist, each once.
	MemberOf ID
	// OwnerID restricts results to the extras of an item, which it
	// includes without IncludeExtras.
	OwnerID ID
	// TopLevel restricts results to items without a parent: those at the
	// top of their libraries' hierarchies.
	TopLevel bool
	Kinds    []ItemKind
	// IncludeExtras includes trailers and other extras, which are excluded by
	// default.
	IncludeExtras bool
	// IncludeMissing includes items whose files a scan did not find,
	// which are excluded by default.
	IncludeMissing bool
	// IncludeVirtual includes virtual items, which are excluded by
	// default; OnlyVirtual restricts results to them.
	IncludeVirtual bool
	OnlyVirtual    bool
	// Monitored restricts results to monitored or unmonitored items.
	Monitored *bool
	// IndexNumber and ParentIndexNumber restrict results to items with
	// these numbers, e.g. an episode of a season.
	IndexNumber       *int
	ParentIndexNumber *int
	// Search matches names, original titles and sort names; see
	// docs/domain.md for the matching and relevance rules. When set, results
	// are ordered by relevance before Sort.
	Search  string
	Genres  []string // any of
	Tags    []string // any of
	Studios []string // any of
	// StudioIDs restricts results to items of any of these studios.
	StudioIDs []ID
	PersonID  ID
	// CodeKey restricts results to the JAV work of this code key.
	CodeKey string
	// SearchCodeKey, with Search, also finds the JAV works of this code
	// key: the key of a search's text when it is a code.
	SearchCodeKey string
	// ExternalIDs restricts results to items with any of these IDs, such
	// as the same title in another server's library.
	ExternalIDs map[Provider]string
	YearFrom    int
	YearTo      int
	// Limits hides items by rating and label, as a user's library access
	// does.
	Limits ContentLimits
	// SimilarTo restricts results to the items sharing genres, tags,
	// studios or people with an item, the item excepted, ordered by
	// similarity before Sort; see docs/domain.md.
	SimilarTo ID

	// UserID enables the per-user filters and sorts below, and leaves out
	// other users' playlists.
	UserID    ID
	Played    *bool
	Favorite  *bool
	Resumable bool // has a resume position
	// PlayedAfter and PlayedBefore restrict results to the items the user
	// last played within the range, both exclusive; Started to those the
	// user has, or has not, played at all. A series or season counts the
	// plays of its episodes.
	PlayedAfter, PlayedBefore time.Time
	Started                   *bool

	Sort []SortSpec
	// SortLanguage (ISO 639-1) has the name sort order items by their
	// sort names in this language where they have a localization in it,
	// as they are shown to a caller reading it.
	SortLanguage string
	Limit        int // zero means MaxPageSize
	Offset       int
}

// SortField is an ordering key for item queries.
type SortField string

// Sort fields.
const (
	SortName            SortField = "name" // by SortName
	SortDateAdded       SortField = "date_added"
	SortPremiereDate    SortField = "premiere_date"
	SortProductionYear  SortField = "production_year"
	SortCommunityRating SortField = "community_rating"
	SortRuntime         SortField = "runtime"
	SortIndex           SortField = "index" // ParentIndexNumber, then IndexNumber
	SortRandom          SortField = "random"
	SortLastPlayed      SortField = "last_played" // requires UserID
	SortPlayCount       SortField = "play_count"  // requires UserID
	// SortListOrder is the order of a collection or playlist; it requires
	// MemberOf.
	SortListOrder SortField = "list_order"
)

// SortFields lists every sort field.
var SortFields = []SortField{
	SortName, SortDateAdded, SortPremiereDate, SortProductionYear, SortCommunityRating,
	SortRuntime, SortIndex, SortRandom, SortLastPlayed, SortPlayCount, SortListOrder,
}

// SortSpec is one ordering key. Results are always tie-broken by ID.
type SortSpec struct {
	Field SortField
	Desc  bool
}

// Validate checks the query's consistency.
func (q *ItemQuery) Validate() error {
	switch {
	case q.Limit < 0 || q.Limit > MaxPageSize:
		return fmt.Errorf("%w: limit %d outside 0–%d", ErrInvalid, q.Limit, MaxPageSize)
	case q.Offset < 0:
		return fmt.Errorf("%w: negative offset", ErrInvalid)
	case q.Recursive && q.ParentID.IsZero():
		return fmt.Errorf("%w: recursive query without a parent", ErrInvalid)
	case !q.MemberOf.IsZero() && !q.ParentID.IsZero():
		return fmt.Errorf("%w: query for both children and members", ErrInvalid)
	case q.TopLevel && (!q.ParentID.IsZero() || !q.MemberOf.IsZero()):
		return fmt.Errorf("%w: top-level query within a parent", ErrInvalid)
	case q.YearFrom != 0 && q.YearTo != 0 && q.YearFrom > q.YearTo:
		return fmt.Errorf("%w: year range %d–%d is empty", ErrInvalid, q.YearFrom, q.YearTo)
	case q.UserID.IsZero() && (q.Played != nil || q.Favorite != nil || q.Resumable || q.Started != nil ||
		!q.PlayedAfter.IsZero() || !q.PlayedBefore.IsZero()):
		return fmt.Errorf("%w: user filters require a user", ErrInvalid)
	case q.SortLanguage != "" && !ValidLanguage(q.SortLanguage):
		return fmt.Errorf("%w: invalid sort language %q", ErrInvalid, q.SortLanguage)
	}
	for _, k := range q.Kinds {
		if !k.Valid() {
			return fmt.Errorf("%w: unknown item kind %q", ErrInvalid, k)
		}
	}
	for _, s := range q.Sort {
		if !slices.Contains(SortFields, s.Field) {
			return fmt.Errorf("%w: unknown sort field %q", ErrInvalid, s.Field)
		}
		if q.UserID.IsZero() && (s.Field == SortLastPlayed || s.Field == SortPlayCount) {
			return fmt.Errorf("%w: sort by %s requires a user", ErrInvalid, s.Field)
		}
		if q.MemberOf.IsZero() && s.Field == SortListOrder {
			return fmt.Errorf("%w: sort by %s requires a collection or playlist", ErrInvalid, s.Field)
		}
	}
	return nil
}

// PageSize returns the effective limit.
func (q *ItemQuery) PageSize() int {
	if q.Limit == 0 {
		return MaxPageSize
	}
	return q.Limit
}

// Page is one page of query results.
type Page[T any] struct {
	Items []T
	// Total is the number of results across all pages.
	Total int
}
