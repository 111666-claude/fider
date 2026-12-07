package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/handlers"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
	"github.com/getfider/fider/app/pkg/postimport"
)

const importHeader = "number,title,description,created_at,created_by,votes_count,comments_count,status,responded_by,responded_at,response,original_number,original_title,tags"

// batchByKey is the in-memory stand-in for the post_import_batches table.
var batchByKey map[string]*entity.PostImportBatch

// registerImportMocks wires an in-memory tenant so the preview and confirm
// handlers run against controlled data. It returns the AddNewPost commands
// captured during the test.
func registerImportMocks(t *testing.T) *[]*cmd.AddNewPost {
	batchByKey = map[string]*entity.PostImportBatch{}
	created := &[]*cmd.AddNewPost{}

	posts := []*entity.Post{}

	bus.AddHandler(func(ctx context.Context, q *query.GetAllPosts) error {
		q.Result = posts
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetAllTags) error {
		q.Result = []*entity.Tag{
			{ID: 1, Name: "Bug", Slug: "bug", Color: "FF0000", IsPublic: true},
			{ID: 2, Name: "UI", Slug: "ui", Color: "00FF00", IsPublic: true},
		}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetAllUsers) error {
		q.Result = []*entity.User{mock.JonSnow, mock.AryaStark}
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostImportBatch) error {
		batch, ok := batchByKey[q.BatchKey]
		if !ok {
			return app.ErrNotFound
		}
		q.Result = batch
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.SavePostImportBatch) error {
		c.Batch.ID = len(batchByKey) + 1
		batchByKey[c.Batch.BatchKey] = c.Batch
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.MarkPostImportBatchConfirmed) error {
		batch := batchByKey[c.Batch.BatchKey]
		if batch != nil && batch.Status == entity.PostImportBatchStatusPending {
			batch.Status = entity.PostImportBatchStatusConfirmed
			c.Result = true
		} else {
			c.Result = false
		}
		return nil
	})

	nextNumber := 1
	bus.AddHandler(func(ctx context.Context, c *cmd.AddNewPost) error {
		c.Result = &entity.Post{
			ID:          100 + nextNumber,
			Number:      nextNumber,
			Title:       c.Title,
			Description: c.Description,
			Status:      enum.PostOpen,
			User:        mock.JonSnow,
			IsApproved:  true,
		}
		nextNumber++
		*created = append(*created, c)
		posts = append(posts, c.Result)
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.AssignTag) error {
		c.Post.Tags = append(c.Post.Tags, c.Tag.Name)
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.SetPostResponse) error {
		c.Post.Status = c.Status
		return nil
	})

	return created
}

// previewBody builds the JSON request body for a preview/confirm call.
func previewBody(content, onConflict, batchKey string) string {
	body := map[string]string{"content": content}
	if onConflict != "" {
		body["onConflict"] = onConflict
	}
	if batchKey != "" {
		body["batchKey"] = batchKey
	}
	raw, _ := json.Marshal(body)
	return string(raw)
}

func threeRowCSV(badStatus string) string {
	return importHeader + "\n" +
		"1,First post,desc one,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,Bug\n" +
		"2,Second post,desc two,2026-01-01T00:00:00Z,Arya Stark,0,0," + badStatus + ",,,,,,UI\n" +
		"3,Third post,desc three,2026-01-01T00:00:00Z,Jon Snow,0,0,planned,,,,,,\"Bug, UI\""
}

type previewResponse struct {
	BatchKey   string             `json:"batchKey"`
	FileHash   string             `json:"fileHash"`
	OnConflict string             `json:"onConflict"`
	Preview    postimport.Preview `json:"preview"`
}

type confirmResponse struct {
	Created     []map[string]any `json:"created"`
	Skipped     []map[string]any `json:"skipped"`
	AlreadyDone bool             `json:"alreadyDone"`
}

type errorResponse struct {
	Error   string              `json:"error"`
	Preview *postimport.Preview `json:"preview"`
}

func decode[T any](t *testing.T, body string) T {
	var out T
	Expect(json.Unmarshal([]byte(body), &out)).IsNil()
	return out
}

func TestPreviewPostsImport_OneBadRowOfThree(t *testing.T) {
	RegisterT(t)
	registerImportMocks(t)

	code, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewPostsImport(), previewBody(threeRowCSV("wishlisted"), "skip", ""))

	Expect(code).Equals(http.StatusOK)
	resp := decode[previewResponse](t, recorder.Body.String())
	Expect(resp.Preview.TotalRows).Equals(3)
	Expect(resp.Preview.Errors).HasLen(1)
	Expect(resp.Preview.Errors[0].Line).Equals(3)
	Expect(resp.Preview.Errors[0].Field).Equals("status")
	Expect(resp.Preview.Planned).HasLen(2)
	Expect(resp.BatchKey).NotEquals("")
	Expect(resp.FileHash).NotEquals("")
}

