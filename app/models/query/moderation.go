package query

import (
	"time"

	"github.com/getfider/fider/app/models/entity"
)

type ModerationItem struct {
	Type       string                `json:"type"` // "post" or "comment"
	ID         int                   `json:"id"`
	PostID     int                   `json:"postId,omitempty"`
	PostNumber int                   `json:"postNumber,omitempty"`
	PostSlug   string                `json:"postSlug,omitempty"`
	Title      string                `json:"title,omitempty"`
	Content    string                `json:"content"`
	User       *entity.UserWithEmail `json:"user"`
	CreatedAt  time.Time             `json:"createdAt"`
	PostTitle  string                `json:"postTitle,omitempty"`
}

type GetModerationItems struct {
	Result []*ModerationItem
}

type GetModerationCount struct {
	Result int
}

// GetAppealByPost returns the appeal filed for a post, or nil if there is none
type GetAppealByPost struct {
	PostID int
	Result *entity.PostAppeal
}

// GetAppealByID returns the appeal with the given ID
type GetAppealByID struct {
	AppealID int
	Result   *entity.PostAppeal
}

// AppealItem is a pending appeal in the staff review queue
type AppealItem struct {
	Appeal     *entity.PostAppeal `json:"appeal"`
	PostID     int                `json:"postId"`
	PostNumber int                `json:"postNumber"`
	PostSlug   string             `json:"postSlug"`
	PostTitle  string             `json:"postTitle"`
}

// GetPendingAppeals returns all appeals waiting for a ruling, oldest first
type GetPendingAppeals struct {
	Result []*AppealItem
}

// GetPendingAppealCount returns how many appeals are waiting for a ruling
type GetPendingAppealCount struct {
	Result int
}
