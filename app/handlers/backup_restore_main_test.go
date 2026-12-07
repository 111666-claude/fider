package handlers_test

import (
	"context"
	"os"
	"testing"

	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/env"
	blobsql "github.com/getfider/fider/app/services/blob/sql"
)

// TestMain resets the database once for the whole package. Individual tests
// must not call dbx.Seed themselves: the global TRUNCATE it performs
// deadlocks with transactions held by tests running in parallel packages.
func TestMain(m *testing.M) {
	dbx.Seed()
	os.Exit(m.Run())
}

// ensureBlobService registers the SQL blob handlers on the bus. The
// assertion framework calls bus.Reset() at the start of each test, so the
// service must be (re)initialized inside tests that exercise blob code paths.
func ensureBlobService() {
	env.Config.BlobStorage.Type = "sql"
	bus.Init(blobsql.Service{})
}

// cleanupRestoreRows removes data written by the write-path handler tests.
// They are the only tests in this package that commit anything, so cleanup is
// scoped to their distinctive emails, numbers and slugs.
func cleanupRestoreRows(t *testing.T) {
	t.Helper()
	trx, err := dbx.BeginTx(context.Background())
	if err != nil {
		t.Fatalf("failed to open cleanup transaction: %v", err)
	}
	_, _ = trx.Execute("DELETE FROM post_tags WHERE tenant_id = 1 AND post_id IN (SELECT id FROM posts WHERE number IN (888, 889))")
	_, _ = trx.Execute("DELETE FROM attachments WHERE tenant_id = 1 AND post_id IN (SELECT id FROM posts WHERE number IN (888, 889))")
	_, _ = trx.Execute("DELETE FROM posts WHERE tenant_id = 1 AND number IN (888, 889)")
	_, _ = trx.Execute("DELETE FROM tags WHERE tenant_id = 1 AND slug IN ('restored-tag', 'restored-tag-2')")
	_, _ = trx.Execute("DELETE FROM users WHERE tenant_id = 1 AND email IN ('restored.user@backup.example', 'restored.user.two@backup.example')")
	if err := trx.Commit(); err != nil {
		t.Fatalf("failed to commit cleanup: %v", err)
	}
}
