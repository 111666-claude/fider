package backup

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/services/blob"
)

// PreviewRestore validates the backup archive against the tenant in ctx and
// returns a full conflict report without writing anything.
func PreviewRestore(ctx context.Context, data []byte) (*Preview, error) {
	tenant, trx, err := restoreContext(ctx)
	if err != nil {
		return nil, err
	}

	parsed, issues := readBackup(data)
	if parsed == nil {
		return &Preview{Issues: issues}, nil
	}

	preview, err := buildPreview(ctx, trx, tenant, parsed)
	if err != nil {
		return nil, err
	}
	preview.Issues = append(preview.Issues, issues...)
	return preview, nil
}

func restoreContext(ctx context.Context) (*entity.Tenant, *dbx.Trx, error) {
	tenant, ok := ctx.Value(app.TenantCtxKey).(*entity.Tenant)
	if !ok || tenant == nil {
		return nil, nil, fmt.Errorf("restore requires a tenant context")
	}
	if tenant.Status != enum.TenantActive {
		return nil, nil, fmt.Errorf("tenant %q is not active and cannot receive a restore", tenant.Subdomain)
	}
	trx, ok := ctx.Value(app.TransactionCtxKey).(*dbx.Trx)
	if !ok || trx == nil {
		return nil, nil, fmt.Errorf("restore requires a database transaction")
	}
	return tenant, trx, nil
}

// buildPreview runs every read-only check. Findings accumulate instead of
// short-circuiting so the admin gets the complete picture in one request.
func buildPreview(ctx context.Context, trx *dbx.Trx, tenant *entity.Tenant, parsed *parsedBackup) (*Preview, error) {
	preview := &Preview{
		Issues:      []Issue{},
		Attachments: []AttachmentSummary{},
	}
	preview.Summary = EntitySummary{
		Users:       len(parsed.table("users")),
		Tags:        len(parsed.table("tags")),
		Posts:       len(parsed.table("posts")),
		PostTags:    len(parsed.table("post_tags")),
		Attachments: len(parsed.table("attachments")),
		Blobs:       len(parsed.blobs),
	}

	if err := checkTenantScope(preview, parsed); err != nil {
		return preview, err
	}

	userIDs, err := checkUsers(trx, tenant, preview, parsed)
	if err != nil {
		return nil, err
	}
	tagIDs, err := checkTags(trx, tenant, preview, parsed)
	if err != nil {
		return nil, err
	}
	postIDs, err := checkPosts(trx, tenant, preview, parsed)
	if err != nil {
		return nil, err
	}
	if err := checkPostTags(preview, parsed, postIDs, tagIDs, userIDs); err != nil {
		return nil, err
	}
	if err := checkAttachments(ctx, tenant, preview, parsed, postIDs, userIDs); err != nil {
		return nil, err
	}

	return preview, nil
}

// checkTenantScope guarantees the package holds exactly one tenant and that
// every restorable row belongs to that tenant. Nothing may leak across
// tenants, neither into the target nor from another source tenant.
func checkTenantScope(preview *Preview, parsed *parsedBackup) error {
	tenants := parsed.table("tenants")
	if len(tenants) != 1 {
		preview.Issues = append(preview.Issues, errorIssue("tenant_scope",
			fmt.Sprintf("backup must contain exactly one tenant, found %d", len(tenants))))
		return nil
	}

	sourceID := intRow(tenants[0], "id")
	sourceName := stringRow(tenants[0], "name")
	preview.SourceTenantID = sourceID
	preview.SourceTenantName = sourceName
	parsed.sourceID = sourceID
	parsed.sourceName = sourceName

	for _, tableName := range []string{"users", "tags", "posts", "post_tags", "attachments"} {
		for i, row := range parsed.table(tableName) {
			if intRow(row, "tenant_id") != sourceID {
				preview.Issues = append(preview.Issues, errorIssue("tenant_scope",
					fmt.Sprintf("%s row %d belongs to tenant %d, expected %d",
						tableName, i, intRow(row, "tenant_id"), sourceID)))
			}
		}
	}
	return nil
}

