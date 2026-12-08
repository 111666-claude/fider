package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/customfield"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/validate"
)

// CustomFieldSubmission is one submitted value for a post custom field.
type CustomFieldSubmission struct {
	Key     string `json:"key"`
	FieldID int    `json:"fieldId"`
	Value   string `json:"value"`
}

// CustomFieldsInput accepts the post payload in either of two shapes so the
// API is friendly to both the built-in UI and external integrations:
//
//	object map keyed by field key: {"version": "1.2.3", "count": 3}
//	array of entries: [{"key":"version","value":"1.2.3"}]
//	                   [{"fieldId": 7, "value": "1.2.3"}]
//
// Non-string JSON scalars (numbers, booleans) are coerced to their canonical
// string form; the field type validator then checks them.
type CustomFieldsInput []CustomFieldSubmission

// UnmarshalJSON implements json.Unmarshaler.
func (in *CustomFieldsInput) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if len(trimmed) == 0 || trimmed == "null" {
		*in = nil
		return nil
	}

	if trimmed[0] == '{' {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		entries := make(CustomFieldsInput, 0, len(raw))
		for key, rawValue := range raw {
			value, err := customfield.CoerceScalar(rawValue)
			if err != nil {
				return err
			}
			entries = append(entries, CustomFieldSubmission{Key: key, Value: value})
		}
		*in = entries
		return nil
	}

	var entries []struct {
		Key     string          `json:"key"`
		FieldID int             `json:"fieldId"`
		ID      int             `json:"id"`
		Value   json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	out := make(CustomFieldsInput, 0, len(entries))
	for _, entry := range entries {
		value, err := customfield.CoerceScalar(entry.Value)
		if err != nil {
			return err
		}
		fieldID := entry.FieldID
		if fieldID == 0 {
			fieldID = entry.ID
		}
		out = append(out, CustomFieldSubmission{Key: strings.TrimSpace(entry.Key), FieldID: fieldID, Value: value})
	}
	*in = out
	return nil
}

// ResolvedCustomFieldValue is a validated submission ready to persist.
type ResolvedCustomFieldValue struct {
	Field *entity.CustomField
	Value string
}

// mergeCustomFields combines the camelCase and snake_case payload fields.
func mergeCustomFields(inputs ...CustomFieldsInput) CustomFieldsInput {
	merged := CustomFieldsInput{}
	for _, input := range inputs {
		merged = append(merged, input...)
	}
	return merged
}

