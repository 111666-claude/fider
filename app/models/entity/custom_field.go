package entity

import "time"

// CustomField is a tenant-scoped feedback field configured by administrators and
// bound to one or more tags. Posts carrying a bound tag are validated against
// the field's required/type rules.
type CustomField struct {
	ID        int       `json:"id"`
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	Required  bool      `json:"required"`
	AdminOnly bool      `json:"adminOnly"`
	IsActive  bool      `json:"isActive"`
	SortOrder int       `json:"sortOrder"`
	Revision  int64     `json:"revision"`
	TagIDs    []int     `json:"tagIds,omitempty"`
	TagSlugs  []string  `json:"tags"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CustomFieldValue is a single stored value of a CustomField on a Post. The
// field metadata is denormalized into the API representation so historical
// values remain readable after the field configuration changes or goes offline.
type CustomFieldValue struct {
	FieldID   int       `json:"fieldId"`
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	Required  bool      `json:"required"`
	AdminOnly bool      `json:"adminOnly"`
	IsActive  bool      `json:"isActive"`
	Revision  int64     `json:"revision,omitempty"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

// CustomFieldAffectedPost is a post that holds a value for a field, used by the
// pre-offline impact preview.
type CustomFieldAffectedPost struct {
	PostID     int       `json:"postId"`
	Number     int       `json:"number"`
	Title      string    `json:"title"`
	Slug       string    `json:"slug"`
	Value      string    `json:"value"`
	AuthorName string    `json:"authorName"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}
