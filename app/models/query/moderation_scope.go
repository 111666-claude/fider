package query

import (
	"github.com/getfider/fider/app/models/entity"
)

// GetModerationScope returns the tag scope of one collaborator.
// Result is nil when the user has no scope rows and remains a tenant-wide
// moderator; an empty (non-nil) slice means an explicitly empty scope.
type GetModerationScope struct {
	UserID int

	Result []*entity.Tag
}

// GetModerationScopes returns the tag scopes of every scoped collaborator in
// the current tenant. Unscoped collaborators are absent from the map. Used by
// staff-facing notifications, which must reach only moderators whose scope
// covers the post being notified about.
type GetModerationScopes struct {
	// Result maps user ID to the tags that bound their moderation scope.
	Result map[int][]*entity.Tag
}

// GetScopedModeratorIDs returns the IDs of collaborators whose tag scope
// contains at least one of the given tag IDs. Comment moderation is decided by
// the parent post's tags, so the caller passes the post's tag IDs.
type GetScopedModeratorIDs struct {
	TagIDs []int

	Result []int
}
