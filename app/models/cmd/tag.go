package cmd

import (
	"github.com/getfider/fider/app/models/entity"
)

type AddNewTag struct {
	Name     string
	Color    string
	IsPublic bool

	Result *entity.Tag
}

type UpdateTag struct {
	TagID    int
	Name     string
	Color    string
	IsPublic bool

	Result *entity.Tag
}

type DeleteTag struct {
	Tag *entity.Tag
}

type AssignTag struct {
	Tag  *entity.Tag
	Post *entity.Post

	// ExpectedVersion, when non-nil, makes the tag assignment conditional on the
	// post's current revision (tag changes are part of the post aggregate).
	ExpectedVersion *int

	// Result is the refreshed post after a successful version-bumping write.
	Result *entity.Post
}

type UnassignTag struct {
	Tag  *entity.Tag
	Post *entity.Post

	// ExpectedVersion, when non-nil, makes the tag removal conditional on the
	// post's current revision.
	ExpectedVersion *int

	// Result is the refreshed post after a successful version-bumping write.
	Result *entity.Post
}
