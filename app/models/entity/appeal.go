package entity

import (
	"time"

	"github.com/getfider/fider/app/models/enum"
)

// PostAppeal is a post author's request to review a moderation decline.
// The original moderation decision is snapshotted on the appeal and never overwritten.
type PostAppeal struct {
	ID               int               `json:"id"`
	PostID           int               `json:"postId"`
	Reason           string            `json:"reason"`
	Status           enum.AppealStatus `json:"status"`
	User             *User             `json:"user"`
	OriginalResponse string            `json:"originalResponse,omitempty"`
	DeclinedBy       *User             `json:"declinedBy,omitempty"`
	DeclinedAt       *time.Time        `json:"declinedAt,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	ResolvedAt       *time.Time        `json:"resolvedAt,omitempty"`
	ResolvedBy       *User             `json:"resolvedBy,omitempty"`
}
