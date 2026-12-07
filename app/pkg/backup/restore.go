package backup

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
)

// Restore imports the validated backup into the current tenant.
//
// All writes happen on the request's transaction: the surrounding middleware
// rolls it back automatically on any returned error, so a failure never leaves
// a partial import. Every statement is idempotent, which makes retrying the
// same archive safe: already imported users, tags, posts, attachments and
// blobs are detected and skipped instead of being duplicated.
//
// Secrets are never imported: new users get an empty api_key/security_stamp and
// no user_providers/oauth rows are written, so credentials stay under the
// target instance's control.
func Restore(ctx context.Context, data []byte) (*Preview, *RestoreResult, error) {
	tenant, trx, err := restoreContext(ctx)
	if err != nil {
		return nil, nil, err
	}

	parsed, issues := readBackup(data)
	if parsed == nil {
		return &Preview{Issues: issues}, nil, fmt.Errorf("backup failed format validation")
	}

	preview, err := buildPreview(ctx, trx, tenant, parsed)
	if err != nil {
		return nil, nil, err
	}
	preview.Issues = append(preview.Issues, issues...)
	if preview.HasErrors() {
		// Nothing has been written at this point, but return explicitly so
		// callers cannot accidentally commit a non-applicable backup.
		return preview, nil, fmt.Errorf("backup has unresolved conflicts and cannot be restored")
	}

	result, err := applyRestore(ctx, trx, tenant, parsed)
	if err != nil {
		return preview, nil, err
	}
	return preview, result, nil
}

func applyRestore(ctx context.Context, trx *dbx.Trx, tenant *entity.Tenant, parsed *parsedBackup) (*RestoreResult, error) {
	result := &RestoreResult{}

	userMap, err := restoreUsers(trx, tenant, parsed, result)
	if err != nil {
		return nil, err
	}
	tagMap, err := restoreTags(trx, tenant, parsed, result)
	if err != nil {
		return nil, err
	}
	postMap, err := restorePosts(trx, tenant, parsed, userMap, result)
	if err != nil {
		return nil, err
	}
	if err := restorePostTags(trx, tenant, parsed, postMap, tagMap, userMap, result); err != nil {
		return nil, err
	}
	if err := restoreBlobsAndAttachments(ctx, trx, tenant, parsed, postMap, userMap, result); err != nil {
		return nil, err
	}

	return result, nil
}

// restoreUsers reuses users matched by email and inserts the remaining ones
// with fresh ids and empty credential columns.
func restoreUsers(trx *dbx.Trx, tenant *entity.Tenant, parsed *parsedBackup, result *RestoreResult) (map[int]int, error) {
	userMap := make(map[int]int)
	for _, row := range parsed.table("users") {
		backupID := intRow(row, "id")
		// Normalize the email the same way checkUsers does so matching and
		// insertion never disagree on casing or surrounding whitespace.
		email := strings.ToLower(strings.TrimSpace(stringRow(row, "email")))

		targetID, err := targetUserIDByEmail(trx, tenant.ID, email)
		if err != nil {
			return nil, err
		}
		if targetID > 0 {
			userMap[backupID] = targetID
			result.UsersReused++
			continue
		}

		// Explicit column list: api_key, api_key_date and security_stamp are
		// omitted on purpose, leaving credentials at their empty defaults.
		var newID int
		err = trx.Scalar(&newID, `
			INSERT INTO users
				(name, email, tenant_id, created_at, role, status, avatar_type, avatar_bkey, is_trusted)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id`,
			stringRow(row, "name"),
			email,
			tenant.ID,
			timeRow(row, "created_at"),
			sanitizedRole(intRow(row, "role")),
			sanitizedUserStatus(intRow(row, "status")),
			intRow(row, "avatar_type"),
			stringRow(row, "avatar_bkey"),
			boolRow(row, "is_trusted"),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to import user %q: %w", email, err)
		}
		userMap[backupID] = newID
		result.UsersCreated++
	}
	return userMap, nil
}

