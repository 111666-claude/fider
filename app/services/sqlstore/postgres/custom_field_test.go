package postgres_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/validate"
	"github.com/getfider/fider/app/pkg/web"

	. "github.com/getfider/fider/app/pkg/assert"
)

// cmdValues maps validated action values to the command payload.
func cmdValues(resolved []actions.ResolvedCustomFieldValue) []*cmd.PostCustomFieldValue {
	values := make([]*cmd.PostCustomFieldValue, 0, len(resolved))
	for _, item := range resolved {
		values = append(values, &cmd.PostCustomFieldValue{FieldID: item.Field.ID, Value: item.Value})
	}
	return values
}

func hasField(errs []validate.ErrorItem, field string) bool {
	for _, e := range errs {
		if e.Field == field {
			return true
		}
	}
	return false
}

func messageForField(errs []validate.ErrorItem, field string) string {
	for _, e := range errs {
		if e.Field == field {
			return e.Message
		}
	}
	return ""
}

func findCF(values []*entity.CustomFieldValue, key string) *entity.CustomFieldValue {
	for _, cf := range values {
		if cf.Key == key {
			return cf
		}
	}
	return nil
}

func findValue(values []*entity.CustomFieldValue, key string) string {
	cf := findCF(values, key)
	if cf == nil {
		return ""
	}
	return cf.Value
}

