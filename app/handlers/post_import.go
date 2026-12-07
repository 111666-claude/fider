package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/postimport"
	"github.com/getfider/fider/app/pkg/web"
	"github.com/getfider/fider/app/tasks"
)

// maxImportFileSize caps the uploaded CSV at 10 MiB.
const maxImportFileSize = 10 * 1024 * 1024

// importFileRequest is the JSON body shared by the preview and confirm
// endpoints. The CSV content is sent as a UTF-8 string so the request keeps
// the same JSON content type and CSRF handling as every other admin API.
type importFileRequest struct {
	// Content is the raw posts.csv document.
	Content string `json:"content"`
	// OnConflict is "skip" (default) or "fail".
	OnConflict string `json:"onConflict"`
	// BatchKey identifies a staged preview (confirm only).
	BatchKey string `json:"batchKey"`
}

// ImportPreviewResponse is returned by the preview endpoint.
type ImportPreviewResponse struct {
	BatchKey   string                      `json:"batchKey"`
	FileHash   string                      `json:"fileHash"`
	OnConflict postimport.ConflictStrategy `json:"onConflict"`
	Preview    *postimport.Preview         `json:"preview"`
}

// ImportConfirmResponse is returned by the confirm endpoint.
type ImportConfirmResponse struct {
	Created     []importedPost `json:"created"`
	Skipped     []importedPost `json:"skipped"`
	AlreadyDone bool           `json:"alreadyDone"`
}

type importedPost struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Line   int    `json:"line"`
}

// PreviewPostsImport parses an uploaded posts.csv and returns per-line errors
// plus the set of posts that would be created, without creating anything.
func PreviewPostsImport() web.HandlerFunc {
	return func(c *web.Context) error {
		input, err := readImportRequest(c)
		if err != nil {
			return c.BadRequest(web.Map{"error": err.Error()})
		}

		strategy, err := parseConflictStrategy(input.OnConflict)
		if err != nil {
			return c.BadRequest(web.Map{"error": err.Error()})
		}

		lookups, err := buildImportLookups(c)
		if err != nil {
			return c.Failure(err)
		}

		preview, err := postimport.Parse(strings.NewReader(input.Content), lookups, strategy)
		if err != nil {
			return c.BadRequest(web.Map{"error": err.Error()})
		}

		fileHash := hashContent(input.Content)
		batchKey, err := randomKey()
		if err != nil {
			return c.Failure(err)
		}

		// The batch is staged even when the preview has errors, so the operator
		// can correlate preview and confirm attempts; a batch with errors can
		// never be confirmed because Preview.CanImport() is false.
		batch := &entity.PostImportBatch{
			BatchKey:  batchKey,
			FileHash:  fileHash,
			Status:    entity.PostImportBatchStatusPending,
			TotalRows: preview.TotalRows,
		}
		if err := bus.Dispatch(c, &cmd.SavePostImportBatch{Batch: batch}); err != nil {
			return c.Failure(err)
		}

		return c.Ok(ImportPreviewResponse{
			BatchKey:   batchKey,
			FileHash:   fileHash,
			OnConflict: strategy,
			Preview:    preview,
		})
	}
}

