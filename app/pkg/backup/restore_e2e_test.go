package backup

import (
	"context"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/dbx"
)

// TestEndToEnd_ExportFromOneTenantAndRestoreIntoAnother exercises the real
// migration flow: the existing exporter produces backup.zip for tenant 1, and
// the restore replays it into tenant 2 without either tenant being affected
// beyond the intended import.
func TestEndToEnd_ExportFromOneTenantAndRestoreIntoAnother(t *testing.T) {
	RegisterT(t)
	ensureBlobService()

	// Source side: insert a post, a tag and a blob in tenant 1.
	sourceTrx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	defer sourceTrx.MustRollback()

	var tagID, postID, userID int
	Expect(sourceTrx.Scalar(&tagID, `
		INSERT INTO tags (tenant_id, name, slug, color, is_public, created_at)
		VALUES (1, 'E2E Tag', 'e2e-tag', '123456', true, now()) RETURNING id`)).IsNil()
	Expect(sourceTrx.Scalar(&userID, `
		INSERT INTO users (name, email, tenant_id, created_at, role, status, avatar_type, avatar_bkey)
		VALUES ('E2E Author', 'e2e.author@example.com', 1, now(), 1, 1, 2, '') RETURNING id`)).IsNil()
	Expect(sourceTrx.Scalar(&postID, `
		INSERT INTO posts (title, description, tenant_id, created_at, user_id, number, status, slug, is_approved)
		VALUES ('E2E post', 'desc', 1, now(), $1, 777, 0, 'e2e-post', true) RETURNING id`, userID)).IsNil()
	_, err = sourceTrx.Execute(`
		INSERT INTO post_tags (tag_id, post_id, created_at, created_by_id, tenant_id)
		VALUES ($1, $2, now(), $3, 1)`, tagID, postID, userID)
	Expect(err).IsNil()
	_, err = sourceTrx.Execute(`
		INSERT INTO blobs (tenant_id, key, size, content_type, file, created_at, modified_at)
		VALUES (1, 'attachments/e2e.bin', 3, 'application/octet-stream', '\x010203', now(), now())`)
	Expect(err).IsNil()
	_, err = sourceTrx.Execute(`
		INSERT INTO attachments (tenant_id, post_id, comment_id, user_id, attachment_bkey)
		VALUES (1, $1, NULL, $2, 'attachments/e2e.bin')`, postID, userID)
	Expect(err).IsNil()

	sourceTenant := &entity.Tenant{ID: 1, Status: enum.TenantActive}
	sourceCtx := context.WithValue(context.Background(), app.TenantCtxKey, sourceTenant)
	sourceCtx = context.WithValue(sourceCtx, app.TransactionCtxKey, sourceTrx)

	buffer, err := Create(sourceCtx)
	Expect(err).IsNil()
	Expect(buffer).IsNotNil()

	// Target side: restore the real exporter output into tenant 2.
	targetTrx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	defer targetTrx.MustRollback()

	targetTenant := &entity.Tenant{ID: 2, Name: "Avengers", Subdomain: "avengers", Status: enum.TenantActive}
	targetCtx := context.WithValue(context.Background(), app.TenantCtxKey, targetTenant)
	targetCtx = context.WithValue(targetCtx, app.TransactionCtxKey, targetTrx)

	preview, err := PreviewRestore(targetCtx, buffer.Bytes())
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsFalse()
	Expect(preview.SourceTenantID).Equals(1)
	Expect(preview.Summary.Posts).Equals(1)
	Expect(preview.Summary.Tags).Equals(1)

	preview, result, err := Restore(targetCtx, buffer.Bytes())
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsFalse()
	Expect(result.PostsCreated).Equals(1)
	Expect(result.TagsCreated).Equals(1)
	Expect(result.BlobsCreated).Equals(1)
	Expect(result.Attachments).Equals(1)

	// The content landed in tenant 2, scoped correctly.
	Expect(countWhere(t, targetTrx,
		"SELECT 1 FROM posts WHERE tenant_id = 2 AND number = 777 AND slug = 'e2e-post'")).Equals(1)
	Expect(countWhere(t, targetTrx,
		"SELECT 1 FROM tags WHERE tenant_id = 2 AND slug = 'e2e-tag'")).Equals(1)
	Expect(countWhere(t, targetTrx,
		"SELECT 1 FROM attachments WHERE tenant_id = 2 AND attachment_bkey = 'attachments/e2e.bin'")).Equals(1)
	Expect(countWhere(t, targetTrx,
		"SELECT 1 FROM blobs WHERE tenant_id = 2 AND key = 'attachments/e2e.bin'")).Equals(1)

	// The source tenant keeps exactly its original single post and blob.
	Expect(countWhere(t, sourceTrx,
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = 777")).Equals(1)
	Expect(countWhere(t, sourceTrx,
		"SELECT 1 FROM blobs WHERE tenant_id = 1 AND key = 'attachments/e2e.bin'")).Equals(1)

	// Retrying the same export into the target does not duplicate anything.
	retryPreview, retryResult, err := Restore(targetCtx, buffer.Bytes())
	Expect(err).IsNil()
	Expect(retryPreview.HasErrors()).IsFalse()
	Expect(retryResult.PostsCreated).Equals(0)
	Expect(retryResult.PostsSkipped).Equals(1)
	Expect(retryResult.TagsCreated).Equals(0)
	Expect(countWhere(t, targetTrx,
		"SELECT 1 FROM posts WHERE tenant_id = 2 AND number = 777")).Equals(1)
	Expect(countWhere(t, targetTrx,
		"SELECT 1 FROM attachments WHERE tenant_id = 2")).Equals(1)
}
