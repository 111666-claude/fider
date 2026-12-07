package query

import (
	"github.com/getfider/fider/app/models/entity"
)

type GetTagBySlug struct {
	Slug string

	Result *entity.Tag
}

type GetTagByID struct {
	ID int

	Result *entity.Tag
}

// CountChildTags returns the number of direct child tags of the given parent.
type CountChildTags struct {
	ParentID int

	Result int
}

type GetAssignedTags struct {
	Post *entity.Post

	Result []*entity.Tag
}

type GetAllTags struct {
	Result []*entity.Tag
}
