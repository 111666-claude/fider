package handlers_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/getfider/fider/app/handlers"
	"github.com/getfider/fider/app/middlewares"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/mock"
)

// minimalBackup builds an empty but structurally valid backup for the demo
// tenant. The restore package itself is exhaustively tested in app/pkg/backup.
// variant 0 uses the shared fixture (post number 888); variant 1 uses distinct
// values so the two write-path tests never observe each other's committed data.
func minimalBackup(t *testing.T, includeBadBlob bool, variant int) []byte {
	t.Helper()

	postNumber := 888
	slug := "restored-post"
	tagSlug := "restored-tag"
	userEmail := "restored.user@backup.example"
	if variant == 1 {
		postNumber = 889
		slug = "restored-post-two"
		tagSlug = "restored-tag-2"
		userEmail = "restored.user.two@backup.example"
	}

	empty := []map[string]any{}
	tenants := []map[string]any{{"id": 1, "name": "Demonstration"}}
	users := []map[string]any{{
		"id": 501 + variant, "tenant_id": 1, "name": "Restored User",
		"email": userEmail, "created_at": "2024-03-01T10:00:00Z",
		"role": 1, "status": 1, "avatar_type": 2, "avatar_bkey": "", "is_trusted": false,
	}}
	tags := []map[string]any{{
		"id": 601 + variant, "tenant_id": 1, "name": "Restored Tag", "slug": tagSlug,
		"color": "ABCDEF", "is_public": true, "created_at": "2024-03-01T10:00:00Z",
	}}
	posts := []map[string]any{{
		"id": 701 + variant, "tenant_id": 1, "title": "Restored post", "slug": slug,
		"description": "body", "created_at": "2024-03-01T10:00:00Z", "user_id": 501 + variant,
		"number": postNumber, "status": 0, "is_approved": true, "language": "english",
		"response": nil, "response_user_id": nil, "response_date": nil, "original_id": nil,
	}}
	attachments := empty
	if includeBadBlob {
		attachments = []map[string]any{{
			"id": 801, "tenant_id": 1, "post_id": 701 + variant, "comment_id": nil,
			"user_id": 501 + variant, "attachment_bkey": "attachments/missing.txt",
		}}
	}

	tables := map[string]any{
		"tenants": tenants, "users": users, "tags": tags, "posts": posts,
		"post_tags": empty, "attachments": attachments,
	}

	buffer := new(bytes.Buffer)
	zipWriter := zip.NewWriter(buffer)
	for name, payload := range tables {
		writer, err := zipWriter.Create(name + ".json")
		Expect(err).IsNil()
		raw, err := json.Marshal(payload)
		Expect(err).IsNil()
		_, err = writer.Write(raw)
		Expect(err).IsNil()
	}
	Expect(zipWriter.Close()).IsNil()
	return buffer.Bytes()
}

func restoreRequestBody(t *testing.T, data []byte) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"content": base64.StdEncoding.EncodeToString(data),
	})
	Expect(err).IsNil()
	return string(body)
}

// issueCodes decodes the issue list returned by a preview response.
func issueCodes(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var issues []map[string]any
	Expect(json.Unmarshal(raw, &issues)).IsNil()
	return issues
}

func hasIssue(issues []map[string]any, code, level string) bool {
	for _, issue := range issues {
		if issue["code"] == code && issue["level"] == level {
			return true
		}
	}
	return false
}

func collaboratorUser() *entity.User {
	return &entity.User{
		ID:     9001,
		Name:   "Collab Person",
		Email:  "collab@example.com",
		Tenant: mock.DemoTenant,
		Status: enum.UserActive,
		Role:   enum.RoleCollaborator,
	}
}

func TestPreviewRestoreBackup_RequiresAdministrator(t *testing.T) {
	RegisterT(t)
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, _ := server.
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark). // visitor
		ExecutePost(handlers.PreviewRestoreBackup(), `{"content":""}`)

	Expect(code).Equals(http.StatusForbidden)
}

func TestPreviewRestoreBackup_CollaboratorForbidden(t *testing.T) {
	RegisterT(t)
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, _ := server.
		OnTenant(mock.DemoTenant).
		AsUser(collaboratorUser()).
		ExecutePost(handlers.PreviewRestoreBackup(), `{"content":""}`)

	Expect(code).Equals(http.StatusForbidden)
}

