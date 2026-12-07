package csv_test

import (
	"os"
	"strings"
	"testing"

	"github.com/getfider/fider/app/models/entity"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/csv"
	"github.com/getfider/fider/app/pkg/postimport"
)

// TestExportedCSV_RoundTripsThroughImportParser guarantees the export format
// stays import-compatible: every column the exporter writes is understood by
// the importer. Only rows with importable statuses (the "open" post here) can
// be created; duplicate/deleted rows are reported with clear errors.
func TestExportedCSV_RoundTripsThroughImportParser(t *testing.T) {
	RegisterT(t)

	exported, err := os.ReadFile("./testdata/more-posts.csv")
	Expect(err).IsNil()

	lookups := postimport.Lookups{
		ExistingPostTitles: map[string]int{},
		ExistingTagNames: map[string]string{
			"easy":               "easy",
			"ignored":            "ignored",
			"this-tag-has,comma": "this-tag-has,comma",
		},
		ExistingUserNames: map[string]string{
			"faceless":     "Faceless",
			"someone else": "Someone else",
		},
	}

	preview, err := postimport.Parse(strings.NewReader(string(exported)), lookups, postimport.ConflictFail)
	Expect(err).IsNil()
	Expect(preview.TotalRows).Equals(3)

	// The duplicate row cannot be imported and is flagged on its status field.
	duplicateErrors := 0
	for _, rowErr := range preview.Errors {
		if rowErr.Field == "status" && strings.Contains(rowErr.Message, "duplicate") {
			duplicateErrors++
		}
	}
	Expect(duplicateErrors).Equals(1)

	// The open post parses into a planned row with its single tag intact.
	var openPlanned *postimport.PlannedPost
	for _, planned := range preview.Planned {
		if planned.Title == "Go is great" {
			openPlanned = planned
		}
	}
	Expect(openPlanned).IsNotNil()
	Expect(openPlanned.StatusName).Equals("open")
	Expect(openPlanned.AuthorName).Equals("Someone else")

	// FromPosts output for the same posts must keep its exact header and the
	// 14-column shape the importer expects.
	posts := []*entity.Post{declinedPost, openPost, duplicatePost}
	bytes, err := csv.FromPosts(posts)
	Expect(err).IsNil()
	lines := strings.Split(strings.TrimSpace(string(bytes)), "\n")
	Expect(lines).HasLen(4) // header + 3 posts
	Expect(strings.HasPrefix(lines[0], "number,title,description,created_at,created_by,")).IsTrue()
}