// TestCustomField_TagScopedValidationAndVisibility walks the exact scenario from
// the task: a required version field bound to the Bug tag, no field for Idea,
// an illegal version rejected, edit parity, affected-post preview before
// offline, historical values retained and admin-only values hidden.
func TestCustomField_TagScopedValidationAndVisibility(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	ctx := jonSnowCtx

	// --- Tags: Bug and Idea ---
	addBug := &cmd.AddNewTag{Name: "Bug", Color: "E13939", IsPublic: true}
	bus.MustDispatch(ctx, addBug)
	bugTag := addBug.Result
	addIdea := &cmd.AddNewTag{Name: "Idea", Color: "3B82F6", IsPublic: true}
	bus.MustDispatch(ctx, addIdea)
	ideaTag := addIdea.Result
	Expect(bugTag.Slug).Equals("bug")
	Expect(ideaTag.Slug).Equals("idea")

	// --- Fields: required version on Bug + admin-only internal note on Bug ---
	createVersion := &cmd.CreateCustomField{
		Key: "version", Name: "Affected Version", Type: "version",
		Required: true, AdminOnly: false, SortOrder: 1,
		TagSlugs:  []string{"bug"},
		CreatedBy: jonSnow,
	}
	bus.MustDispatch(ctx, createVersion)
	versionField := createVersion.Result
	Expect(versionField.ID).NotEquals(0)
	Expect(versionField.Revision).Equals(int64(1))
	Expect(len(versionField.TagSlugs)).Equals(1)
	Expect(versionField.TagSlugs[0]).Equals("bug")

	createInternal := &cmd.CreateCustomField{
		Key: "internal_severity", Name: "Internal Severity", Type: "text",
		Required: false, AdminOnly: true, SortOrder: 2,
		TagSlugs:  []string{"bug"},
		CreatedBy: jonSnow,
	}
	bus.MustDispatch(ctx, createInternal)
	internalField := createInternal.Result
	Expect(internalField.AdminOnly).IsTrue()

	// --- Management action rejects bad configuration ---
	badAction := &actions.CreateCustomField{Key: "Bad-Key", Name: "X", Type: "nope", Tags: []string{"bug"}}
	Expect(badAction.OnPreExecute(ctx)).IsNil()
	badResult := badAction.Validate(ctx, jonSnow)
	Expect(badResult.Ok).IsFalse()
	Expect(hasField(badResult.Errors, "key")).IsTrue()
	Expect(hasField(badResult.Errors, "type")).IsTrue()

	// --- Bug post with a valid version + admin-only value (as admin) ---
	validBug := &actions.CreateNewPost{
		Title:        "Bug report with a valid version number",
		Description:  "Steps to reproduce...",
		TagSlugs:     []string{"bug"},
		CustomFields: actions.CustomFieldsInput{{Key: "version", Value: "1.4.2"}, {Key: "internal_severity", Value: "P1"}},
	}
	Expect(validBug.OnPreExecute(ctx)).IsNil()
	validResult := validBug.Validate(ctx, jonSnow)
	Expect(validResult.Ok).IsTrue()
	if !validResult.Ok {
		t.Fatalf("expected valid Bug submission to pass: %+v", validResult.Errors)
	}

	addBugPost := &cmd.AddNewPost{
		Title:        validBug.Title,
		Description:  validBug.Description,
		CustomFields: cmdValues(validBug.ResolvedCustomFields),
	}
	bus.MustDispatch(ctx, addBugPost)
	bugPost := addBugPost.Result
	bus.MustDispatch(ctx, &cmd.AssignTag{Tag: bugTag, Post: bugPost})

	// Admin sees both values.
	asAdmin := &query.GetPostByNumber{Number: bugPost.Number}
	bus.MustDispatch(jonSnowCtx, asAdmin)
	Expect(findValue(asAdmin.Result.CustomFields, "version")).Equals("1.4.2")
	Expect(findValue(asAdmin.Result.CustomFields, "internal_severity")).Equals("P1")

	// A regular member sees the public version but NOT the admin-only field.
	asMember := &query.GetPostByNumber{Number: bugPost.Number}
	bus.MustDispatch(aryaStarkCtx, asMember)
	Expect(findValue(asMember.Result.CustomFields, "version")).Equals("1.4.2")
	Expect(findValue(asMember.Result.CustomFields, "internal_severity")).Equals("")
	for _, cf := range asMember.Result.CustomFields {
		Expect(cf.AdminOnly).IsFalse()
	}

	// --- Idea post needs no version (field is not bound to idea) ---
	ideaPostAction := &actions.CreateNewPost{
		Title:       "An idea that does not need a version",
		Description: "Just a feature suggestion.",
		TagSlugs:    []string{"idea"},
	}
	Expect(ideaPostAction.OnPreExecute(ctx)).IsNil()
	ideaResult := ideaPostAction.Validate(ctx, aryaStark)
	Expect(ideaResult.Ok).IsTrue()
	if !ideaResult.Ok {
		t.Fatalf("expected Idea submission without version to pass: %+v", ideaResult.Errors)
	}
	addIdeaPost := &cmd.AddNewPost{Title: ideaPostAction.Title, Description: ideaPostAction.Description}
	bus.MustDispatch(aryaStarkCtx, addIdeaPost)
	bus.MustDispatch(aryaStarkCtx, &cmd.AssignTag{Tag: ideaTag, Post: addIdeaPost.Result})

	// --- Illegal version is rejected with a field-scoped error ---
	illegalTitle := "Bug report with an illegal version number"
	illegalBug := &actions.CreateNewPost{
		Title:        illegalTitle,
		Description:  "The version is malformed.",
		TagSlugs:     []string{"bug"},
		CustomFields: actions.CustomFieldsInput{{Key: "version", Value: "not-a-version"}},
	}
	Expect(illegalBug.OnPreExecute(ctx)).IsNil()
	illegalResult := illegalBug.Validate(ctx, jonSnow)
	Expect(illegalResult.Ok).IsFalse()
	Expect(hasField(illegalResult.Errors, "customFields.version")).IsTrue()
	Expect(strings.Contains(messageForField(illegalResult.Errors, "customFields.version"), "version")).IsTrue()

	// --- Missing required version is rejected ---
	missingTitle := "Bug report missing the version field"
	missingBug := &actions.CreateNewPost{Title: missingTitle, TagSlugs: []string{"bug"}}
	Expect(missingBug.OnPreExecute(ctx)).IsNil()
	missingResult := missingBug.Validate(ctx, jonSnow)
	Expect(missingResult.Ok).IsFalse()
	Expect(hasField(missingResult.Errors, "customFields.version")).IsTrue()

	// The rejected submissions must not have created posts.
	countPosts := &query.SearchPosts{View: "all", Limit: "all"}
	bus.MustDispatch(demoTenantCtx, countPosts)
	for _, p := range countPosts.Result {
		if p.Title == illegalTitle || p.Title == missingTitle {
			t.Fatalf("rejected post was persisted: number %d", p.Number)
		}
	}

	// --- Edit API enforces the same rules and updates the value ---
	editAction := &actions.UpdatePost{
		Number:       bugPost.Number,
		Title:        bugPost.Title,
		Description:  "Updated reproduction steps.",
		CustomFields: actions.CustomFieldsInput{{Key: "version", Value: "1.4.3"}},
	}
	Expect(editAction.OnPreExecute(ctx)).IsNil()
	editResult := editAction.Validate(ctx, jonSnow)
	Expect(editResult.Ok).IsTrue()
	if !editResult.Ok {
		t.Fatalf("expected edit to pass: %+v", editResult.Errors)
	}
	updatePostCmd := &cmd.UpdatePost{
		Post:         editAction.Post,
		Title:        editAction.Title,
		Description:  editAction.Description,
		CustomFields: cmdValues(editAction.ResolvedCustomFields),
	}
	bus.MustDispatch(ctx, updatePostCmd)

	edited := &query.GetPostByNumber{Number: bugPost.Number}
	bus.MustDispatch(jonSnowCtx, edited)
	Expect(findValue(edited.Result.CustomFields, "version")).Equals("1.4.3")

	// Editing with an illegal version is rejected too.
	badEdit := &actions.UpdatePost{
		Number:       bugPost.Number,
		Title:        bugPost.Title,
		CustomFields: actions.CustomFieldsInput{{Key: "version", Value: "v1.2"}},
	}
	Expect(badEdit.OnPreExecute(ctx)).IsNil()
	badEditResult := badEdit.Validate(ctx, jonSnow)
	Expect(badEditResult.Ok).IsFalse()
	Expect(hasField(badEditResult.Errors, "customFields.version")).IsTrue()

	// --- Preview affected posts before taking the field offline ---
	preview := &query.GetCustomFieldAffectedPosts{FieldID: versionField.ID}
	bus.MustDispatch(ctx, preview)
	Expect(preview.Total >= 1).IsTrue()
	foundAffected := false
	for _, p := range preview.Result {
		if p.Number == bugPost.Number {
			foundAffected = true
			Expect(p.Value).Equals("1.4.3")
		}
	}
	Expect(foundAffected).IsTrue()

	// --- Take the version field offline ---
	deactivate := &cmd.SetCustomFieldActive{FieldID: versionField.ID, Active: false, UpdatedBy: jonSnow}
	bus.MustDispatch(ctx, deactivate)
	Expect(deactivate.Result.IsActive).IsFalse()

	// Old posts retain the historical value, and members still cannot see the
	// admin-only field.
	afterOfflineMember := &query.GetPostByNumber{Number: bugPost.Number}
	bus.MustDispatch(aryaStarkCtx, afterOfflineMember)
	historical := findCF(afterOfflineMember.Result.CustomFields, "version")
	Expect(historical).IsNotNil()
	Expect(historical.Value).Equals("1.4.3")
	Expect(historical.IsActive).IsFalse()
	Expect(findValue(afterOfflineMember.Result.CustomFields, "internal_severity")).Equals("")

	// The form configuration no longer returns the inactive field for Bug;
	// the still-active admin-only field is returned at the query layer.
	applicable := &query.GetCustomFieldsForTags{TagSlugs: []string{"bug"}}
	bus.MustDispatch(ctx, applicable)
	Expect(len(applicable.Result)).Equals(1)
	Expect(applicable.Result[0].Key).Equals("internal_severity")

	// The admin management list still contains both fields with history intact.
	adminList := &query.ListCustomFields{}
	bus.MustDispatch(ctx, adminList)
	keys := map[string]bool{}
	for _, f := range adminList.Result {
		keys[f.Key] = true
	}
	Expect(keys["version"]).IsTrue()
	Expect(keys["internal_severity"]).IsTrue()

	// Silence the unused-variable guard for the admin field handle.
	_ = internalField
}