func TestPreviewRestoreBackup_UnauthenticatedForbidden(t *testing.T) {
	RegisterT(t)
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, _ := server.
		OnTenant(mock.DemoTenant).
		ExecutePost(handlers.PreviewRestoreBackup(), `{"content":""}`)

	Expect(code).Equals(http.StatusForbidden)
}

func TestPreviewRestoreBackup_EmptyBodyIsBadRequest(t *testing.T) {
	RegisterT(t)
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, _ := server.
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewRestoreBackup(), `{}`)

	Expect(code).Equals(http.StatusBadRequest)
}

func TestPreviewRestoreBackup_InvalidBase64IsBadRequest(t *testing.T) {
	RegisterT(t)
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, _ := server.
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewRestoreBackup(), `{"content":"not base64!!"}`)

	Expect(code).Equals(http.StatusBadRequest)
}

func TestPreviewRestoreBackup_ReportsMissingBlobAndBlocks(t *testing.T) {
	RegisterT(t)
	ensureBlobService()
	body := restoreRequestBody(t, minimalBackup(t, true, 0))
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, response := server.
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePostAsJSON(handlers.PreviewRestoreBackup(), body)

	Expect(code).Equals(http.StatusOK)
	var canRestore bool
	Expect(json.Unmarshal(response.Raw("canRestore"), &canRestore)).IsNil()
	Expect(canRestore).IsFalse()
	Expect(hasIssue(issueCodes(t, response.Raw("preview.issues")), "missing_blob", "error")).IsTrue()
}

func TestRestoreBackup_FullFlowThroughWebSetup(t *testing.T) {
	RegisterT(t)
	ensureBlobService()
	t.Cleanup(func() { cleanupRestoreRows(t) })
	body := restoreRequestBody(t, minimalBackup(t, false, 0))

	// WebSetup supplies the real request transaction that the restore commits.
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, response := server.
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePostAsJSON(handlers.RestoreBackup(), body)

	Expect(code).Equals(http.StatusOK)
	Expect(response.Int32("result.postsCreated")).Equals(1)
	Expect(response.Int32("result.tagsCreated")).Equals(1)
	Expect(response.Int32("result.usersCreated")).Equals(1)

	// The data is actually committed and visible to a new transaction.
	verifyTrx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	defer verifyTrx.MustRollback()

	count, err := verifyTrx.Count(
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = 888 AND slug = 'restored-post'")
	Expect(err).IsNil()
	Expect(count).Equals(1)
}

func TestRestoreBackup_RetryIsIdempotentThroughHandler(t *testing.T) {
	RegisterT(t)
	ensureBlobService()
	t.Cleanup(func() { cleanupRestoreRows(t) })
	body := restoreRequestBody(t, minimalBackup(t, false, 1))

	for attempt := 0; attempt < 2; attempt++ {
		server := mock.NewServer()
		server.Use(middlewares.WebSetup())
		code, response := server.
			OnTenant(mock.DemoTenant).
			AsUser(mock.JonSnow).
			ExecutePostAsJSON(handlers.RestoreBackup(), body)
		Expect(code).Equals(http.StatusOK)

		if attempt == 0 {
			Expect(response.Int32("result.postsCreated")).Equals(1)
		} else {
			Expect(response.Int32("result.postsCreated")).Equals(0)
			Expect(response.Int32("result.postsSkipped")).Equals(1)
			Expect(response.Int32("result.usersReused")).Equals(1)
		}
	}

	verifyTrx, err := dbx.BeginTx(context.Background())
	Expect(err).IsNil()
	defer verifyTrx.MustRollback()

	count, err := verifyTrx.Count(
		"SELECT 1 FROM posts WHERE tenant_id = 1 AND number = 889")
	Expect(err).IsNil()
	Expect(count).Equals(1)
	count, err = verifyTrx.Count(
		"SELECT 1 FROM users WHERE tenant_id = 1 AND email = 'restored.user.two@backup.example'")
	Expect(err).IsNil()
	Expect(count).Equals(1)
}

func TestRestoreBackup_NonAdminForbidden(t *testing.T) {
	RegisterT(t)
	server := mock.NewServer()
	server.Use(middlewares.WebSetup())
	code, _ := server.
		OnTenant(mock.DemoTenant).
		AsUser(collaboratorUser()).
		ExecutePost(handlers.RestoreBackup(), `{"content":""}`)

	Expect(code).Equals(http.StatusForbidden)
}
