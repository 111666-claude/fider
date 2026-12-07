package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/env"
	blobsql "github.com/getfider/fider/app/services/blob/sql"
)

func TestMain(m *testing.M) {
	dbx.Seed()
	os.Exit(m.Run())
}

// ensureBlobService registers the SQL blob handlers on the bus. It must run
// after assert.RegisterT because the assertion framework calls bus.Reset()
// at the start of every test.
func ensureBlobService() {
	env.Config.BlobStorage.Type = "sql"
	bus.Init(blobsql.Service{})
}

//
// Fixture builders
//

const (
	sourceTenantID = 1
	postAuthorID   = 101
	newUserID      = 102
	bugTagID       = 201
	featureTagID   = 202
	importedPostID = 301
	importedNumber = 42
)

// fixedRows builds the deterministic backup content used across the tests.
// It deliberately contains:
//   - a tag named "Bug" that already exists in the target tenant (same-name tag),
//   - an attachment whose blobs/ payload is omitted when omitBlob is true,
//   - an unreferenced blob,
//   - an admin user whose role must be downgraded on import.
func fixedRows(omitBlob bool) (map[string][]backupRow, map[string][]byte) {
	now := time.Date(2024, 3, 1, 10, 0, 0, 0, time.UTC).Format(time.RFC3339)

	rows := map[string][]backupRow{
		"tenants": {{
			"id":   sourceTenantID,
			"name": "Demonstration",
		}},
		"users": {
			{
				"id": postAuthorID, "tenant_id": sourceTenantID,
				"name": "Backup Author", "email": "author@backup.example",
				"created_at": now, "role": int(enum.RoleAdministrator), "status": int(enum.UserActive),
				"avatar_type": 2, "avatar_bkey": "", "is_trusted": false,
				"api_key": "SUPER-SECRET-KEY", "security_stamp": "SUPER-SECRET-STAMP",
			},
			{
				"id": newUserID, "tenant_id": sourceTenantID,
				"name": "New Person", "email": "new.person@backup.example",
				"created_at": now, "role": int(enum.RoleVisitor), "status": int(enum.UserActive),
				"avatar_type": 2, "avatar_bkey": "", "is_trusted": true,
			},
		},
		"tags": {
			{
				"id": bugTagID, "tenant_id": sourceTenantID,
				"name": "Bug", "slug": "bug", "color": "E57373", "is_public": true,
				"created_at": now,
			},
			{
				"id": featureTagID, "tenant_id": sourceTenantID,
				"name": "Feature", "slug": "feature", "color": "4FC3F7", "is_public": false,
				"created_at": now,
			},
		},
		"posts": {{
			"id": importedPostID, "tenant_id": sourceTenantID,
			"title": "Imported idea", "slug": "imported-idea", "description": "from backup",
			"created_at": now, "user_id": postAuthorID, "number": importedNumber,
			"status": int(enum.PostOpen), "response": nil, "response_user_id": nil,
			"response_date": nil, "original_id": nil, "language": "english", "is_approved": true,
		}},
		"post_tags": {
			{
				"tag_id": bugTagID, "post_id": importedPostID, "tenant_id": sourceTenantID,
				"created_at": now, "created_by_id": postAuthorID,
			},
			{
				"tag_id": featureTagID, "post_id": importedPostID, "tenant_id": sourceTenantID,
				"created_at": now, "created_by_id": postAuthorID,
			},
		},
		"attachments": {{
			"id": 401, "tenant_id": sourceTenantID,
			"post_id": importedPostID, "comment_id": nil, "user_id": postAuthorID,
			"attachment_bkey": "attachments/imported-file.txt",
		}},
	}

	blobs := map[string][]byte{
		"attachments/imported-file.txt": []byte("attachment payload"),
		"attachments/orphan.txt":        []byte("nobody references me"),
	}
	if omitBlob {
		delete(blobs, "attachments/imported-file.txt")
	}
	return rows, blobs
}

// buildZip serializes rows the same way the exporter does: one JSON file per
// table under its bare name, plus blobs/<key> entries.
func buildZip(t *testing.T, rows map[string][]backupRow, blobs map[string][]byte) []byte {
	t.Helper()
	buffer := new(bytes.Buffer)
	zipWriter := zip.NewWriter(buffer)

	for _, tableName := range restoreTables {
		tableRows, ok := rows[tableName]
		if !ok {
			continue
		}
		writer, err := zipWriter.Create(tableName + ".json")
		Expect(err).IsNil()
		raw, err := json.Marshal(tableRows)
		Expect(err).IsNil()
		_, err = writer.Write(raw)
		Expect(err).IsNil()
	}
	for key, content := range blobs {
		writer, err := zipWriter.Create("blobs/" + key)
		Expect(err).IsNil()
		_, err = writer.Write(content)
		Expect(err).IsNil()
	}
	Expect(zipWriter.Close()).IsNil()
	return buffer.Bytes()
}

// restoreTestContext returns a context bound to the seeded demo tenant with
// its own transaction. Callers must roll the transaction back. Tests rely on
// rollback (plus TestMain's single seed) for isolation, so no test issues a
// global dbx.Seed that could deadlock against other packages.
func restoreTestContext(t *testing.T) (context.Context, *dbx.Trx) {
	t.Helper()
	RegisterT(t)
	ensureBlobService()

	trx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()

	tenant := &entity.Tenant{
		ID:        1,
		Name:      "Demonstration",
		Subdomain: "demo",
		Status:    enum.TenantActive,
	}
	ctx := context.WithValue(context.Background(), app.TenantCtxKey, tenant)
	ctx = context.WithValue(ctx, app.TransactionCtxKey, trx)
	return ctx, trx
}

// seedTargetTag inserts the tag the fixed fixture collides with. Color and
// visibility match the backup, so the collision is reconciled by reusing it.
func seedTargetTag(t *testing.T, trx *dbx.Trx, color string, isPublic bool) int {
	t.Helper()
	var id int
	err := trx.Scalar(&id, `
		INSERT INTO tags (tenant_id, name, slug, color, is_public, created_at)
		VALUES (1, 'Bug', 'bug', $1, $2, now()) RETURNING id`, color, isPublic)
	Expect(err).IsNil()
	return id
}

func countWhere(t *testing.T, trx *dbx.Trx, query string, args ...any) int {
	t.Helper()
	count, err := trx.Count(query, args...)
	Expect(err).IsNil()
	return count
}

func hasIssueCode(preview *Preview, code string, level string) bool {
	for _, issue := range preview.Issues {
		if issue.Code == code && issue.Level == level {
			return true
		}
	}
	return false
}