// TestCustomField_ConcurrentConfigCAS verifies optimistic concurrency on the
// management API: two simultaneous updates against the same revision result in
// exactly one success and one conflict, and the revision advances once.
func TestCustomField_ConcurrentConfigCAS(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	fieldKey := "conc_version_" + suffix

	setupCtx, setupTrx := committedTestContext(t, 1, jonSnow)
	addTag := &cmd.AddNewTag{Name: "Conc Bug " + suffix, Color: "123456", IsPublic: true}
	bus.MustDispatch(setupCtx, addTag)
	tagSlug := addTag.Result.Slug
	createField := &cmd.CreateCustomField{
		Key: fieldKey, Name: "Concurrent Version", Type: "version",
		Required: true, TagSlugs: []string{tagSlug}, CreatedBy: jonSnow,
	}
	bus.MustDispatch(setupCtx, createField)
	fieldID := createField.Result.ID
	Expect(setupTrx.Commit()).IsNil()

	t.Cleanup(func() {
		conn := dbx.Connection()
		_, _ = conn.Exec(`DELETE FROM custom_field_tags WHERE custom_field_id = $1`, fieldID)
		_, _ = conn.Exec(`DELETE FROM post_custom_field_values WHERE custom_field_id = $1`, fieldID)
		_, _ = conn.Exec(`DELETE FROM custom_fields WHERE id = $1`, fieldID)
		_, _ = conn.Exec(`DELETE FROM tags WHERE tenant_id = 1 AND slug = $1`, tagSlug)
	})

	barrier := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx, trx := committedTestContext(t, 1, jonSnow)
			<-barrier
			revision := int64(1)
			update := &cmd.UpdateCustomField{
				FieldID: fieldID, Revision: &revision,
				Name: fmt.Sprintf("Concurrent Name %d", i), Type: "version",
				Required: true, TagSlugs: []string{tagSlug}, UpdatedBy: jonSnow,
			}
			err := bus.Dispatch(ctx, update)
			if err == nil {
				err = trx.Commit()
			} else {
				_ = trx.Rollback()
			}
			errs[i] = err
		}(i)
	}
	close(barrier)
	wg.Wait()

	successes, conflicts, other := 0, 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Cause(err) == app.ErrConflict:
			conflicts++
		default:
			other++
			t.Errorf("unexpected concurrent update error: %v", err)
		}
	}
	Expect(successes).Equals(1)
	Expect(conflicts).Equals(1)
	Expect(other).Equals(0)

	// A stale revision is still rejected after the winning update advanced it.
	staleCtx, staleTrx := committedTestContext(t, 1, jonSnow)
	staleRevision := int64(1)
	staleUpdate := &cmd.UpdateCustomField{
		FieldID: fieldID, Revision: &staleRevision, Name: "Stale", Type: "version",
		Required: true, TagSlugs: []string{tagSlug}, UpdatedBy: jonSnow,
	}
	staleErr := bus.Dispatch(staleCtx, staleUpdate)
	Expect(errors.Cause(staleErr)).Equals(app.ErrConflict)
	_ = staleTrx.Rollback()

	// The stored revision is exactly 2 and the winning name is one of the two.
	verifyCtx, verifyTrx := committedTestContext(t, 1, jonSnow)
	get := &query.GetCustomFieldByID{FieldID: fieldID}
	bus.MustDispatch(verifyCtx, get)
	Expect(get.Result.Revision).Equals(int64(2))
	if get.Result.Name != "Concurrent Name 0" && get.Result.Name != "Concurrent Name 1" {
		t.Errorf("unexpected winning name: %q", get.Result.Name)
	}
	Expect(verifyTrx.Commit()).IsNil()
}

// committedTestContext builds a context carrying its own committed transaction
// so goroutines can run independent, real concurrent transactions.
func committedTestContext(t *testing.T, tenantID int, user *entity.User) (context.Context, *dbx.Trx) {
	t.Helper()
	u, _ := url.Parse("http://demo.test.fider.io")
	ctx := context.WithValue(context.Background(), app.RequestCtxKey, web.Request{URL: u})
	trx, err := dbx.BeginTx(ctx)
	Expect(err).IsNil()
	ctx = context.WithValue(ctx, app.TransactionCtxKey, trx)
	ctx = context.WithValue(ctx, app.TenantCtxKey, &entity.Tenant{ID: tenantID})
	if user != nil {
		ctx = context.WithValue(ctx, app.UserCtxKey, user)
	}
	return ctx, trx
}
