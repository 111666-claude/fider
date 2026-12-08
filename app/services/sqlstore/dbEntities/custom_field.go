package dbEntities

import (
	"time"

	"github.com/getfider/fider/app/models/entity"
	"github.com/lib/pq"
)

// CustomField is the database row of custom_fields with aggregated tag arrays.
type CustomField struct {
	ID        int            `db:"id"`
	Key       string         `db:"field_key"`
	Name      string         `db:"name"`
	Type      string         `db:"field_type"`
	Required  bool           `db:"is_required"`
	AdminOnly bool           `db:"is_admin_only"`
	IsActive  bool           `db:"is_active"`
	SortOrder int            `db:"sort_order"`
	Revision  int64          `db:"revision"`
	TagIDs    pq.Int64Array  `db:"tag_ids"`
	TagSlugs  pq.StringArray `db:"tag_slugs"`
	CreatedAt time.Time      `db:"created_at"`
	UpdatedAt time.Time      `db:"updated_at"`
}

func (f *CustomField) ToModel() *entity.CustomField {
	tagIDs := make([]int, 0, len(f.TagIDs))
	for _, id := range f.TagIDs {
		tagIDs = append(tagIDs, int(id))
	}
	tagSlugs := make([]string, 0, len(f.TagSlugs))
	tagSlugs = append(tagSlugs, f.TagSlugs...)

	return &entity.CustomField{
		ID:        f.ID,
		Key:       f.Key,
		Name:      f.Name,
		Type:      f.Type,
		Required:  f.Required,
		AdminOnly: f.AdminOnly,
		IsActive:  f.IsActive,
		SortOrder: f.SortOrder,
		Revision:  f.Revision,
		TagIDs:    tagIDs,
		TagSlugs:  tagSlugs,
		CreatedAt: f.CreatedAt,
		UpdatedAt: f.UpdatedAt,
	}
}

// PostCustomFieldValue is a joined row of post_custom_field_values + custom_fields.
type PostCustomFieldValue struct {
	PostID    int       `db:"post_id"`
	FieldID   int       `db:"field_id"`
	Key       string    `db:"field_key"`
	Name      string    `db:"name"`
	Type      string    `db:"field_type"`
	Required  bool      `db:"is_required"`
	AdminOnly bool      `db:"is_admin_only"`
	IsActive  bool      `db:"is_active"`
	Revision  int64     `db:"revision"`
	Value     string    `db:"value"`
	UpdatedAt time.Time `db:"updated_at"`
}

func (v *PostCustomFieldValue) ToModel() *entity.CustomFieldValue {
	return &entity.CustomFieldValue{
		FieldID:   v.FieldID,
		Key:       v.Key,
		Name:      v.Name,
		Type:      v.Type,
		Required:  v.Required,
		AdminOnly: v.AdminOnly,
		IsActive:  v.IsActive,
		Revision:  v.Revision,
		Value:     v.Value,
		UpdatedAt: v.UpdatedAt,
	}
}

// CustomFieldAffectedPost is a preview row of a post holding a field value.
type CustomFieldAffectedPost struct {
	PostID     int       `db:"post_id"`
	Number     int       `db:"number"`
	Title      string    `db:"title"`
	Slug       string    `db:"slug"`
	Value      string    `db:"value"`
	AuthorName string    `db:"author_name"`
	CreatedAt  time.Time `db:"created_at"`
	UpdatedAt  time.Time `db:"updated_at"`
}

func (p *CustomFieldAffectedPost) ToModel() *entity.CustomFieldAffectedPost {
	return &entity.CustomFieldAffectedPost{
		PostID:     p.PostID,
		Number:     p.Number,
		Title:      p.Title,
		Slug:       p.Slug,
		Value:      p.Value,
		AuthorName: p.AuthorName,
		CreatedAt:  p.CreatedAt,
		UpdatedAt:  p.UpdatedAt,
	}
}
