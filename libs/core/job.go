package core

import (
	"errors"
	"fmt"
	"time"
)

// JobState is the lifecycle state of a background job.
type JobState string

// Job states.
const (
	JobPending   JobState = "pending"   // waiting for RunAt
	JobRunning   JobState = "running"   // leased by a worker
	JobSucceeded JobState = "succeeded" //
	JobFailed    JobState = "failed"    // attempts exhausted
	JobCanceled  JobState = "canceled"  // canceled by user/administrator
)

// Job priority tiers; higher values are leased first.
const (
	JobPriorityHigh     = 10  // interactive or ingest critical path
	JobPriorityElevated = 5   // follow-up right after ingest or user-invoked search
	JobPriorityNormal   = 0   // default automated work
	JobPriorityLow      = -5  // background enrichment
	JobPriorityLowest   = -10 // housekeeping and heavy background analysis
)

// Job is a unit of background work stored in the database, such as a library
// scan or a metadata refresh. Workers lease jobs; a lease that expires
// without completion makes the job available again.
type Job struct {
	ID   ID
	Kind string // e.g. "library.scan"
	// Payload is the kind-specific argument, typically JSON.
	Payload []byte
	// UniqueKey deduplicates pending work: enqueueing a job whose key matches
	// a pending job is a no-op, and a pending job is not leased while a job
	// with its key runs. Empty means no deduplication.
	UniqueKey   string
	State       JobState
	Priority    int // higher runs first
	Attempts    int
	MaxAttempts int
	RunAt       time.Time
	// LeaseOwner and LeaseExpiresAt are set while the job is running.
	LeaseOwner     string
	LeaseExpiresAt time.Time
	LastError      string
	// Result summarizes what a succeeded job did, as its handler tells,
	// such as the models a plugin's task downloaded; empty when it tells
	// nothing.
	Result     string
	CreatedAt  time.Time
	FinishedAt *time.Time
}

// Validate checks the job's invariants for enqueueing.
func (j *Job) Validate() error {
	switch {
	case j.ID.IsZero() || j.Kind == "":
		return fmt.Errorf("%w: job requires ID and kind", ErrInvalid)
	case j.MaxAttempts < 1:
		return fmt.Errorf("%w: job %s must allow at least one attempt", ErrInvalid, j.ID)
	}
	return nil
}

// finalError marks an error no retry of what failed with it fixes.
type finalError struct{ err error }

func (e finalError) Error() string { return e.err.Error() }
func (e finalError) Unwrap() error { return e.err }

// Final marks err as failing its job for good, such as its cancellation:
// the job fails rather than being retried.
func Final(err error) error {
	if err == nil {
		return nil
	}
	return finalError{err}
}

// IsFinal reports whether err, or an error its chain carries, was marked
// Final or Canceled.
func IsFinal(err error) bool {
	var f finalError
	return errors.As(err, &f) || IsCanceled(err)
}

// canceledError marks a job as explicitly canceled rather than failed.
type canceledError struct{ err error }

func (e canceledError) Error() string { return e.err.Error() }
func (e canceledError) Unwrap() error { return e.err }

// Canceled marks err as an explicit job cancellation: the job ends in
// JobCanceled without retrying rather than JobFailed.
func Canceled(err error) error {
	if err == nil {
		return nil
	}
	return canceledError{err}
}

// IsCanceled reports whether err, or an error its chain carries, was marked
// Canceled.
func IsCanceled(err error) bool {
	var c canceledError
	return errors.As(err, &c)
}

// RetryAfter returns how long err asks to wait before what failed with it
// is tried again, such as a storage's rate limit tells: what its chain
// carries with a RetryIn method; zero when it tells nothing.
func RetryAfter(err error) time.Duration {
	var r interface{ RetryIn() time.Duration }
	if errors.As(err, &r) {
		return max(r.RetryIn(), 0)
	}
	return 0
}

// RetryDelay returns the backoff before attempt n+1 after n failed attempts:
// 30s, 1m, 2m, … capped at one hour.
func RetryDelay(attempts int) time.Duration {
	d := 30 * time.Second
	for range max(attempts-1, 0) {
		d *= 2
		if d >= time.Hour {
			return time.Hour
		}
	}
	return d
}
