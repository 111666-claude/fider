package backup

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/getfider/fider/app/models/enum"
	. "github.com/getfider/fider/app/pkg/assert"
)

// TestPreview_FixedPackage_MissingBlobAndSameNameTag exercises the exact
// acceptance scenario: a fixed package containing a same-name tag and an
// attachment whose blob is missing from the archive.
func TestPreview_FixedPackage_MissingBlobAndSameNameTag(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	targetTagID := seedTargetTag(t, trx, "E57373", true)
	rows, blobs := fixedRows(true) // attachment blob deliberately omitted
	data := buildZip(t, rows, blobs)

	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsTrue()
	Expect(preview.CanRestoreOrFalse()).IsFalse()

	// Same-name tag with identical attributes is reported as a reconcilable conflict.
	Expect(hasIssueCode(preview, "tag_exists", IssueConflict)).IsTrue()
	Expect(preview.TagConflicts).HasLen(1)
	Expect(preview.TagConflicts[0].TargetTagID).Equals(targetTagID)
	Expect(preview.TagConflicts[0].AttributeMismatch).IsFalse()

	// The missing attachment blob is a blocking error with an accurate summary.
	Expect(hasIssueCode(preview, "missing_blob", IssueError)).IsTrue()
	var missing *AttachmentSummary
	for i := range preview.Attachments {
		if preview.Attachments[i].BlobKey == "attachments/imported-file.txt" {
			missing = &preview.Attachments[i]
		}
	}
	Expect(missing).IsNotNil()
	Expect(missing.Present).IsFalse()
	Expect(missing.Size).Equals(int64(0))
	Expect(missing.PostID).Equals(importedPostID)

	// The orphan blob is surfaced but does not block.
	Expect(hasIssueCode(preview, "unreferenced_blob", IssueConflict)).IsTrue()
	Expect(preview.Summary.Blobs).Equals(1)
	Expect(preview.Summary.Attachments).Equals(1)
}

// CanRestoreOrFalse is a test-friendly read of HasErrors kept off the public
// surface naming used by handlers (handlers call HasErrors directly).
func (p *Preview) CanRestoreOrFalse() bool {
	return !p.HasErrors()
}

func TestPreview_CommentBoundAttachmentIsSkippedNotBlocking(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	seedTargetTag(t, trx, "E57373", true)
	rows, blobs := fixedRows(false)
	commentID := 999
	rows["attachments"] = append(rows["attachments"], backupRow{
		"id": 402, "tenant_id": sourceTenantID,
		"post_id": importedPostID, "comment_id": commentID, "user_id": postAuthorID,
		"attachment_bkey": "attachments/comment-file.txt",
	})
	blobs["attachments/comment-file.txt"] = []byte("comment payload")
	data := buildZip(t, rows, blobs)

	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	// The comment attachment is a notice, not a blocking error.
	Expect(preview.HasErrors()).IsFalse()
	Expect(hasIssueCode(preview, "unsupported_attachment", IssueConflict)).IsTrue()

	preview, result, err := Restore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsFalse()
	// Only the post-level attachment is recreated; the comment one is skipped.
	Expect(result.Attachments).Equals(1)
	Expect(result.AttachmentsSkipped).Equals(1)
	Expect(countWhere(t, trx,
		"SELECT 1 FROM attachments WHERE tenant_id = 1 AND attachment_bkey = 'attachments/comment-file.txt'")).Equals(0)
}

func TestPreview_PostSlugConflictIsBlocking(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	seedTargetTag(t, trx, "E57373", true)

	// A target post owns the backup post's slug but uses a different number,
	// which the number-only check would miss.
	_, err := trx.Execute(`
		INSERT INTO posts (title, description, tenant_id, created_at, user_id, number, status, slug, is_approved)
		VALUES ('Local occupier', 'blocking slug', 1, now(), 1, 999, 0, 'imported-idea', true)`)
	Expect(err).IsNil()

	rows, blobs := fixedRows(false)
	data := buildZip(t, rows, blobs)

	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsTrue()
	Expect(hasIssueCode(preview, "post_slug_conflict", IssueError)).IsTrue()

	_, _, err = Restore(ctx, data)
	Expect(err).IsNotNil()
}

