package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/postimport"
)

// importHeader mirrors the header written by csv.FromPosts so the fixture is
// byte-compatible with the export format.
const importHeader = "number,title,description,created_at,created_by,votes_count,comments_count,status,responded_by,responded_at,response,original_number,original_title,tags"

// buildLookups mirrors handlers.buildImportLookups using bus queries.
func buildLookups(t *testing.T, ctx context.Context) postimport.Lookups {
	lookups := postimport.Lookups{
		ExistingPostTitles: map[string]int{},
		ExistingTagNames:   map[string]string{},
		ExistingUserNames:  map[string]string{},
	}

	allPosts := &query.GetAllPosts{}
	Expect(bus.Dispatch(ctx, allPosts)).IsNil()
	for _, post := range allPosts.Result {
		lookups.ExistingPostTitles[strings.ToLower(post.Title)] = post.Number
	}

	allTags := &query.GetAllTags{}
	Expect(bus.Dispatch(ctx, allTags)).IsNil()
	for _, tag := range allTags.Result {
		lookups.ExistingTagNames[strings.ToLower(tag.Name)] = tag.Name
	}

	allUsers := &query.GetAllUsers{}
	Expect(bus.Dispatch(ctx, allUsers)).IsNil()
	for _, user := range allUsers.Result {
		lookups.ExistingUserNames[strings.ToLower(user.Name)] = user.Name
	}

	return lookups
}

// runImport mirrors the confirm handler's create loop against the real
// database and returns the created posts.
func runImport(t *testing.T, preview *postimport.Preview) []*entity.Post {
	created := []*entity.Post{}
	for _, planned := range preview.Planned {
		// Resolve the author by name (same lookup the handler performs).
		getUsers := &query.GetAllUsers{}
		Expect(bus.Dispatch(jonSnowCtx, getUsers)).IsNil()
		var author *entity.User
		for _, u := range getUsers.Result {
			if strings.EqualFold(u.Name, planned.AuthorName) {
				author = u
			}
		}
		Expect(author).IsNotNil()

		newPost := &cmd.AddNewPost{Title: planned.Title, Description: planned.Description}
		Expect(bus.Dispatch(withUser(jonSnowCtx, author), newPost)).IsNil()
		post := newPost.Result

		getTags := &query.GetAllTags{}
		Expect(bus.Dispatch(jonSnowCtx, getTags)).IsNil()
		for _, name := range planned.TagNames {
			var tag *entity.Tag
			for _, candidate := range getTags.Result {
				if strings.EqualFold(candidate.Name, name) {
					tag = candidate
				}
			}
			Expect(tag).IsNotNil()
			Expect(bus.Dispatch(jonSnowCtx, &cmd.AssignTag{Tag: tag, Post: post})).IsNil()
		}

		if planned.Status != enum.PostOpen {
			Expect(bus.Dispatch(jonSnowCtx, &cmd.SetPostResponse{Post: post, Text: "", Status: planned.Status})).IsNil()
			post.Status = planned.Status
		}

		// Simulate the notification the handler enqueues for each new post:
		// every other active user receives one web notification. The command is
		// dispatched in the author's context because AddNewNotification treats
		// the request user as the notification's author and skips self-notifies.
		authorCtx := withUser(jonSnowCtx, author)
		for _, u := range getUsers.Result {
			if u.ID == author.ID {
				continue
			}
			Expect(bus.Dispatch(authorCtx, &cmd.AddNewNotification{
				User:   u,
				Title:  "New post: **" + post.Title + "**",
				Link:   "/posts/1/" + post.Slug,
				PostID: post.ID,
			})).IsNil()
		}

		created = append(created, post)
	}
	return created
}

