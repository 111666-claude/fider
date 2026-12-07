package dbEntities

import (
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/pkg/dbx"
)

type Tag struct {
	ID       int         `db:"id"`
	Name     string      `db:"name"`
	Slug     string      `db:"slug"`
	Color    string      `db:"color"`
	IsPublic bool        `db:"is_public"`
	ParentID dbx.NullInt `db:"parent_id"`
}

func (t *Tag) ToModel() *entity.Tag {
	return &entity.Tag{
		ID:       t.ID,
		Name:     t.Name,
		Slug:     t.Slug,
		Color:    t.Color,
		IsPublic: t.IsPublic,
		ParentID: int(t.ParentID.Int64),
	}
}