// sanitizedRole never lets a backup grant administrator privileges: only the
// visitor/collaborator values are preserved, anything else becomes visitor.
func sanitizedRole(role int) enum.Role {
	switch enum.Role(role) {
	case enum.RoleVisitor, enum.RoleCollaborator:
		return enum.Role(role)
	default:
		return enum.RoleVisitor
	}
}

func sanitizedUserStatus(status int) enum.UserStatus {
	switch enum.UserStatus(status) {
	case enum.UserActive, enum.UserDeleted, enum.UserBlocked:
		return enum.UserStatus(status)
	default:
		return enum.UserActive
	}
}

// restoreTags reuses same-slug/name tags (validated as identical in preview)
// and inserts new ones, remapping their ids.
func restoreTags(trx *dbx.Trx, tenant *entity.Tenant, parsed *parsedBackup, result *RestoreResult) (map[int]int, error) {
	tagMap := make(map[int]int)
	for _, row := range parsed.table("tags") {
		backupID := intRow(row, "id")
		name := stringRow(row, "name")
		slug := stringRow(row, "slug")

		existing, err := findTargetTag(trx, tenant.ID, name, slug)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			tagMap[backupID] = existing.ID
			result.TagsReused++
			continue
		}

		var newID int
		err = trx.Scalar(&newID, `
			INSERT INTO tags (tenant_id, name, slug, color, is_public, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id`,
			tenant.ID, name, slug, stringRow(row, "color"),
			boolRow(row, "is_public"), timeRow(row, "created_at"))
		if err != nil {
			return nil, fmt.Errorf("failed to import tag %q: %w", name, err)
		}
		tagMap[backupID] = newID
		result.TagsCreated++
	}
	return tagMap, nil
}

// restorePosts inserts missing posts preserving their public number, slug and
// timestamps. Posts already present (same number + title, validated earlier)
// are skipped and mapped to the existing id.
func restorePosts(trx *dbx.Trx, tenant *entity.Tenant, parsed *parsedBackup, userMap map[int]int, result *RestoreResult) (map[int]int, error) {
	postMap := make(map[int]int)
	for _, row := range parsed.table("posts") {
		backupID := intRow(row, "id")
		number := intRow(row, "number")

		targetID, targetTitle, err := targetPostByNumber(trx, tenant.ID, number)
		if err != nil {
			return nil, err
		}
		if targetID > 0 && targetTitle == stringRow(row, "title") {
			postMap[backupID] = targetID
			result.PostsSkipped++
			continue
		}

		authorID := mapUserID(userMap, intRow(row, "user_id"))
		var newID int
		err = trx.Scalar(&newID, `
			INSERT INTO posts
				(title, description, tenant_id, created_at, user_id, number, status, slug,
				 response, response_user_id, response_date, original_id, language, is_approved)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			RETURNING id`,
			stringRow(row, "title"),
			nullableText(row, "description"),
			tenant.ID,
			timeRow(row, "created_at"),
			authorID,
			number,
			intRow(row, "status"),
			stringRow(row, "slug"),
			nullableText(row, "response"),
			nullableMappedUserID(row, "response_user_id", userMap),
			nullableTimeRow(row, "response_date"),
			nullableInt64Row(row, "original_id"),
			nullableText(row, "language"),
			boolRow(row, "is_approved"),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to import post number %d: %w", number, err)
		}
		postMap[backupID] = newID
		result.PostsCreated++
	}
	return postMap, nil
}