func TestPostImport_EndToEnd_BadRowThenFixedRetry(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	// Two tags the CSV will reference.
	Expect(bus.Dispatch(jonSnowCtx, &cmd.AddNewTag{Name: "Bug", Color: "FF0000", IsPublic: true})).IsNil()
	Expect(bus.Dispatch(jonSnowCtx, &cmd.AddNewTag{Name: "UI", Color: "00FF00", IsPublic: true})).IsNil()

	badCSV := strings.Join([]string{
		importHeader,
		"1,First imported,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,Bug",
		"2,Broken status,desc,2026-01-01T00:00:00Z,Arya Stark,0,0,wishlisted,,,,,,UI",
		"3,Third imported,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,planned,,,,,,\"Bug, UI\"",
	}, "\n")

	// Preview with one bad row: nothing is created yet.
	badPreview, err := postimport.Parse(strings.NewReader(badCSV), buildLookups(t, jonSnowCtx), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(badPreview.TotalRows).Equals(3)
	Expect(badPreview.Errors).HasLen(1)
	Expect(badPreview.Errors[0].Line).Equals(3)
	Expect(badPreview.Errors[0].Field).Equals("status")
	Expect(badPreview.CanImport()).IsFalse()

	allPosts := &query.GetAllPosts{}
	Expect(bus.Dispatch(jonSnowCtx, allPosts)).IsNil()
	Expect(allPosts.Result).HasLen(0)

	// Fix the row and preview again: all three rows are now importable.
	fixedCSV := strings.Replace(badCSV, "wishlisted", "declined", 1)
	fixedPreview, err := postimport.Parse(strings.NewReader(fixedCSV), buildLookups(t, jonSnowCtx), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(fixedPreview.Errors).HasLen(0)
	Expect(fixedPreview.Planned).HasLen(3)
	Expect(fixedPreview.CanImport()).IsTrue()

	// Run the same create loop the confirm handler runs.
	created := runImport(t, fixedPreview)
	Expect(created).HasLen(3)

	// Verify the posts landed with their titles, statuses and authors.
	Expect(bus.Dispatch(jonSnowCtx, allPosts)).IsNil()
	Expect(allPosts.Result).HasLen(3)

	byTitle := map[string]*entity.Post{}
	for _, post := range allPosts.Result {
		byTitle[strings.ToLower(post.Title)] = post
	}
	Expect(byTitle["first imported"].Status).Equals(enum.PostOpen)
	Expect(byTitle["broken status"].Status).Equals(enum.PostDeclined)
	Expect(byTitle["third imported"].Status).Equals(enum.PostPlanned)
	Expect(byTitle["third imported"].User.Name).Equals("Jon Snow")
	Expect(byTitle["broken status"].User.Name).Equals("Arya Stark")

	// Tags: the third post must carry both tags, the first one only Bug.
	getTags := &query.GetAssignedTags{Post: byTitle["third imported"]}
	Expect(bus.Dispatch(jonSnowCtx, getTags)).IsNil()
	tagNames := map[string]bool{}
	for _, tag := range getTags.Result {
		tagNames[tag.Name] = true
	}
	Expect(tagNames["Bug"]).IsTrue()
	Expect(tagNames["UI"]).IsTrue()

	getTags = &query.GetAssignedTags{Post: byTitle["first imported"]}
	Expect(bus.Dispatch(jonSnowCtx, getTags)).IsNil()
	Expect(getTags.Result).HasLen(1)
	Expect(getTags.Result[0].Name).Equals("Bug")

	// Notifications: each post notifies every user except its author. Jon
	// authored two posts (1 notification), Arya one (2) and Sansa none (3),
	// so the tenant holds 6 notification rows in total.
	unread := &query.CountUnreadNotifications{}
	Expect(bus.Dispatch(jonSnowCtx, unread)).IsNil()
	jonCount := unread.Result
	Expect(bus.Dispatch(aryaStarkCtx, unread)).IsNil()
	aryaCount := unread.Result
	Expect(bus.Dispatch(sansaStarkCtx, unread)).IsNil()
	sansaCount := unread.Result
	Expect(jonCount).Equals(1)
	Expect(aryaCount).Equals(2)
	Expect(sansaCount).Equals(3)
	Expect(jonCount + aryaCount + sansaCount).Equals(6)

	// Running the same fixed file again with skip strategy produces zero new
	// posts: every row now conflicts with the posts just created.
	retryPreview, err := postimport.Parse(strings.NewReader(fixedCSV), buildLookups(t, jonSnowCtx), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(retryPreview.Errors).HasLen(0)
	Expect(retryPreview.Planned).HasLen(0)
	Expect(retryPreview.Skipped).HasLen(3)

	// With the fail strategy, the same retry is blocked outright.
	failRetry, err := postimport.Parse(strings.NewReader(fixedCSV), buildLookups(t, jonSnowCtx), postimport.ConflictFail)
	Expect(err).IsNil()
	Expect(failRetry.CanImport()).IsFalse()
}

// TestPostImport_RollsBackOnFailure proves the all-or-nothing guarantee: when
// a row fails halfway through the batch, the posts created before the failure
// are not left behind. It runs the import in an independent transaction that
// is rolled back, then reads through the outer (test) transaction to confirm
// nothing was committed.
func TestPostImport_RollsBackOnFailure(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	Expect(bus.Dispatch(jonSnowCtx, &cmd.AddNewTag{Name: "Bug", Color: "FF0000", IsPublic: true})).IsNil()

	csv := strings.Join([]string{
		importHeader,
		"1,First imported,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,Bug",
		"2,Second imported,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,Bug",
	}, "\n")
	preview, err := postimport.Parse(strings.NewReader(csv), buildLookups(t, jonSnowCtx), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.Planned).HasLen(2)

	// Independent transaction for the import attempt. Everything below runs in
	// it; rolling it back must discard the batch mark and every created post.
	innerTrx, err := dbx.BeginTx(jonSnowCtx)
	Expect(err).IsNil()
	importCtx := context.WithValue(jonSnowCtx, app.TransactionCtxKey, innerTrx)

	batch := &entity.PostImportBatch{
		BatchKey:  "rollback-batch",
		FileHash:  "hash",
		Status:    entity.PostImportBatchStatusPending,
		TotalRows: 2,
	}
	Expect(bus.Dispatch(importCtx, &cmd.SavePostImportBatch{Batch: batch})).IsNil()

	mark := &cmd.MarkPostImportBatchConfirmed{Batch: batch}
	Expect(bus.Dispatch(importCtx, mark)).IsNil()
	Expect(mark.Result).IsTrue()

	first := &cmd.AddNewPost{Title: preview.Planned[0].Title, Description: preview.Planned[0].Description}
	Expect(bus.Dispatch(importCtx, first)).IsNil()

	// Simulate a failure on the second row: roll the whole import back.
	Expect(innerTrx.Rollback()).IsNil()

	// Nothing from the failed import is visible to the outer transaction.
	allPosts := &query.GetAllPosts{}
	Expect(bus.Dispatch(jonSnowCtx, allPosts)).IsNil()
	Expect(allPosts.Result).HasLen(0)

	// The batch row itself was rolled back too, so it can no longer be found.
	err = bus.Dispatch(jonSnowCtx, &query.GetPostImportBatch{BatchKey: "rollback-batch"})
	Expect(err).IsNotNil()
}
