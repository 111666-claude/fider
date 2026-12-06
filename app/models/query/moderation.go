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
	// Claim is the current lease on this item, if any. Token is only populated
	// when the requesting user is the current claimant.
	Claim *entity.ModerationClaim `json:"claim,omitempty"`
}

type GetModerationItems struct {
	Result []*ModerationItem
}

type GetModerationCount struct {
	Result int
}
