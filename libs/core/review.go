package core

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// CandidateStatus is where a metadata candidate is in review.
type CandidateStatus string

// Candidate statuses.
const (
	CandidatePending  CandidateStatus = "pending"
	CandidateAccepted CandidateStatus = "accepted"
	CandidateRejected CandidateStatus = "rejected"
)

// CandidateStatuses lists every candidate status.
var CandidateStatuses = []CandidateStatus{CandidatePending, CandidateAccepted, CandidateRejected}

// Valid reports whether s is a known status.
func (s CandidateStatus) Valid() bool { return slices.Contains(CandidateStatuses, s) }

// MetadataCandidate is a value for a field of an item that a refresh did
// not take, kept for an administrator to review: a value the sources
// disagreed on, a person or studio whose identity is not unique, a genre
// word that maps to no genre.
type MetadataCandidate struct {
	ID     ID
	ItemID ID
	// Field is the field group the value is for.
	Field MetadataField
	// Value is the value as the sources gave it: a name, a title, a date
	// (YYYY-MM-DD), a genre word.
	Value string
	// Sources name where the value came from, such as the sites asked.
	Sources []string
	// Matches are the people or studios the value may be, when its
	// identity is not unique.
	Matches []ID
	Status  CandidateStatus
	// Reason says why the value was not taken.
	Reason string
	// CreatedAt is set by the repository when zero.
	CreatedAt time.Time
}

// Candidate reasons.
const (
	ReasonConflict  = "sources conflict"
	ReasonAmbiguous = "identity not unique"
	ReasonUnmapped  = "genre not mapped"
	ReasonCodeClash = "code collides with another item"
)

// Validate checks the candidate's invariants.
func (c *MetadataCandidate) Validate() error {
	switch {
	case c.ID.IsZero() || c.ItemID.IsZero():
		return fmt.Errorf("%w: metadata candidate requires an ID and an item", ErrInvalid)
	case !c.Field.Valid():
		return fmt.Errorf("%w: metadata candidate for unknown field %q", ErrInvalid, c.Field)
	case c.Value == "":
		return fmt.Errorf("%w: metadata candidate %s has no value", ErrInvalid, c.ID)
	case !c.Status.Valid():
		return fmt.Errorf("%w: metadata candidate %s has unknown status %q", ErrInvalid, c.ID, c.Status)
	}
	return nil
}

// CandidateQuery selects metadata candidates, newest first.
type CandidateQuery struct {
	ItemID ID
	// Status restricts results to candidates in it; empty selects all.
	Status CandidateStatus
	Limit  int // zero means MaxPageSize
	Offset int
}

// Validate checks the query's bounds.
func (q *CandidateQuery) Validate() error {
	switch {
	case q.Limit < 0 || q.Limit > MaxPageSize || q.Offset < 0:
		return fmt.Errorf("%w: page outside 0–%d", ErrInvalid, MaxPageSize)
	case q.Status != "" && !q.Status.Valid():
		return fmt.Errorf("%w: unknown candidate status %q", ErrInvalid, q.Status)
	}
	return nil
}

// MetadataCandidateRepository stores the review queue.
type MetadataCandidateRepository interface {
	// Get returns ErrNotFound for an unknown candidate.
	Get(ctx context.Context, id ID) (MetadataCandidate, error)
	List(ctx context.Context, q CandidateQuery) (Page[MetadataCandidate], error)
	// ReplacePending sets the item's pending candidates, as a refresh
	// found them, keeping reviewed ones; a pending candidate equal in
	// field and value to a rejected one is not added again.
	ReplacePending(ctx context.Context, itemID ID, candidates []MetadataCandidate) error
	// SetStatus records the review of a candidate.
	SetStatus(ctx context.Context, id ID, status CandidateStatus) error
}