// checkUsers matches backup users against target users by email. Existing
// accounts are reused (never overwritten); unknown ones would be created.
func checkUsers(trx *dbx.Trx, tenant *entity.Tenant, preview *Preview, parsed *parsedBackup) (map[int]bool, error) {
	backupUserIDs := make(map[int]bool)
	seenEmails := make(map[string]int)

	for i, row := range parsed.table("users") {
		uid := intRow(row, "id")
		email := strings.ToLower(strings.TrimSpace(stringRow(row, "email")))
		if uid == 0 {
			preview.Issues = append(preview.Issues, errorIssue("invalid_user",
				fmt.Sprintf("users row %d has no id", i)))
			continue
		}
		if email == "" {
			preview.Issues = append(preview.Issues, errorIssue("invalid_user",
				fmt.Sprintf("user %d has an empty email and cannot be imported", uid)))
			continue
		}
		if prev, dup := seenEmails[email]; dup {
			preview.Issues = append(preview.Issues, errorIssue("duplicate_user",
				fmt.Sprintf("email %q appears on users %d and %d", email, prev, uid)))
			continue
		}
		seenEmails[email] = uid
		backupUserIDs[uid] = true

		targetID, err := targetUserIDByEmail(trx, tenant.ID, email)
		if err != nil {
			return nil, err
		}
		if targetID > 0 {
			preview.UserConflicts = append(preview.UserConflicts, UserConflict{
				BackupUserID: uid,
				TargetUserID: targetID,
				Email:        email,
				Name:         stringRow(row, "name"),
				Reused:       true,
			})
		}
	}
	return backupUserIDs, nil
}