// validatePostCustomFields validates submitted custom field values against the
// active fields bound to the given tag slugs. It appends field failures to
// result and returns the values that should be persisted (only fields that are
// applicable to the selected tags and visible to the caller).
//
// existingValues holds the post's current stored values by field ID and is used
// for required checks when editing a post without resubmitting every field.
//
// The configuration read takes FOR UPDATE locks on the matching field rows in
// the request transaction, so a concurrent management update is serialized
// with this submission.
func validatePostCustomFields(
	ctx context.Context,
	user *entity.User,
	tagSlugs []string,
	input CustomFieldsInput,
	existingValues map[int]string,
	result *validate.Result,
) []ResolvedCustomFieldValue {
	resolved := []ResolvedCustomFieldValue{}
	if len(tagSlugs) == 0 {
		return resolved
	}

	fieldsQuery := &query.GetCustomFieldsForTags{TagSlugs: tagSlugs, LockRows: true}
	if err := bus.Dispatch(ctx, fieldsQuery); err != nil {
		result.Err = err
		result.Ok = false
		return resolved
	}

	staff := user != nil && user.IsCollaborator()
	visibleByID := make(map[int]*entity.CustomField, len(fieldsQuery.Result))
	byKey := make(map[string]*entity.CustomField, len(fieldsQuery.Result))
	for _, field := range fieldsQuery.Result {
		if field.AdminOnly && !staff {
			// Admin-only configuration is invisible to non-staff callers: neither
			// its requiredness nor its existence is enforced or disclosed.
			continue
		}
		visibleByID[field.ID] = field
		byKey[field.Key] = field
	}

	// Resolve submissions to applicable fields. Unresolvable entries are
	// ignored (unknown key, inactive field, field bound to other tags, or an
	// admin-only field sent by a non-staff caller).
	submitted := make(map[int]string)
	for _, sub := range input {
		var field *entity.CustomField
		if sub.FieldID != 0 {
			field = visibleByID[sub.FieldID]
		}
		if field == nil && sub.Key != "" {
			field = byKey[sub.Key]
		}
		if field == nil {
			continue
		}
		value := strings.TrimSpace(sub.Value)
		if previous, exists := submitted[field.ID]; exists && previous != value {
			result.AddFieldFailure("customFields."+field.Key, "duplicate value for this custom field")
			continue
		}
		submitted[field.ID] = value
	}

	for _, field := range visibleByID {
		value, wasSubmitted := submitted[field.ID]
		if !wasSubmitted {
			value = strings.TrimSpace(existingValues[field.ID])
		}

		if field.Required && value == "" {
			result.AddFieldFailure("customFields."+field.Key,
				fmt.Sprintf("%s is required for posts tagged with this tag", field.Name))
			continue
		}

		if reason := customfield.ValidateValue(field.Type, value); reason != "" {
			result.AddFieldFailure("customFields."+field.Key,
				fmt.Sprintf("%s: %s", field.Name, reason))
			continue
		}

		if wasSubmitted {
			resolved = append(resolved, ResolvedCustomFieldValue{Field: field, Value: value})
		}
	}

	sort.Slice(resolved, func(i, j int) bool {
		if resolved[i].Field.SortOrder != resolved[j].Field.SortOrder {
			return resolved[i].Field.SortOrder < resolved[j].Field.SortOrder
		}
		return resolved[i].Field.ID < resolved[j].Field.ID
	})
	return resolved
}

// CreateCustomField is the management action for creating a field configuration.
type CreateCustomField struct {
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	AdminOnly bool     `json:"adminOnly"`
	SortOrder int      `json:"sortOrder"`
	Tags      []string `json:"tags"`

	TagEntities []*entity.Tag
}

// OnPreExecute resolves the selected tag slugs.
func (a *CreateCustomField) OnPreExecute(ctx context.Context) error {
	a.TagEntities = resolveActionTags(ctx, a.Tags)
	return nil
}

// IsAuthorized restricts field management to administrators (the route group
// already enforces this; the action check is defence in depth).
func (a *CreateCustomField) IsAuthorized(_ context.Context, user *entity.User) bool {
	return user != nil && user.IsAdministrator()
}

// Validate validates the field configuration.
func (a *CreateCustomField) Validate(ctx context.Context, _ *entity.User) *validate.Result {
	result := validate.Success()

	a.Key = strings.TrimSpace(a.Key)
	if !customfield.IsValidKey(a.Key) {
		result.AddFieldFailure("key", "key must start with a lowercase letter and contain only lowercase letters, digits and underscores (max 64 characters)")
	}

	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		result.AddFieldFailure("name", propertyIsRequired(ctx, "customField.name"))
	} else if len(a.Name) > 100 {
		result.AddFieldFailure("name", propertyMaxStringLen(ctx, "customField.name", 100))
	}

	if !customfield.IsValidType(a.Type) {
		result.AddFieldFailure("type", propertyIsInvalid(ctx, "customField.type"))
	}

	uniqueTags := normalizeTagSlugs(a.Tags)
	if len(uniqueTags) == 0 {
		result.AddFieldFailure("tags", "at least one tag must be selected")
	} else if len(uniqueTags) > customfield.MaxTagsPerField {
		result.AddFieldFailure("tags", fmt.Sprintf("a field can be bound to at most %d tags", customfield.MaxTagsPerField))
	} else if len(a.TagEntities) != len(uniqueTags) {
		result.AddFieldFailure("tags", propertyIsInvalid(ctx, "customField.tags"))
	}
	a.Tags = uniqueTags

	if result.Ok && a.Key != "" {
		getByKey := &query.GetCustomFieldByKey{Key: a.Key}
		if err := bus.Dispatch(ctx, getByKey); err != nil {
			if errors.Cause(err) != app.ErrNotFound {
				return validate.Error(err)
			}
		} else if getByKey.Result != nil {
			result.AddFieldFailure("key", "a custom field with this key already exists")
		}

		list := &query.ListCustomFields{}
		if err := bus.Dispatch(ctx, list); err != nil {
			return validate.Error(err)
		}
		if len(list.Result) >= customfield.MaxFieldsPerTenant {
			result.AddFieldFailure("", fmt.Sprintf("a tenant can configure at most %d custom fields", customfield.MaxFieldsPerTenant))
		}
	}

	return result
}

