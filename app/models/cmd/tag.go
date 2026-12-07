package cmd

import (
	"github.com/getfider/fider/app/models/entity"
)

type AddNewTag struct {
	Name     string
	Color    string
	IsPublic bool
	// ParentID is the optional parent tag in the two-level hierarchy.
	// Zero means the tag is created as a top-level tag.
	ParentID int

	Result *entity.Tag
}

type UpdateTag struct {
	TagID    int
	Name     string
	Color    string
	IsPublic bool
	// ParentID is the desired parent tag. Zero moves the tag back to the
	// top level. The store rejects cycles and cross-tenant parents.
	ParentID int

	Result *entity.Tag
}

type DeleteTag struct {
	Tag *entity.Tag
}

type AssignTag struct {
	Tag  *entity.Tag
	Post *entity.Post
}

type UnassignTag struct {
	Tag  *entity.Tag
	Post *entity.Post
}