// ConfirmPostsImport creates the posts staged by a previous preview. The
// request is idempotent: a repeated confirm with the same batch key and an
// identical file returns the original outcome instead of creating duplicates,
// and any failure rolls back the whole request so no partial batch is
// committed.
func ConfirmPostsImport() web.HandlerFunc {
	return func(c *web.Context) error {
		input, err := readImportRequest(c)
		if err != nil {
			return c.BadRequest(web.Map{"error": err.Error()})
		}
		if input.BatchKey == "" {
			return c.BadRequest(web.Map{"error": "batchKey is required"})
		}

		strategy, err := parseConflictStrategy(input.OnConflict)
		if err != nil {
			return c.BadRequest(web.Map{"error": err.Error()})
		}

		fileHash := hashContent(input.Content)

		getBatch := &query.GetPostImportBatch{BatchKey: input.BatchKey}
		if err := bus.Dispatch(c, getBatch); err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				return c.BadRequest(web.Map{"error": "import batch not found; run the preview again"})
			}
			return c.Failure(err)
		}
		batch := getBatch.Result

		// The hash binds this confirm to the exact bytes that were previewed.
		if batch.FileHash != fileHash {
			return c.BadRequest(web.Map{"error": "file content does not match the previewed file; run the preview again with the current file"})
		}

		// Idempotent retry: a previous request already confirmed this batch.
		if batch.Status == entity.PostImportBatchStatusConfirmed {
			return c.Ok(ImportConfirmResponse{AlreadyDone: true, Created: []importedPost{}, Skipped: []importedPost{}})
		}

		// Re-parse on confirm so validation also covers posts and tags created
		// after the preview. The file hash above proves this is the same file.
		// This runs before the batch is flipped to "confirmed", so a request
		// that fails validation leaves the batch retryable.
		lookups, err := buildImportLookups(c)
		if err != nil {
			return c.Failure(err)
		}

		preview, err := postimport.Parse(strings.NewReader(input.Content), lookups, strategy)
		if err != nil {
			return c.BadRequest(web.Map{"error": err.Error()})
		}
		if !preview.CanImport() {
			return c.BadRequest(web.Map{"error": "the file has validation errors; fix them and run the preview again", "preview": preview})
		}

		// Flip the batch to confirmed inside the request transaction. The
		// conditional UPDATE only succeeds while status is 'pending', so a
		// concurrent or retried confirm cannot create the posts twice. If any
		// later step fails the whole request transaction is rolled back,
		// including this mark, leaving the batch pending for a retry.
		mark := &cmd.MarkPostImportBatchConfirmed{Batch: batch}
		if err := bus.Dispatch(c, mark); err != nil {
			return c.Failure(err)
		}
		if !mark.Result {
			return c.Ok(ImportConfirmResponse{AlreadyDone: true, Created: []importedPost{}, Skipped: []importedPost{}})
		}

		created := []importedPost{}
		skipped := importSkipped(preview.Skipped)

		// Resolve users and tags once for the whole batch.
		allUsers := &query.GetAllUsers{}
		if err := bus.Dispatch(c, allUsers); err != nil {
			return c.Failure(err)
		}
		authorByName := map[string]*entity.User{}
		for _, u := range allUsers.Result {
			authorByName[strings.ToLower(u.Name)] = u
		}

		allTags := &query.GetAllTags{}
		if err := bus.Dispatch(c, allTags); err != nil {
			return c.Failure(err)
		}
		tagByName := map[string]*entity.Tag{}
		for _, tag := range allTags.Result {
			tagByName[strings.ToLower(tag.Name)] = tag
		}

		for _, planned := range preview.Planned {
			// A same-title post may have been created after the preview;
			// honour the conflict strategy instead of failing halfway.
			if existingNumber, conflict := lookups.ExistingPostTitles[strings.ToLower(planned.Title)]; conflict {
				skipped = append(skipped, importedPost{Number: existingNumber, Title: planned.Title, Line: planned.Line})
				continue
			}

			post, err := createImportedPost(c, planned, authorByName, tagByName)
			if err != nil {
				// Returning an error rolls back the entire request transaction
				// (batch mark, posts, tags): no partial batch is committed.
				return c.Failure(err)
			}
			created = append(created, importedPost{Number: post.Number, Title: post.Title, Line: planned.Line})
			lookups.ExistingPostTitles[strings.ToLower(post.Title)] = post.Number

			c.Enqueue(tasks.NotifyAboutNewPost(post))
		}

		return c.Ok(ImportConfirmResponse{Created: created, Skipped: skipped})
	}
}

func importSkipped(planned []*postimport.PlannedPost) []importedPost {
	out := make([]importedPost, 0, len(planned))
	for _, p := range planned {
		number := 0
		if p.Conflict != nil {
			number = p.Conflict.Number
		}
		out = append(out, importedPost{Number: number, Title: p.Title, Line: p.Line})
	}
	return out
}

