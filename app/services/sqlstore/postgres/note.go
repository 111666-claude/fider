package postgres

import (
	"context"
	"time"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/services/sqlstore/dbEntities"
)

// Notes are staff-only. Every query below is scoped to the current tenant and
// they are only ever dispatched from staff-authorised handlers, so their
// content cannot leak into the public API, feeds, e-mails or webhooks.

func addNote(ctx context.Context, c *cmd.AddNote) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		var id int
		if err := trx.Get(&id, `
			INSERT INTO notes (tenant_id, post_id, content, user_id, created_at)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id
		`, tenant.ID, c.Post.ID, c.Content, user.ID, time.Now()); err != nil {
			return errors.Wrap(err, "failed add new note")
		}

		q := &query.GetNoteByID{NoteID: id}
		if err := getNoteByID(ctx, q); err != nil {
			return err
		}
		c.Result = q.Result

		return nil
	})
}

func updateNote(ctx context.Context, c *cmd.UpdateNote) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		_, err := trx.Execute(`
			UPDATE notes SET content = $1, edited_at = $2, edited_by_id = $3
			WHERE id = $4 AND tenant_id = $5 AND deleted_at IS NULL`, c.Content, time.Now(), user.ID, c.NoteID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed update note")
		}
		return nil
	})
}

func deleteNote(ctx context.Context, c *cmd.DeleteNote) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if _, err := trx.Execute(
			"UPDATE notes SET deleted_at = $1, deleted_by_id = $2 WHERE id = $3 AND tenant_id = $4",
			time.Now(), user.ID, c.NoteID, tenant.ID,
		); err != nil {
			return errors.Wrap(err, "failed delete note")
		}
		return nil
	})
}

func getNoteByID(ctx context.Context, q *query.GetNoteByID) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = nil

		note := dbEntities.Note{}
		err := trx.Get(&note, `SELECT n.id,
							n.content,
							n.created_at,
							n.edited_at,
							u.id AS user_id,
							u.name AS user_name,
							u.email AS user_email,
							u.role AS user_role,
							u.status AS user_status,
							u.avatar_type AS user_avatar_type,
							u.avatar_bkey AS user_avatar_bkey,
							e.id AS edited_by_id,
							e.name AS edited_by_name,
							e.email AS edited_by_email,
							e.role AS edited_by_role,
							e.status AS edited_by_status,
							e.avatar_type AS edited_by_avatar_type,
							e.avatar_bkey AS edited_by_avatar_bkey
			FROM notes n
			INNER JOIN users u
			ON u.id = n.user_id
			AND u.tenant_id = n.tenant_id
			LEFT JOIN users e
			ON e.id = n.edited_by_id
			AND e.tenant_id = n.tenant_id
			WHERE n.id = $1
			AND n.tenant_id = $2
			AND n.deleted_at IS NULL
			AND ($3 = 0 OR n.post_id = $3)`, q.NoteID, tenant.ID, q.PostID)

		if err != nil {
			return err
		}

		q.Result = note.ToModel(ctx)
		return nil
	})
}

func getNotesByPost(ctx context.Context, q *query.GetNotesByPost) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = make([]*entity.Note, 0)

		notes := []*dbEntities.Note{}
		err := trx.Select(&notes, `SELECT n.id,
							n.content,
							n.created_at,
							n.edited_at,
							u.id AS user_id,
							u.name AS user_name,
							u.email AS user_email,
							u.role AS user_role,
							u.status AS user_status,
							u.avatar_type AS user_avatar_type,
							u.avatar_bkey AS user_avatar_bkey,
							e.id AS edited_by_id,
							e.name AS edited_by_name,
							e.email AS edited_by_email,
							e.role AS edited_by_role,
							e.status AS edited_by_status,
							e.avatar_type AS edited_by_avatar_type,
							e.avatar_bkey AS edited_by_avatar_bkey
			FROM notes n
			INNER JOIN users u
			ON u.id = n.user_id
			AND u.tenant_id = n.tenant_id
			LEFT JOIN users e
			ON e.id = n.edited_by_id
			AND e.tenant_id = n.tenant_id
			WHERE n.post_id = $1
			AND n.tenant_id = $2
			AND n.deleted_at IS NULL
			ORDER BY n.created_at DESC`, q.Post.ID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed get notes of post with id '%d'", q.Post.ID)
		}

		q.Result = make([]*entity.Note, len(notes))
		for i, note := range notes {
			q.Result[i] = note.ToModel(ctx)
		}
		return nil
	})
}
