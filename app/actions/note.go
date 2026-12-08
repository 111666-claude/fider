package actions

import (
	"context"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/validate"
)

// AddNote represents a new staff-only internal note to be added to a post
type AddNote struct {
	Number  int    `route:"number"`
	Content string `json:"content"`
}

// IsAuthorized returns true if current user is authorized to perform this action
func (action *AddNote) IsAuthorized(ctx context.Context, user *entity.User) bool {
	return user != nil && user.IsCollaborator()
}

// Validate if current model is valid
func (action *AddNote) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()

	if action.Content == "" {
		result.AddFieldFailure("content", propertyIsRequired(ctx, "note"))
	} else if len(action.Content) > 4000 {
		result.AddFieldFailure("content", propertyMaxStringLen(ctx, "note", 4000))
	}

	return result
}

// EditNote represents the action to update an existing internal note
type EditNote struct {
	PostNumber int    `route:"number"`
	ID         int    `route:"id"`
	Content    string `json:"content"`

	Post *entity.Post
	Note *entity.Note
}

// IsAuthorized returns true if current user is authorized to perform this action
func (action *EditNote) IsAuthorized(ctx context.Context, user *entity.User) bool {
	if user == nil || !user.IsCollaborator() {
		return false
	}

	postByNumber := &query.GetPostByNumber{Number: action.PostNumber}
	if err := bus.Dispatch(ctx, postByNumber); err != nil {
		return false
	}

	noteByID := &query.GetNoteByID{NoteID: action.ID, PostID: postByNumber.Result.ID}
	if err := bus.Dispatch(ctx, noteByID); err != nil {
		return false
	}

	action.Post = postByNumber.Result
	action.Note = noteByID.Result
	return true
}

// Validate if current model is valid
func (action *EditNote) Validate(ctx context.Context, user *entity.User) *validate.Result {
	result := validate.Success()

	if action.Content == "" {
		result.AddFieldFailure("content", propertyIsRequired(ctx, "note"))
	} else if len(action.Content) > 4000 {
		result.AddFieldFailure("content", propertyMaxStringLen(ctx, "note", 4000))
	}

	return result
}

// DeleteNote represents the action of deleting an existing internal note
type DeleteNote struct {
	PostNumber int `route:"number"`
	NoteID     int `route:"id"`
}

// IsAuthorized returns true if current user is authorized to perform this action
func (action *DeleteNote) IsAuthorized(ctx context.Context, user *entity.User) bool {
	if user == nil || !user.IsCollaborator() {
		return false
	}

	postByNumber := &query.GetPostByNumber{Number: action.PostNumber}
	if err := bus.Dispatch(ctx, postByNumber); err != nil {
		return false
	}

	noteByID := &query.GetNoteByID{NoteID: action.NoteID, PostID: postByNumber.Result.ID}
	if err := bus.Dispatch(ctx, noteByID); err != nil {
		return false
	}

	return true
}

// Validate if current model is valid
func (action *DeleteNote) Validate(ctx context.Context, user *entity.User) *validate.Result {
	return validate.Success()
}