// createImportedPost creates one post with its author, tags and status inside
// the caller's request transaction.
func createImportedPost(c *web.Context, planned *postimport.PlannedPost, authorByName map[string]*entity.User, tagByName map[string]*entity.Tag) (*entity.Post, error) {
	// Author names were validated at preview; the CSV does not contain email
	// addresses, so the canonical user is resolved by name.
	authorUser, ok := authorByName[strings.ToLower(planned.AuthorName)]
	if !ok {
		return nil, errors.New("author %q is not a member of this site", planned.AuthorName)
	}

	// AddNewPost attributes the post to the request user, so run the command
	// in a derived context carrying the CSV author. The transaction is shared.
	authorCtx := c.WithUser(authorUser)
	newPost := &cmd.AddNewPost{Title: planned.Title, Description: planned.Description}
	if err := bus.Dispatch(authorCtx, newPost); err != nil {
		return nil, errors.Wrap(err, "failed to import post %q", planned.Title)
	}
	post := newPost.Result

	for _, name := range planned.TagNames {
		tag, ok := tagByName[strings.ToLower(name)]
		if !ok {
			return nil, errors.New("tag %q does not exist on this site", name)
		}
		if err := bus.Dispatch(c, &cmd.AssignTag{Tag: tag, Post: post}); err != nil {
			return nil, errors.Wrap(err, "failed to assign tag %q to post %q", name, planned.Title)
		}
	}

	if planned.Status != enum.PostOpen {
		// A non-open status is recorded as an empty staff response, matching
		// how the status endpoint persists roadmap states.
		if err := bus.Dispatch(c, &cmd.SetPostResponse{Post: post, Text: "", Status: planned.Status}); err != nil {
			return nil, errors.Wrap(err, "failed to set status %q on post %q", planned.StatusName, planned.Title)
		}
		post.Status = planned.Status
	}

	return post, nil
}

// buildImportLookups gathers the tenant data needed to validate a CSV file.
func buildImportLookups(c *web.Context) (postimport.Lookups, error) {
	lookups := postimport.Lookups{
		ExistingPostTitles: map[string]int{},
		ExistingTagNames:   map[string]string{},
		ExistingUserNames:  map[string]string{},
	}

	allPosts := &query.GetAllPosts{}
	if err := bus.Dispatch(c, allPosts); err != nil {
		return lookups, err
	}
	for _, post := range allPosts.Result {
		lookups.ExistingPostTitles[strings.ToLower(post.Title)] = post.Number
	}

	allTags := &query.GetAllTags{}
	if err := bus.Dispatch(c, allTags); err != nil {
		return lookups, err
	}
	for _, tag := range allTags.Result {
		lookups.ExistingTagNames[strings.ToLower(tag.Name)] = tag.Name
	}

	allUsers := &query.GetAllUsers{}
	if err := bus.Dispatch(c, allUsers); err != nil {
		return lookups, err
	}
	for _, user := range allUsers.Result {
		lookups.ExistingUserNames[strings.ToLower(user.Name)] = user.Name
	}

	return lookups, nil
}

func parseConflictStrategy(value string) (postimport.ConflictStrategy, error) {
	switch value {
	case "", string(postimport.ConflictSkip):
		return postimport.ConflictSkip, nil
	case string(postimport.ConflictFail):
		return postimport.ConflictFail, nil
	default:
		return "", errors.New("%s", "onConflict must be \"skip\" or \"fail\"")
	}
}

func readImportRequest(c *web.Context) (*importFileRequest, error) {
	if c.Request.ContentLength == 0 {
		return nil, errors.New("request body is empty")
	}
	if c.Request.ContentLength > maxImportFileSize {
		return nil, errors.New("CSV file is too large (maximum 10 MiB)")
	}
	input := new(importFileRequest)
	if err := c.Bind(input); err != nil {
		return nil, errors.New("invalid JSON: %s", err.Error())
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, errors.New("content is required")
	}
	return input, nil
}

func hashContent(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func randomKey() (string, error) {
	buf := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
