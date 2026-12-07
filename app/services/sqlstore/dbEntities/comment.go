package dbEntities

import (
	"context"
	"encoding/json"
	"time"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/dbx"
)

type Comment struct {
	ID             int            `db:"id"`
	ParentID       dbx.NullInt    `db:"parent_id"`
	Content        string         `db:"content"`
	CreatedAt      time.Time      `db:"created_at"`
	User           *User          `db:"user"`
	Attachments    []string       `db:"attachment_bkeys"`
	EditedAt       dbx.NullTime   `db:"edited_at"`
	EditedBy       *User          `db:"edited_by"`
	ReactionCounts dbx.NullString `db:"reaction_counts"`
	IsApproved     bool           `db:"is_approved"`
	OriginPostID   dbx.NullInt    `db:"origin_post_id"`
	OriginNumber   dbx.NullInt    `db:"origin_number"`
	OriginTitle    dbx.NullString `db:"origin_title"`
	OriginSlug     dbx.NullString `db:"origin_slug"`
	OriginStatus   dbx.NullInt    `db:"origin_status"`
}

func (c *Comment) ToModel(ctx context.Context) *entity.Comment {
	comment := &entity.Comment{
		ID:          c.ID,
		Content:     c.Content,
		CreatedAt:   c.CreatedAt,
		User:        c.User.ToModel(ctx),
		Attachments: c.Attachments,
		IsApproved:  c.IsApproved,
	}
	if c.ParentID.Valid {
		parentID := int(c.ParentID.Int64)
		comment.ParentID = &parentID
	}
	if c.EditedAt.Valid {
		comment.EditedBy = c.EditedBy.ToModel(ctx)
		comment.EditedAt = &c.EditedAt.Time
	}

	if c.ReactionCounts.Valid {
		_ = json.Unmarshal([]byte(c.ReactionCounts.String), &comment.ReactionCounts)
	}

	if c.OriginNumber.Valid {
		comment.OriginPost = &entity.OriginalPost{
			Number: int(c.OriginNumber.Int64),
			Title:  c.OriginTitle.String,
			Slug:   c.OriginSlug.String,
			Status: enum.PostStatus(c.OriginStatus.Int64),
		}
	}
	return comment
}