func targetUserIDByEmail(trx *dbx.Trx, tenantID int, email string) (int, error) {
	var id int
	err := trx.Scalar(&id,
		"SELECT id FROM users WHERE tenant_id = $1 AND LOWER(email) = $2", tenantID, email)
	if err == app.ErrNotFound {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return id, nil
}

// checkTags reconciles backup tags with target tags by slug (falling back to
// name). A same-name tag with different color/visibility is a blocking error:
// silently changing an existing tag would alter the target tenant's board.
func checkTags(trx *dbx.Trx, tenant *entity.Tenant, preview *Preview, parsed *parsedBackup) (map[int]bool, error) {
	backupTagIDs := make(map[int]bool)
	seenSlugs := make(map[string]int)

	for i, row := range parsed.table("tags") {
		tid := intRow(row, "id")
		name := strings.TrimSpace(stringRow(row, "name"))
		slug := strings.TrimSpace(stringRow(row, "slug"))
		if tid == 0 || name == "" || slug == "" {
			preview.Issues = append(preview.Issues, errorIssue("invalid_tag",
				fmt.Sprintf("tags row %d is missing id, name or slug", i)))
			continue
		}
		if prev, dup := seenSlugs[slug]; dup {
			preview.Issues = append(preview.Issues, errorIssue("duplicate_tag",
				fmt.Sprintf("slug %q appears on tags %d and %d", slug, prev, tid)))
			continue
		}
		seenSlugs[slug] = tid
		backupTagIDs[tid] = true

		target, err := findTargetTag(trx, tenant.ID, name, slug)
		if err != nil {
			return nil, err
		}
		if target == nil {
			continue
		}

		conflict := TagConflict{
			BackupTagID: tid,
			TargetTagID: target.ID,
			Name:        name,
			Slug:        slug,
		}
		if target.Color != strings.ToUpper(stringRow(row, "color")) ||
			target.IsPublic != boolRow(row, "is_public") {
			conflict.AttributeMismatch = true
			preview.Issues = append(preview.Issues, errorIssue("tag_attribute_conflict",
				fmt.Sprintf("tag %q already exists with different color or visibility; target tag is kept", name)))
		} else {
			preview.Issues = append(preview.Issues, conflictIssue("tag_exists",
				fmt.Sprintf("tag %q already exists and will be reused", name)))
		}
		preview.TagConflicts = append(preview.TagConflicts, conflict)
	}
	return backupTagIDs, nil
}

type targetTag struct {
	ID       int    `db:"id"`
	Color    string `db:"color"`
	IsPublic bool   `db:"is_public"`
}

func findTargetTag(trx *dbx.Trx, tenantID int, name, slug string) (*targetTag, error) {
	tag := &targetTag{}
	err := trx.Get(tag,
		"SELECT id, color, is_public FROM tags WHERE tenant_id = $1 AND (slug = $2 OR LOWER(name) = LOWER($3)) LIMIT 1",
		tenantID, slug, name)
	if err == app.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return tag, nil
}

// checkPosts detects number/slug/id collisions. An existing post with the same
// number and title is treated as an already-imported row so retries are safe;
// a number reused for different content is a blocking conflict.
func checkPosts(trx *dbx.Trx, tenant *entity.Tenant, preview *Preview, parsed *parsedBackup) (map[int]bool, error) {
	backupPostIDs := make(map[int]bool)
	seenNumbers := make(map[int]int)

	for i, row := range parsed.table("posts") {
		pid := intRow(row, "id")
		number := intRow(row, "number")
		slug := strings.TrimSpace(stringRow(row, "slug"))
		title := stringRow(row, "title")
		if pid == 0 || number == 0 || slug == "" || title == "" {
			preview.Issues = append(preview.Issues, errorIssue("invalid_post",
				fmt.Sprintf("posts row %d is missing id, number, slug or title", i)))
			continue
		}
		if prev, dup := seenNumbers[number]; dup {
			preview.Issues = append(preview.Issues, errorIssue("duplicate_post",
				fmt.Sprintf("post number %d appears on posts %d and %d", number, prev, pid)))
			continue
		}
		seenNumbers[number] = pid
		backupPostIDs[pid] = true

		targetID, targetTitle, err := targetPostByNumber(trx, tenant.ID, number)
		if err != nil {
			return nil, err
		}
		if targetID == 0 {
			// The number is free, but the slug has its own unique constraint and
			// may already be taken by a post carrying a different number.
			slugTaken, err := postSlugTaken(trx, tenant.ID, slug)
			if err != nil {
				return nil, err
			}
			if slugTaken {
				preview.Issues = append(preview.Issues, errorIssue("post_slug_conflict",
					fmt.Sprintf("slug %q is already used by another post in the target site", slug)))
			}
			continue
		}

		conflict := PostConflict{
			BackupPostID: pid,
			TargetPostID: targetID,
			Number:       number,
			Slug:         slug,
			SameContent:  targetTitle == title,
		}
		if conflict.SameContent {
			preview.Issues = append(preview.Issues, conflictIssue("post_exists",
				fmt.Sprintf("post number %d (%q) was already imported and will be skipped", number, title)))
		} else {
			preview.Issues = append(preview.Issues, errorIssue("post_number_conflict",
				fmt.Sprintf("post number %d already exists with a different title (%q)", number, targetTitle)))
		}
		preview.PostConflicts = append(preview.PostConflicts, conflict)
	}
	return backupPostIDs, nil
}

func targetPostByNumber(trx *dbx.Trx, tenantID, number int) (id int, title string, err error) {
	row := struct {
		ID    int    `db:"id"`
		Title string `db:"title"`
	}{}
	err = trx.Get(&row,
		"SELECT id, title FROM posts WHERE tenant_id = $1 AND number = $2", tenantID, number)
	if err == app.ErrNotFound {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", err
	}
	return row.ID, row.Title, nil
}

func postSlugTaken(trx *dbx.Trx, tenantID int, slug string) (bool, error) {
	return trx.Exists(
		"SELECT 1 FROM posts WHERE tenant_id = $1 AND slug = $2", tenantID, slug)
}

// checkPostTags verifies every post_tags row points at rows present in the
// backup. The mapping is skipped entirely when its post already exists.
func checkPostTags(preview *Preview, parsed *parsedBackup, postIDs, tagIDs, userIDs map[int]bool) error {
	for i, row := range parsed.table("post_tags") {
		postID := intRow(row, "post_id")
		tagID := intRow(row, "tag_id")
		createdBy := intRow(row, "created_by_id")
		location := fmt.Sprintf("post_tags row %d", i)

		if !postIDs[postID] {
			preview.Issues = append(preview.Issues, errorIssue("broken_reference",
				location+fmt.Sprintf(" references unknown post %d", postID)))
		}
		if !tagIDs[tagID] {
			preview.Issues = append(preview.Issues, errorIssue("broken_reference",
				location+fmt.Sprintf(" references unknown tag %d", tagID)))
		}
		if createdBy != 0 && !userIDs[createdBy] {
			preview.Issues = append(preview.Issues, errorIssue("broken_reference",
				location+fmt.Sprintf(" references unknown user %d", createdBy)))
		}
	}
	return nil
}

// checkAttachments verifies attachment rows, cross-checks the blob payload in
// the archive and reports whether the target tenant already holds each key.
func checkAttachments(ctx context.Context, tenant *entity.Tenant, preview *Preview, parsed *parsedBackup, postIDs, userIDs map[int]bool) error {
	referenced := make(map[string]bool)

	for i, row := range parsed.table("attachments") {
		postID := intRow(row, "post_id")
		commentID := nullableIntRow(row, "comment_id")
		userID := intRow(row, "user_id")
		bkey := stringRow(row, "attachment_bkey")
		location := fmt.Sprintf("attachments row %d", i)

		if !postIDs[postID] {
			preview.Issues = append(preview.Issues, errorIssue("broken_reference",
				location+fmt.Sprintf(" references unknown post %d", postID)))
		}
		if commentID != nil {
			// Comments are outside the restore scope; an attachment bound to a
			// comment cannot be recreated consistently. This is reported but
			// does not block the rest of the import — the row is skipped.
			preview.Issues = append(preview.Issues, conflictIssue("unsupported_attachment",
				location+" is bound to a comment and will be skipped; comments are not part of a tenant restore"))
		}
		if !userIDs[userID] {
			preview.Issues = append(preview.Issues, errorIssue("broken_reference",
				location+fmt.Sprintf(" references unknown user %d", userID)))
		}
		if bkey == "" {
			preview.Issues = append(preview.Issues, errorIssue("invalid_attachment",
				location+" has an empty blob key"))
			continue
		}
		referenced[bkey] = true

		summary := AttachmentSummary{
			BlobKey:   bkey,
			PostID:    postID,
			CommentID: commentID,
		}
		if content, ok := parsed.blobs[bkey]; ok {
			summary.Present = true
			summary.Size = int64(len(content))
		} else {
			preview.Issues = append(preview.Issues, errorIssue("missing_blob",
				fmt.Sprintf("attachment %q has no matching blobs/ entry in the backup", bkey)))
		}

		exists, err := blobExistsInTarget(ctx, tenant.ID, bkey)
		if err != nil {
			return err
		}
		summary.ExistsInTarget = exists
		preview.Attachments = append(preview.Attachments, summary)
	}

	// Blobs carried by the archive but referenced by nothing are reported too;
	// they are harmless but the admin should know the package contains them.
	for _, key := range parsed.orderedKeys {
		if !referenced[key] {
			preview.Issues = append(preview.Issues, conflictIssue("unreferenced_blob",
				fmt.Sprintf("blob %q is present in the backup but not referenced by any attachment", key)))
		}
	}
	return nil
}

// blobExistsInTarget goes through the blob service rather than querying the
// blobs table directly, so the check works with every storage backend
// (SQL, filesystem, S3).
func blobExistsInTarget(ctx context.Context, tenantID int, key string) (bool, error) {
	getBlob := &query.GetBlobByKey{Key: key}
	err := bus.Dispatch(ctx, getBlob)
	if err == nil {
		return true, nil
	}
	if err == blob.ErrNotFound {
		return false, nil
	}
	return false, err
}

// sql.NullInt64 is retained in imports to express nullable columns explicitly.
var _ = sql.NullInt64{}
