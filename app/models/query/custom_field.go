package query

import "github.com/getfider/fider/app/models/entity"

// ListCustomFields returns every custom field configuration of the current
// tenant (including inactive/offline fields). Administrators use it for the
// management API.
type ListCustomFields struct {
	Result []*entity.CustomField
}

// GetCustomFieldByID returns a single custom field by its ID.
type GetCustomFieldByID struct {
	FieldID int
	Result  *entity.CustomField
}

// GetCustomFieldByKey returns a single custom field by its stable key.
type GetCustomFieldByKey struct {
	Key    string
	Result *entity.CustomField
}

// GetCustomFieldsForTags returns active fields bound to any of the given tag
// slugs, ordered by sort order. It powers post create/edit validation and the
// public field configuration endpoint. When LockRows is true the field rows are
// locked FOR UPDATE for the duration of the caller's transaction, serializing
// submission validation against concurrent configuration updates.
type GetCustomFieldsForTags struct {
	TagSlugs []string
	LockRows bool
	Result   []*entity.CustomField
}

// ListCustomFieldValuesByPostIDs loads stored custom field values for the given
// posts, joined with their field configuration. Results are grouped by post ID.
// Admin-only values are filtered out unless ViewerIsStaff is true.
type ListCustomFieldValuesByPostIDs struct {
	PostIDs       []int
	ViewerIsStaff bool
	Result        map[int][]*entity.CustomFieldValue
}

// GetPostCustomFieldValues loads the custom field values of a single post.
type GetPostCustomFieldValues struct {
	PostID        int
	ViewerIsStaff bool
	Result        []*entity.CustomFieldValue
}

// GetCustomFieldAffectedPosts previews the posts that currently hold a value for
// a field, used before taking the field offline.
type GetCustomFieldAffectedPosts struct {
	FieldID int
	Total   int
	Result  []*entity.CustomFieldAffectedPost
}