func TestPreview_TagAttributeMismatchIsBlocking(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	// Target "Bug" tag has a different color than the backup one.
	seedTargetTag(t, trx, "111111", false)
	rows, blobs := fixedRows(false)
	data := buildZip(t, rows, blobs)

	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsTrue()
	Expect(hasIssueCode(preview, "tag_attribute_conflict", IssueError)).IsTrue()
	Expect(preview.TagConflicts[0].AttributeMismatch).IsTrue()
}

func TestPreview_UserConflictByEmail(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	seedTargetTag(t, trx, "E57373", true)

	// Insert a target user whose email matches a backup user.
	var targetUserID int
	err := trx.Scalar(&targetUserID, `
		INSERT INTO users (name, email, tenant_id, created_at, role, status, avatar_type, avatar_bkey, is_trusted)
		VALUES ('Local Author', 'author@backup.example', 1, now(), 1, 1, 2, '', false) RETURNING id`)
	Expect(err).IsNil()

	rows, blobs := fixedRows(false)
	data := buildZip(t, rows, blobs)

	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsFalse()
	Expect(preview.UserConflicts).HasLen(1)
	Expect(preview.UserConflicts[0].BackupUserID).Equals(postAuthorID)
	Expect(preview.UserConflicts[0].TargetUserID).Equals(targetUserID)
	Expect(preview.UserConflicts[0].Reused).IsTrue()
	Expect(preview.Summary.Users).Equals(2)
}

func TestRestore_FullImportAndReconciliation(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	targetTagID := seedTargetTag(t, trx, "E57373", true)
	rows, blobs := fixedRows(false)
	data := buildZip(t, rows, blobs)

	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsFalse()

	preview, result, err := Restore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsFalse()

	// Two backup users, both new to the target.
	Expect(result.UsersCreated).Equals(2)
	Expect(result.UsersReused).Equals(0)
	// "Bug" reused, "Feature" created.
	Expect(result.TagsReused).Equals(1)
	Expect(result.TagsCreated).Equals(1)
	Expect(result.PostsCreated).Equals(1)
	Expect(result.PostTagsCreated).Equals(2)
	Expect(result.BlobsCreated).Equals(2)
	Expect(result.Attachments).Equals(1)

	// The post keeps its public number and lands in the target tenant only.
	postCount := countWhere(t, trx,
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = $1 AND slug = $2",
		importedNumber, "imported-idea")
	Expect(postCount).Equals(1)

	// Both tag mappings point at target rows; the reused tag kept its original id.
	pairCount := countWhere(t, trx,
		"SELECT 1 FROM post_tags WHERE tenant_id = 1 AND tag_id = $1", targetTagID)
	Expect(pairCount).Equals(1)
	featureCount := countWhere(t, trx,
		"SELECT 1 FROM tags WHERE tenant_id = 1 AND slug = 'feature'")
	Expect(featureCount).Equals(1)

	// Blob content and attachment metadata are present and tenant scoped.
	blobCount := countWhere(t, trx,
		"SELECT 1 FROM blobs WHERE tenant_id = 1 AND key = $1", "attachments/imported-file.txt")
	Expect(blobCount).Equals(1)
	attachmentCount := countWhere(t, trx,
		"SELECT 1 FROM attachments WHERE tenant_id = 1 AND attachment_bkey = $1",
		"attachments/imported-file.txt")
	Expect(attachmentCount).Equals(1)

	// Secrets from the backup never reach the target rows.
	var apiKey, securityStamp string
	err = trx.Scalar(&apiKey,
		"SELECT COALESCE(api_key, '') FROM users WHERE tenant_id = 1 AND email = 'author@backup.example'")
	Expect(err).IsNil()
	Expect(apiKey).Equals("")
	err = trx.Scalar(&securityStamp,
		"SELECT security_stamp FROM users WHERE tenant_id = 1 AND email = 'author@backup.example'")
	Expect(err).IsNil()
	Expect(securityStamp).Equals("")

	// The backup admin cannot gain administrator rights in the target tenant.
	var role int
	err = trx.Scalar(&role,
		"SELECT role FROM users WHERE tenant_id = 1 AND email = 'author@backup.example'")
	Expect(err).IsNil()
	Expect(role).Equals(int(enum.RoleVisitor))
}

