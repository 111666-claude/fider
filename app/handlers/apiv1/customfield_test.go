package apiv1_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/env"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/mock"

	. "github.com/getfider/fider/app/pkg/assert"
)

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode response %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestCustomFieldHandler_CreateSuccess(t *testing.T) {
	RegisterT(t)

	var created *cmd.CreateCustomField
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = &entity.Tag{ID: 7, Name: "Bug", Slug: "bug", IsPublic: true}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetCustomFieldByKey) error {
		return app.ErrNotFound
	})
	bus.AddHandler(func(ctx context.Context, q *query.ListCustomFields) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.CreateCustomField) error {
		created = c
		c.Result = &entity.CustomField{ID: 42, Key: c.Key, Name: c.Name, Type: c.Type, Revision: 1, TagSlugs: c.TagSlugs}
		return nil
	})

	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow)
	code, rec := server.ExecutePost(apiv1.CreateCustomField(), `{
		"key": "version", "name": "Affected Version", "type": "version",
		"required": true, "adminOnly": false, "sortOrder": 1, "tags": ["bug"]
	}`)

	Expect(code).Equals(http.StatusOK)
	Expect(created).IsNotNil()
	Expect(created.Key).Equals("version")
	Expect(created.Type).Equals("version")
	Expect(created.Required).IsTrue()
	Expect(created.TagSlugs).HasLen(1)
	Expect(created.TagSlugs[0]).Equals("bug")

	body := decodeBody(t, rec)
	Expect(body["key"]).Equals("version")
	Expect(int(body["id"].(float64))).Equals(42)
}

func TestCustomFieldHandler_CreateValidationErrors(t *testing.T) {
	RegisterT(t)

	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow)
	code, rec := server.ExecutePost(apiv1.CreateCustomField(), `{
		"key": "Bad Key", "name": "", "type": "nope", "tags": []
	}`)

	Expect(code).Equals(http.StatusBadRequest)
	body := decodeBody(t, rec)
	errs, ok := body["errors"].([]any)
	Expect(ok).IsTrue()
	fields := map[string]bool{}
	for _, item := range errs {
		e := item.(map[string]any)
		fields[e["field"].(string)] = true
	}
	Expect(fields["key"]).IsTrue()
	Expect(fields["name"]).IsTrue()
	Expect(fields["type"]).IsTrue()
	Expect(fields["tags"]).IsTrue()
}

func TestCustomFieldHandler_UpdateConflictReturns409(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetCustomFieldByID) error {
		q.Result = &entity.CustomField{ID: 9, Key: "version", Name: "Old", Type: "version", Revision: 2}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = &entity.Tag{ID: 7, Slug: "bug"}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.UpdateCustomField) error {
		c.Result = &entity.CustomField{ID: 9, Key: "version", Name: "Current", Type: "version", Revision: 2}
		return errors.Wrap(app.ErrConflict, "stale revision")
	})

	server := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("id", "9")

	code, rec := server.ExecutePost(apiv1.UpdateCustomField(), `{
		"name": "New Name", "type": "version", "required": true, "tags": ["bug"], "revision": 1
	}`)

	Expect(code).Equals(http.StatusConflict)
	body := decodeBody(t, rec)
	Expect(int(body["revision"].(float64))).Equals(2)
	current := body["current"].(map[string]any)
	Expect(int(current["revision"].(float64))).Equals(2)
	errs := body["errors"].([]any)
	Expect(errs[0].(map[string]any)["field"]).Equals("revision")
}

func TestCustomFieldHandler_PublicConfigFiltersAdminOnly(t *testing.T) {
	RegisterT(t)

	fieldHandler := func(ctx context.Context, q *query.GetCustomFieldsForTags) error {
		q.Result = []*entity.CustomField{
			{ID: 1, Key: "version", Name: "Version", Type: "version", IsActive: true, TagSlugs: []string{"bug"}},
			{ID: 2, Key: "internal", Name: "Internal", Type: "text", AdminOnly: true, IsActive: true, TagSlugs: []string{"bug"}},
		}
		return nil
	}

	// Anonymous / member view: admin-only field is stripped. Register the mock
	// after mock.NewServer, whose constructor installs a default empty handler.
	memberServer := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		WithURL("http://demo.test.fider.io/api/v1/custom-fields?tags=bug")
	bus.AddHandler(fieldHandler)
	code, rec := memberServer.Execute(apiv1.ListApplicableCustomFields())
	Expect(code).Equals(http.StatusOK)
	var memberFields []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &memberFields); err != nil {
		t.Fatal(err)
	}
	Expect(len(memberFields)).Equals(1)
	Expect(memberFields[0]["key"]).Equals("version")

	// Admin view sees both.
	adminServer := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		WithURL("http://demo.test.fider.io/api/v1/custom-fields?tags=bug")
	bus.AddHandler(fieldHandler)
	code, rec = adminServer.Execute(apiv1.ListApplicableCustomFields())
	Expect(code).Equals(http.StatusOK)
	var adminFields []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &adminFields); err != nil {
		t.Fatal(err)
	}
	Expect(len(adminFields)).Equals(2)
}

