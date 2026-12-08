package entity

import (
	"time"
)

// Note represents a staff-only internal note on a post.
// Notes are never exposed through the public API, e-mail notifications,
// Atom feeds or webhooks.
type Note struct {
	ID        int        `json:"id"`
	Content   string     `json:"content"`
	CreatedAt time.Time  `json:"createdAt"`
	User      *User      `json:"user"`
	EditedAt  *time.Time `json:"editedAt,omitempty"`
	EditedBy  *User      `json:"editedBy,omitempty"`
}
