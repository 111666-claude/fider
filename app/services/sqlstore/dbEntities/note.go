package dbEntities

import (
	"context"
	"time"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/pkg/dbx"
)

type Note struct {
	ID        int          `db:"id"`
	Content   string       `db:"content"`
	CreatedAt time.Time    `db:"created_at"`
	User      *User        `db:"user"`
	EditedAt  dbx.NullTime `db:"edited_at"`
	EditedBy  *User        `db:"edited_by"`
}

func (n *Note) ToModel(ctx context.Context) *entity.Note {
	note := &entity.Note{
		ID:        n.ID,
		Content:   n.Content,
		CreatedAt: n.CreatedAt,
		User:      n.User.ToModel(ctx),
	}
	if n.EditedAt.Valid {
		note.EditedBy = n.EditedBy.ToModel(ctx)
		note.EditedAt = &n.EditedAt.Time
	}
	return note
}