func TestCreatePostHandler_CustomFieldsObjectShape(t *testing.T) {
	RegisterT(t)
	oldFlag := env.Config.PostCreationWithTagsEnabled
	env.Config.PostCreationWithTagsEnabled = true
	t.Cleanup(func() { env.Config.PostCreationWithTagsEnabled = oldFlag })

	var captured *cmd.AddNewPost
	versionField := &entity.CustomField{ID: 10, Key: "version", Name: "Affected Version", Type: "version", Required: true, TagSlugs: []string{"bug"}}

	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow)

	// Override the mock server's default empty field handler.
	bus.AddHandler(func(ctx context.Context, q *query.GetCustomFieldsForTags) error {
		q.Result = []*entity.CustomField{versionField}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = &entity.Tag{ID: 7, Name: "Bug", Slug: "bug", IsPublic: true}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostBySlug) error { return app.ErrNotFound })
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewPost) error {
		captured = c
		c.Result = &entity.Post{ID: 1, Number: 1, Title: c.Title}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.UploadImages) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.SetAttachments) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.AddVote) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.AssignTag) error { return nil })

	code, _ := server.ExecutePost(apiv1.CreatePost(), `{
		"title": "A bug with a valid version",
		"description": "desc",
		"tags": ["bug"],
		"customFields": {"version": "1.4.2"}
	}`)
	Expect(code).Equals(http.StatusOK)
	Expect(captured).IsNotNil()
	Expect(len(captured.CustomFields)).Equals(1)
	Expect(captured.CustomFields[0].FieldID).Equals(10)
	Expect(captured.CustomFields[0].Value).Equals("1.4.2")
}

func TestCreatePostHandler_CustomFieldsArrayShapeAndIllegalValue(t *testing.T) {
	RegisterT(t)
	oldFlag := env.Config.PostCreationWithTagsEnabled
	env.Config.PostCreationWithTagsEnabled = true
	t.Cleanup(func() { env.Config.PostCreationWithTagsEnabled = oldFlag })

	versionField := &entity.CustomField{ID: 10, Key: "version", Name: "Affected Version", Type: "version", Required: true, TagSlugs: []string{"bug"}}

	// Array payload with a valid semver is accepted and normalized.
	var captured *cmd.AddNewPost
	server := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow)
	bus.AddHandler(func(ctx context.Context, q *query.GetCustomFieldsForTags) error {
		q.Result = []*entity.CustomField{versionField}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = &entity.Tag{ID: 7, Slug: "bug", IsPublic: true}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostBySlug) error { return app.ErrNotFound })
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewPost) error {
		captured = c
		c.Result = &entity.Post{ID: 1, Number: 1, Title: c.Title}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.UploadImages) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.SetAttachments) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.AddVote) error { return nil })
	bus.AddHandler(func(ctx context.Context, c *cmd.AssignTag) error { return nil })

	code, _ := server.ExecutePost(apiv1.CreatePost(), `{
		"title": "A bug using array shaped fields",
		"tags": ["bug"],
		"customFields": [{"key": "version", "value": "2.0.0-rc.1"}]
	}`)
	Expect(code).Equals(http.StatusOK)
	Expect(len(captured.CustomFields)).Equals(1)
	Expect(captured.CustomFields[0].Value).Equals("2.0.0-rc.1")

	// The same field with an illegal version is a 400 with a field-scoped error.
	badServer := mock.NewServer().OnTenant(mock.DemoTenant).AsUser(mock.JonSnow)
	bus.AddHandler(func(ctx context.Context, q *query.GetCustomFieldsForTags) error {
		q.Result = []*entity.CustomField{versionField}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetTagBySlug) error {
		q.Result = &entity.Tag{ID: 7, Slug: "bug", IsPublic: true}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostBySlug) error { return app.ErrNotFound })

	code, rec := badServer.ExecutePost(apiv1.CreatePost(), `{
		"title": "A bug with an illegal version",
		"tags": ["bug"],
		"customFields": {"version": "not-a-version"}
	}`)
	Expect(code).Equals(http.StatusBadRequest)
	body := decodeBody(t, rec)
	errs := body["errors"].([]any)
	found := false
	for _, item := range errs {
		e := item.(map[string]any)
		if e["field"] == "customFields.version" {
			found = true
		}
	}
	Expect(found).IsTrue()
}