// restorePostTags rewires the many-to-many table through the remapped ids.
// Existing pairs are skipped via the table's primary key conflict clause.
func restorePostTags(trx *dbx.Trx, tenant *entity.Tenant, parsed *parsedBackup, postMap, tagMap, userMap map[int]int, result *RestoreResult) error {
	for _, row := range parsed.table("post_tags") {
		targetPostID, ok := postMap[intRow(row, "post_id")]
		if !ok {
			continue
		}
		targetTagID, ok := tagMap[intRow(row, "tag_id")]
		if !ok {
			continue
		}

		exists, err := trx.Exists(
			"SELECT 1 FROM post_tags WHERE tenant_id = $1 AND post_id = $2 AND tag_id = $3",
			tenant.ID, targetPostID, targetTagID)
		if err != nil {
			return err
		}
		if exists {
			result.PostTagsSkipped++
			continue
		}

		_, err = trx.Execute(`
			INSERT INTO post_tags (tag_id, post_id, created_at, created_by_id, tenant_id)
			VALUES ($1, $2, $3, $4, $5)`,
			targetTagID, targetPostID, timeRow(row, "created_at"),
			mapUserID(userMap, intRow(row, "created_by_id")), tenant.ID)
		if err != nil {
			return fmt.Errorf("failed to import post_tags pair (post=%d, tag=%d): %w",
				targetPostID, targetTagID, err)
		}
		result.PostTagsCreated++
	}
	return nil
}

// restoreBlobsAndAttachments stores blob payloads through the blob service
// (so SQL, filesystem and S3 backends all work) inside the same request
// transaction, and then recreates attachment metadata.
func restoreBlobsAndAttachments(ctx context.Context, trx *dbx.Trx, tenant *entity.Tenant, parsed *parsedBackup, postMap, userMap map[int]int, result *RestoreResult) error {
	for _, key := range parsed.orderedKeys {
		content := parsed.blobs[key]

		exists, err := blobExistsInTarget(ctx, tenant.ID, key)
		if err != nil {
			return err
		}
		if exists {
			// Never overwrite a blob the target tenant already owns.
			result.BlobsSkipped++
			continue
		}

		// The bus reuses the request transaction when the backend is SQL, so
		// the blob store commits and rolls back together with the rest of the
		// import. FS/S3 backends handle their own storage but still honor the
		// same key and never overwrite existing objects.
		err = bus.Dispatch(ctx, &cmd.StoreBlob{
			Key:         key,
			Content:     content,
			ContentType: "application/octet-stream",
		})
		if err != nil {
			return fmt.Errorf("failed to import blob %q: %w", key, err)
		}
		result.BlobsCreated++
	}

	for _, row := range parsed.table("attachments") {
		// Comment-bound attachments cannot be recreated because comments are
		// not part of a restore; skip them (already reported at preview time).
		if nullableIntRow(row, "comment_id") != nil {
			result.AttachmentsSkipped++
			continue
		}

		targetPostID, ok := postMap[intRow(row, "post_id")]
		if !ok {
			continue
		}
		bkey := stringRow(row, "attachment_bkey")

		exists, err := trx.Exists(`
			SELECT 1 FROM attachments
			WHERE tenant_id = $1 AND post_id = $2 AND attachment_bkey = $3`,
			tenant.ID, targetPostID, bkey)
		if err != nil {
			return err
		}
		if exists {
			continue
		}

		_, err = trx.Execute(`
			INSERT INTO attachments (tenant_id, post_id, comment_id, user_id, attachment_bkey)
			VALUES ($1, $2, $3, $4, $5)`,
			tenant.ID, targetPostID, sql.NullInt64{},
			mapUserID(userMap, intRow(row, "user_id")), bkey)
		if err != nil {
			return fmt.Errorf("failed to import attachment %q: %w", bkey, err)
		}
		result.Attachments++
	}
	return nil
}

func mapUserID(userMap map[int]int, backupID int) int {
	if targetID, ok := userMap[backupID]; ok {
		return targetID
	}
	return 0
}

func nullableMappedUserID(row backupRow, column string, userMap map[int]int) sql.NullInt64 {
	if row[column] == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(mapUserID(userMap, intRow(row, column))), Valid: true}
}

func nullableText(row backupRow, column string) sql.NullString {
	return nullableStringRow(row, column)
}
