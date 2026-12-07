// Package postimport parses and validates CSV files that describe posts to be
// imported into a tenant. The exported types are the contract between the
// preview step, the confirm step and their HTTP handlers.
package postimport

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/getfider/fider/app/models/enum"
)

// ConflictStrategy decides what the confirm step does when a CSV row has the
// same title as an existing post of the tenant.
type ConflictStrategy string

const (
	// ConflictSkip leaves existing posts untouched and reports the row as skipped.
	ConflictSkip ConflictStrategy = "skip"
	// ConflictFail rejects the whole batch at preview time so nothing is created.
	ConflictFail ConflictStrategy = "fail"
)

// RowError describes a single invalid CSV row. Line is 1-based and includes
// the header line, matching the line numbers reported by encoding/csv.
type RowError struct {
	Line    int    `json:"line"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// PlannedPost is a validated row that the confirm step would create.
type PlannedPost struct {
	Line        int             `json:"line"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	AuthorName  string          `json:"authorName"`
	Status      enum.PostStatus `json:"-"`
	StatusName  string          `json:"status"`
	TagNames    []string        `json:"tags"`
	Conflict    *ConflictInfo   `json:"conflict,omitempty"`
}

// ConflictInfo links a planned post to an existing post with the same title.
type ConflictInfo struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// Preview is the result of parsing and validating a CSV file.
type Preview struct {
	Errors        []RowError     `json:"errors"`
	Planned       []*PlannedPost `json:"planned"`
	Skipped       []*PlannedPost `json:"skipped"`
	UnknownTags   []string       `json:"unknownTags"`
	UnknownAuthor []string       `json:"unknownAuthors"`
	TotalRows     int            `json:"totalRows"`
}

// CanImport reports whether the confirm step would have at least one row to
// create and no validation errors blocking the batch.
func (p *Preview) CanImport() bool {
	return len(p.Errors) == 0 && len(p.Planned) > 0
}

// column indexes in the exported posts.csv format
const (
	colNumber = iota
	colTitle
	colDescription
	colCreatedAt
	colCreatedBy
	colVotesCount
	colCommentsCount
	colStatus
	colRespondedBy
	colRespondedAt
	colResponse
	colOriginalNumber
	colOriginalTitle
	colTags
)

const expectedColumns = 14

// maxTitleLength mirrors the posts.title varchar(100) constraint.
const maxTitleLength = 100

// Lookups contains the tenant data needed to validate a CSV file.
type Lookups struct {
	// ExistingPostTitles maps a lower-cased post title to its number.
	ExistingPostTitles map[string]int
	// ExistingTagNames maps a lower-cased tag name to its canonical name.
	ExistingTagNames map[string]string
	// ExistingUserNames maps a lower-cased user name to its canonical name.
	ExistingUserNames map[string]string
}

// Parse reads a posts.csv document and validates every row against the given
// tenant lookups and conflict strategy. It never touches the database.
func Parse(reader io.Reader, lookups Lookups, strategy ConflictStrategy) (*Preview, error) {
	csvReader := csv.NewReader(reader)
	csvReader.FieldsPerRecord = -1 // checked manually so we can report the line number

	header, err := csvReader.Read()
	if err != nil {
		return nil, fmt.Errorf("failed to read CSV header: %w", err)
	}
	if err := validateHeader(header); err != nil {
		return nil, err
	}

	preview := &Preview{
		Errors:        []RowError{},
		Planned:       []*PlannedPost{},
		Skipped:       []*PlannedPost{},
		UnknownTags:   []string{},
		UnknownAuthor: []string{},
	}

	seenTitles := map[string]int{}
	unknownTags := map[string]bool{}
	unknownAuthors := map[string]bool{}

	for {
		record, err := csvReader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read CSV row: %w", err)
		}

		// FieldPos(0) returns the line on which the most recently read record
		// starts, which is exactly the line number operators expect in error
		// messages (and stays correct when a quoted field spans lines).
		rowLine, _ := csvReader.FieldPos(0)

		preview.TotalRows++

		if len(record) != expectedColumns {
			preview.Errors = append(preview.Errors, RowError{
				Line:    rowLine,
				Field:   "row",
				Message: fmt.Sprintf("expected %d columns but got %d", expectedColumns, len(record)),
			})
			continue
		}

		planned, rowErrs := validateRow(record, rowLine, lookups, seenTitles, unknownTags, unknownAuthors)
		preview.Errors = append(preview.Errors, rowErrs...)
		if planned == nil {
			continue
		}

		if conflict, ok := lookups.ExistingPostTitles[strings.ToLower(planned.Title)]; ok {
			planned.Conflict = &ConflictInfo{Number: conflict, Title: planned.Title}
			if strategy == ConflictFail {
				preview.Errors = append(preview.Errors, RowError{
					Line:    rowLine,
					Field:   "title",
					Message: fmt.Sprintf("a post with title %q already exists (number %d)", planned.Title, conflict),
				})
				continue
			}
			preview.Skipped = append(preview.Skipped, planned)
			continue
		}

		preview.Planned = append(preview.Planned, planned)
	}

	preview.UnknownTags = sortedKeys(unknownTags)
	preview.UnknownAuthor = sortedKeys(unknownAuthors)
	return preview, nil
}