func TestConfirmPostsImport_FullFlowWithFixAndIdempotentRetry(t *testing.T) {
	RegisterT(t)
	created := registerImportMocks(t)

	// Step 1: preview with a bad row reports the error and stages a batch.
	_, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewPostsImport(), previewBody(threeRowCSV("wishlisted"), "skip", ""))
	bad := decode[previewResponse](t, recorder.Body.String())
	Expect(bad.Preview.Errors).HasLen(1)

	// The bad preview cannot be confirmed: nothing is created.
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.ConfirmPostsImport(), previewBody(threeRowCSV("wishlisted"), "skip", bad.BatchKey))
	Expect(code).Equals(http.StatusBadRequest)
	Expect(*created).HasLen(0)

	// Step 2: fix the bad status and preview again.
	fixedCSV := threeRowCSV("declined")
	_, recorder = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewPostsImport(), previewBody(fixedCSV, "skip", ""))
	fixed := decode[previewResponse](t, recorder.Body.String())
	Expect(fixed.Preview.Errors).HasLen(0)
	Expect(fixed.Preview.Planned).HasLen(3)
	Expect(fixed.FileHash).NotEquals(bad.FileHash)

	// Step 3: confirm creates all three posts.
	code, recorder = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.ConfirmPostsImport(), previewBody(fixedCSV, "skip", fixed.BatchKey))
	Expect(code).Equals(http.StatusOK)
	confirm := decode[confirmResponse](t, recorder.Body.String())
	Expect(confirm.AlreadyDone).IsFalse()
	Expect(confirm.Created).HasLen(3)
	Expect(*created).HasLen(3)

	titles := map[string]bool{}
	for _, c := range *created {
		titles[c.Title] = true
	}
	Expect(titles["First post"]).IsTrue()
	Expect(titles["Second post"]).IsTrue()
	Expect(titles["Third post"]).IsTrue()

	// Step 4: repeating the exact same confirm is idempotent.
	code, recorder = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.ConfirmPostsImport(), previewBody(fixedCSV, "skip", fixed.BatchKey))
	Expect(code).Equals(http.StatusOK)
	retry := decode[confirmResponse](t, recorder.Body.String())
	Expect(retry.AlreadyDone).IsTrue()
	Expect(retry.Created).HasLen(0)
	Expect(*created).HasLen(3)
}

func TestConfirmPostsImport_RejectsHashMismatch(t *testing.T) {
	RegisterT(t)
	created := registerImportMocks(t)

	fixedCSV := threeRowCSV("declined")
	_, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewPostsImport(), previewBody(fixedCSV, "skip", ""))
	preview := decode[previewResponse](t, recorder.Body.String())

	// Changed content produces a different hash and must be rejected.
	tamperedCSV := strings.Replace(fixedCSV, "First post", "First post edited", 1)
	code, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.ConfirmPostsImport(), previewBody(tamperedCSV, "skip", preview.BatchKey))

	Expect(code).Equals(http.StatusBadRequest)
	errResp := decode[errorResponse](t, recorder.Body.String())
	Expect(errResp.Error).NotEquals("")
	Expect(*created).HasLen(0)
}

func TestConfirmPostsImport_UnknownBatchKey(t *testing.T) {
	RegisterT(t)
	created := registerImportMocks(t)

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.ConfirmPostsImport(), previewBody(threeRowCSV("declined"), "skip", "does-not-exist"))

	Expect(code).Equals(http.StatusBadRequest)
	Expect(*created).HasLen(0)
}

func TestPreviewPostsImport_ConflictStrategies(t *testing.T) {
	RegisterT(t)
	registerImportMocks(t)

	// Seed an existing post whose title matches the first CSV row.
	bus.AddHandler(func(ctx context.Context, q *query.GetAllPosts) error {
		q.Result = []*entity.Post{{ID: 9, Number: 7, Title: "First post", Status: enum.PostOpen}}
		return nil
	})

	csvWithSingleConflict := importHeader + "\n" +
		"1,First post,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,Bug\n" +
		"2,Other post,desc,2026-01-01T00:00:00Z,Arya Stark,0,0,declined,,,,,,UI"

	// skip strategy: the row is reported as skipped, no error.
	_, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewPostsImport(), previewBody(csvWithSingleConflict, "skip", ""))
	skip := decode[previewResponse](t, recorder.Body.String())
	Expect(skip.Preview.Errors).HasLen(0)
	Expect(skip.Preview.Skipped).HasLen(1)
	Expect(skip.Preview.Skipped[0].Conflict.Number).Equals(7)
	Expect(skip.Preview.Planned).HasLen(1)

	// fail strategy: the conflict becomes a hard error and CanImport() is
	// false, even though the other valid row remains in the plan.
	_, recorder = mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewPostsImport(), previewBody(csvWithSingleConflict, "fail", ""))
	fail := decode[previewResponse](t, recorder.Body.String())
	Expect(fail.Preview.Errors).HasLen(1)
	Expect(fail.Preview.Errors[0].Field).Equals("title")
	Expect(fail.Preview.Planned).HasLen(1)
	Expect(fail.Preview.CanImport()).IsFalse()
}

func TestPreviewPostsImport_RejectsEmptyBody(t *testing.T) {
	RegisterT(t)
	registerImportMocks(t)

	code, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		ExecutePost(handlers.PreviewPostsImport(), `{"content":""}`)

	Expect(code).Equals(http.StatusBadRequest)
	errResp := decode[errorResponse](t, recorder.Body.String())
	Expect(errResp.Error).NotEquals("")
}