// UpdateCustomField is the management action for updating a field configuration.
type UpdateCustomField struct {
	ID        int      `route:"id"`
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	AdminOnly bool     `json:"adminOnly"`
	SortOrder int      `json:"sortOrder"`
	Tags      []string `json:"tags"`
	// Revision is the last revision seen by the client; when set, the update is
	// conditional and a stale value yields a 409 conflict.
	Revision *int64 `json:"revision"`

	Field       *entity.CustomField
	TagEntities []*entity.Tag
}

// OnPreExecute loads the field and resolves the selected tags.
func (a *UpdateCustomField) OnPreExecute(ctx context.Context) error {
	getField := &query.GetCustomFieldByID{FieldID: a.ID}
	if err := bus.Dispatch(ctx, getField); err != nil {
		return err
	}
	a.Field = getField.Result
	a.TagEntities = resolveActionTags(ctx, a.Tags)
	return nil
}

// IsAuthorized restricts field management to administrators.
func (a *UpdateCustomField) IsAuthorized(_ context.Context, user *entity.User) bool {
	return user != nil && user.IsAdministrator()
}

// Validate validates the updated configuration. The key is immutable because it
// is the stable contract used by post payloads; it is intentionally not read
// from the body for updates.
func (a *UpdateCustomField) Validate(ctx context.Context, _ *entity.User) *validate.Result {
	result := validate.Success()

	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		result.AddFieldFailure("name", propertyIsRequired(ctx, "customField.name"))
	} else if len(a.Name) > 100 {
		result.AddFieldFailure("name", propertyMaxStringLen(ctx, "customField.name", 100))
	}

	if !customfield.IsValidType(a.Type) {
		result.AddFieldFailure("type", propertyIsInvalid(ctx, "customField.type"))
	}

	uniqueTags := normalizeTagSlugs(a.Tags)
	if len(uniqueTags) == 0 {
		result.AddFieldFailure("tags", "at least one tag must be selected")
	} else if len(uniqueTags) > customfield.MaxTagsPerField {
		result.AddFieldFailure("tags", fmt.Sprintf("a field can be bound to at most %d tags", customfield.MaxTagsPerField))
	} else if len(a.TagEntities) != len(uniqueTags) {
		result.AddFieldFailure("tags", propertyIsInvalid(ctx, "customField.tags"))
	}
	a.Tags = uniqueTags

	if a.Revision != nil && *a.Revision < 1 {
		result.AddFieldFailure("revision", "revision must be a positive number")
	}

	return result
}

// resolveActionTags resolves tag slugs to entities, skipping slugs that do not
// exist (the caller reports the count mismatch).
func resolveActionTags(ctx context.Context, slugs []string) []*entity.Tag {
	tags := make([]*entity.Tag, 0, len(slugs))
	for _, slug := range normalizeTagSlugs(slugs) {
		getTag := &query.GetTagBySlug{Slug: slug}
		if err := bus.Dispatch(ctx, getTag); err != nil {
			continue
		}
		tags = append(tags, getTag.Result)
	}
	return tags
}

// normalizeTagSlugs trims, lower-cases? No: slugs are already lower-case from
// slug.Make; preserve as-is but trim and de-duplicate while keeping order.
func normalizeTagSlugs(slugs []string) []string {
	seen := make(map[string]struct{}, len(slugs))
	out := make([]string, 0, len(slugs))
	for _, slug := range slugs {
		slug = strings.TrimSpace(slug)
		if slug == "" {
			continue
		}
		if _, ok := seen[slug]; ok {
			continue
		}
		seen[slug] = struct{}{}
		out = append(out, slug)
	}
	return out
}