func validateHeader(header []string) error {
	if len(header) < expectedColumns {
		return fmt.Errorf("invalid CSV header: expected %d columns but got %d", expectedColumns, len(header))
	}
	expected := []string{
		"number", "title", "description", "created_at", "created_by",
		"votes_count", "comments_count", "status", "responded_by",
		"responded_at", "response", "original_number", "original_title", "tags",
	}
	for i, want := range expected {
		if strings.TrimSpace(strings.ToLower(header[i])) != want {
			return fmt.Errorf("invalid CSV header: column %d must be %q but got %q", i+1, want, header[i])
		}
	}
	return nil
}

func validateRow(record []string, line int, lookups Lookups, seenTitles map[string]int, unknownTags, unknownAuthors map[string]bool) (*PlannedPost, []RowError) {
	errs := []RowError{}

	title := strings.TrimSpace(record[colTitle])
	switch {
	case title == "":
		errs = append(errs, RowError{Line: line, Field: "title", Message: "title is required"})
	case len(title) > maxTitleLength:
		errs = append(errs, RowError{Line: line, Field: "title", Message: fmt.Sprintf("title must be at most %d characters", maxTitleLength)})
	default:
		key := strings.ToLower(title)
		if firstLine, duplicated := seenTitles[key]; duplicated {
			errs = append(errs, RowError{Line: line, Field: "title", Message: fmt.Sprintf("duplicate title within the file (first seen on line %d)", firstLine)})
		} else {
			seenTitles[key] = line
		}
	}

	authorName := strings.TrimSpace(record[colCreatedBy])
	if authorName == "" {
		errs = append(errs, RowError{Line: line, Field: "created_by", Message: "author is required"})
	} else if _, ok := lookups.ExistingUserNames[strings.ToLower(authorName)]; !ok {
		unknownAuthors[authorName] = true
		errs = append(errs, RowError{Line: line, Field: "created_by", Message: fmt.Sprintf("author %q is not a member of this site", authorName)})
	}

	statusName := strings.TrimSpace(strings.ToLower(record[colStatus]))
	status, statusKnown := enum.ParsePostStatus(statusName)
	if !statusKnown {
		errs = append(errs, RowError{Line: line, Field: "status", Message: fmt.Sprintf("invalid status %q", record[colStatus])})
	} else if !importableStatus(status) {
		errs = append(errs, RowError{Line: line, Field: "status", Message: fmt.Sprintf("status %q cannot be imported", statusName)})
	}

	tagNames := parseTagNames(record[colTags])
	for _, tag := range tagNames {
		if _, ok := lookups.ExistingTagNames[strings.ToLower(tag)]; !ok {
			unknownTags[tag] = true
			errs = append(errs, RowError{Line: line, Field: "tags", Message: fmt.Sprintf("tag %q does not exist on this site", tag)})
		}
	}

	if len(errs) > 0 {
		return nil, errs
	}

	return &PlannedPost{
		Line:        line,
		Title:       title,
		Description: record[colDescription],
		AuthorName:  lookups.ExistingUserNames[strings.ToLower(authorName)],
		Status:      status,
		StatusName:  statusName,
		TagNames:    tagNames,
	}, nil
}

// importableStatus reports whether a post with the given status may be
// created through the import. Deleted and duplicate posts describe state that
// only makes sense relative to other posts and are therefore rejected.
func importableStatus(status enum.PostStatus) bool {
	switch status {
	case enum.PostOpen, enum.PostStarted, enum.PostPlanned, enum.PostCompleted, enum.PostDeclined:
		return true
	default:
		return false
	}
}

// parseTagNames splits the tags column the same way FromPosts writes it
// (", " separated), keeping empty entries out and de-duplicating the result.
func parseTagNames(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	seen := map[string]bool{}
	tags := []string{}
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		tags = append(tags, name)
	}
	return tags
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
