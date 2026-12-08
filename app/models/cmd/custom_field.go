package cmd

import "github.com/getfider/fider/app/models/entity"

// PostCustomFieldValue is a field value to persist on a post. FieldID must
// reference a custom field of the current tenant.
type PostCustomFieldValue struct {
	FieldID int
	Value   string
}

// CreateCustomField creates a new tenant-scoped custom field and binds it to
// the given tag slugs.
type CreateCustomField struct {
	Key       string
	Name      string
	Type      string
	Required  bool
	AdminOnly bool
	SortOrder int
	TagSlugs  []string
	CreatedBy *entity.User

	Result *entity.CustomField
}

// UpdateCustomField updates a custom field configuration. When Revision is set
// the update uses optimistic concurrency: it only applies when the stored
// revision matches and bumps the revision. A mismatch returns app.ErrConflict
// with Result populated with the current configuration.
type UpdateCustomField struct {
	FieldID   int
	Revision  *int64
	Name      string
	Type      string
	Required  bool
	AdminOnly bool
	SortOrder int
	TagSlugs  []string
	UpdatedBy *entity.User

	Result *entity.CustomField
}

// SetCustomFieldActive activates or deactivates (takes offline) a field.
// Deactivation keeps all stored values and the field row.
type SetCustomFieldActive struct {
	FieldID   int
	Active    bool
	UpdatedBy *entity.User

	Result *entity.CustomField
}

// SavePostCustomFieldValues upserts the given field values for a post. It is
// used by the post create/edit flows; callers are responsible for validation.
type SavePostCustomFieldValues struct {
	Post   *entity.Post
	Values []*PostCustomFieldValue
	User   *entity.User
}
