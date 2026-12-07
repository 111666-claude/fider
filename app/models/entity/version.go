package entity

import "fmt"

// VersionConflictError is returned by a conditional post write when the
// revision supplied by the client does not match the post's current version.
// It carries the freshly loaded current post so callers can answer with the
// latest state and let the client refresh and retry.
type VersionConflictError struct {
	// PostID is the posts.id of the conflicting aggregate.
	PostID int
	// Number is the human-facing post number.
	Number int
	// ExpectedVersion is the revision the client submitted.
	ExpectedVersion int
	// CurrentVersion is the revision stored in the database at conflict time.
	CurrentVersion int
	// Current is the latest post state loaded inside the failed transaction.
	Current *Post
}

func (e *VersionConflictError) Error() string {
	return fmt.Sprintf(
		"post #%d version conflict: client expected version %d but current version is %d",
		e.Number, e.ExpectedVersion, e.CurrentVersion,
	)
}

// NewVersionConflict builds a conflict error from the current post and the
// version the client expected.
func NewVersionConflict(current *Post, expected int) *VersionConflictError {
	return &VersionConflictError{
		PostID:          current.ID,
		Number:          current.Number,
		ExpectedVersion: expected,
		CurrentVersion:  current.Version,
		Current:         current,
	}
}