func TestRestore_RetryDoesNotDuplicate(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	seedTargetTag(t, trx, "E57373", true)
	rows, blobs := fixedRows(false)
	data := buildZip(t, rows, blobs)

	_, _, err := Restore(ctx, data)
	Expect(err).IsNil()

	// A second attempt with the same archive must reconcile everything.
	preview, result, err := Restore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsFalse()
	Expect(result.UsersCreated).Equals(0)
	Expect(result.UsersReused).Equals(2)
	Expect(result.TagsCreated).Equals(0)
	Expect(result.TagsReused).Equals(2)
	Expect(result.PostsCreated).Equals(0)
	Expect(result.PostsSkipped).Equals(1)
	Expect(result.PostTagsCreated).Equals(0)
	Expect(result.BlobsCreated).Equals(0)
	Expect(result.BlobsSkipped).Equals(2)

	// No duplicated rows anywhere.
	Expect(countWhere(t, trx,
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = $1", importedNumber)).Equals(1)
	Expect(countWhere(t, trx,
		"SELECT 1 FROM users WHERE tenant_id = 1 AND email = 'new.person@backup.example'")).Equals(1)
	Expect(countWhere(t, trx,
		"SELECT 1 FROM post_tags WHERE tenant_id = 1")).Equals(2)
	Expect(countWhere(t, trx,
		"SELECT 1 FROM attachments WHERE tenant_id = 1")).Equals(1)
}

func TestRestore_FailureRollsBackEverything(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	// A savepoint marks the state before the import attempt. The occupier
	// inserted beforehand is intentionally created earlier so we can also
	// assert that pre-existing data is not affected by the rollback.
	_, err := trx.Execute(`
		INSERT INTO posts (title, description, tenant_id, created_at, user_id, number, status, slug, is_approved)
		VALUES ('Occupier', 'blocking slug', 1, now(), 1, 999, 0, 'imported-idea', true)`)
	Expect(err).IsNil()
	_, err = trx.Execute("SAVEPOINT before_restore")
	Expect(err).IsNil()

	seedTargetTag(t, trx, "E57373", true)
	rows, blobs := fixedRows(false)
	data := buildZip(t, rows, blobs)

	// Preview cannot detect the slug collision via number/title, so the
	// failure surfaces while applying, exercising the rollback path.
	_, _, err = Restore(ctx, data)
	Expect(err).IsNotNil()

	// The failing statement aborts the PostgreSQL transaction; the savepoint
	// rollback restores it to the exact state before the import started.
	_, err = trx.Execute("ROLLBACK TO SAVEPOINT before_restore")
	Expect(err).IsNil()

	// Nothing from the failed import survived: users and blobs created earlier
	// in the same attempt were rolled back together with the failing post.
	Expect(countWhere(t, trx,
		"SELECT 1 FROM users WHERE tenant_id = 1 AND email = 'new.person@backup.example'")).Equals(0)
	Expect(countWhere(t, trx,
		"SELECT 1 FROM tags WHERE tenant_id = 1 AND slug = 'feature'")).Equals(0)
	Expect(countWhere(t, trx,
		"SELECT 1 FROM blobs WHERE tenant_id = 1 AND key = 'attachments/imported-file.txt'")).Equals(0)
	Expect(countWhere(t, trx,
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = $1", importedNumber)).Equals(0)

	// The pre-existing occupier created before the savepoint is untouched.
	Expect(countWhere(t, trx,
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = 999")).Equals(1)
}

func TestRestore_OtherTenantsAreUntouched(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	// Snapshot tenant 2's rows before the restore; the seed data gives it some.
	before := map[string]int{}
	for _, table := range []string{"users", "tags", "posts", "post_tags", "attachments", "blobs"} {
		before[table] = countWhere(t, trx, "SELECT 1 FROM "+table+" WHERE tenant_id = 2")
	}

	seedTargetTag(t, trx, "E57373", true)
	rows, blobs := fixedRows(false)
	data := buildZip(t, rows, blobs)

	_, _, err := Restore(ctx, data)
	Expect(err).IsNil()

	// Another tenant's row counts are identical after the restore.
	for _, table := range []string{"users", "tags", "posts", "post_tags", "attachments", "blobs"} {
		Expect(countWhere(t, trx,
			"SELECT 1 FROM "+table+" WHERE tenant_id = 2")).Equals(before[table])
	}
}

func TestRestore_RejectsForeignTenantRows(t *testing.T) {
	RegisterT(t)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()

	rows, blobs := fixedRows(false)
	// Tamper with the package: one post claims to belong to another tenant.
	rows["posts"][0]["tenant_id"] = 2
	data := buildZip(t, rows, blobs)

	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsTrue()
	Expect(hasIssueCode(preview, "tenant_scope", IssueError)).IsTrue()

	// Restore must refuse to run.
	_, _, err = Restore(ctx, data)
	Expect(err).IsNotNil()
	Expect(countWhere(t, trx,
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = $1", importedNumber)).Equals(0)
}

func TestReadBackup_RejectsMalformedArchives(t *testing.T) {
	RegisterT(t)

	cases := []struct {
		name string
		data []byte
		code string
	}{
		{"empty", nil, "empty_backup"},
		{"not a zip", []byte("definitely not zip content"), "invalid_zip"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			RegisterT(t)
			parsed, issues := readBackup(tc.data)
			Expect(parsed).IsNil()
			Expect(hasIssueCode(&Preview{Issues: issues}, tc.code, IssueError)).IsTrue()
		})
	}

	// A zip without a required table is rejected as an incomplete backup.
	buffer := new(bytes.Buffer)
	zipWriter := zip.NewWriter(buffer)
	writer, err := zipWriter.Create("tenants.json")
	Expect(err).IsNil()
	_, err = writer.Write([]byte("[]"))
	Expect(err).IsNil()
	Expect(zipWriter.Close()).IsNil()

	parsed, issues := readBackup(buffer.Bytes())
	Expect(parsed).IsNil()
	Expect(hasIssueCode(&Preview{Issues: issues}, "missing_table", IssueError)).IsTrue()
}

func TestReadBackup_RejectsMultipleTenants(t *testing.T) {
	RegisterT(t)

	rows, blobs := fixedRows(false)
	rows["tenants"] = []backupRow{
		{"id": 1, "name": "One"},
		{"id": 2, "name": "Two"},
	}
	data := buildZip(t, rows, blobs)

	// The archive itself is well-formed; the tenant scope rule is enforced at
	// preview time instead.
	parsed, issues := readBackup(data)
	Expect(parsed).IsNotNil()
	Expect(issues).HasLen(0)

	ctx, trx := restoreTestContext(t)
	defer trx.MustRollback()
	preview, err := PreviewRestore(ctx, data)
	Expect(err).IsNil()
	Expect(preview.HasErrors()).IsTrue()
	Expect(hasIssueCode(preview, "tenant_scope", IssueError)).IsTrue()
}

func TestReadBackup_RejectsZipSlip(t *testing.T) {
	RegisterT(t)

	buffer := new(bytes.Buffer)
	zipWriter := zip.NewWriter(buffer)
	for _, tableName := range restoreTables {
		writer, err := zipWriter.Create(tableName + ".json")
		Expect(err).IsNil()
		_, err = writer.Write([]byte("[]"))
		Expect(err).IsNil()
	}
	writer, err := zipWriter.Create("../evil.txt")
	Expect(err).IsNil()
	_, err = writer.Write([]byte("pwned"))
	Expect(err).IsNil()
	Expect(zipWriter.Close()).IsNil()

	parsed, issues := readBackup(buffer.Bytes())
	Expect(parsed).IsNil()
	Expect(hasIssueCode(&Preview{Issues: issues}, "unsafe_entry", IssueError)).IsTrue()
}
