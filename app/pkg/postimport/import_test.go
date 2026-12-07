package postimport_test

import (
	"strings"
	"testing"

	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/postimport"
)

const validHeader = "number,title,description,created_at,created_by,votes_count,comments_count,status,responded_by,responded_at,response,original_number,original_title,tags"

func sampleLookups() postimport.Lookups {
	return postimport.Lookups{
		ExistingPostTitles: map[string]int{
			"existing post": 7,
		},
		ExistingTagNames: map[string]string{
			"bug": "Bug",
			"ui":  "UI",
		},
		ExistingUserNames: map[string]string{
			"jon snow": "Jon Snow",
			"arya":     "Arya",
		},
	}
}

func TestParse_AllValid(t *testing.T) {
	RegisterT(t)

	csv := strings.Join([]string{
		validHeader,
		`1,First idea,great idea,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,"Bug, UI"`,
		`2,Planned work,,2026-01-02T00:00:00Z,Arya,0,0,planned,,,,,,Bug`,
	}, "\n")

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.TotalRows).Equals(2)
	Expect(preview.Errors).HasLen(0)
	Expect(preview.Planned).HasLen(2)
	Expect(preview.Planned[0].Title).Equals("First idea")
	Expect(preview.Planned[0].AuthorName).Equals("Jon Snow")
	Expect(preview.Planned[0].StatusName).Equals("open")
	Expect(preview.Planned[0].TagNames).Equals([]string{"Bug", "UI"})
	Expect(preview.CanImport()).IsTrue()
}

func TestParse_OneBadRowAmongThree(t *testing.T) {
	RegisterT(t)

	// Three data rows: line 3 has an invalid status ("wishlisted").
	csv := strings.Join([]string{
		validHeader,
		`1,Good row one,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,Bug`,
		`2,Bad row,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,wishlisted,,,,,,Bug`,
		`3,Good row three,desc,2026-01-01T00:00:00Z,Arya,0,0,declined,,,,,,UI`,
	}, "\n")

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.TotalRows).Equals(3)
	Expect(preview.Errors).HasLen(1)
	Expect(preview.Errors[0].Line).Equals(3)
	Expect(preview.Errors[0].Field).Equals("status")
	Expect(preview.Planned).HasLen(2)
	Expect(preview.CanImport()).IsFalse()
}

func TestParse_ReportsEveryBrokenField(t *testing.T) {
	RegisterT(t)

	csv := strings.Join([]string{
		validHeader,
		// 14 columns; empty number/title, unknown author Ghost, bad status, unknown tag
		`,,desc,2026-01-01T00:00:00Z,Ghost,0,0,wishlisted,,,,,,Nope`,
		`1,Another,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,`,
	}, "\n")

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.TotalRows).Equals(2)

	fields := map[string]bool{}
	for _, rowErr := range preview.Errors {
		Expect(rowErr.Line).Equals(2)
		fields[rowErr.Field] = true
	}
	Expect(fields["title"]).IsTrue()
	Expect(fields["created_by"]).IsTrue()
	Expect(fields["status"]).IsTrue()
	Expect(fields["tags"]).IsTrue()
	Expect(preview.UnknownTags).Equals([]string{"Nope"})
	Expect(preview.UnknownAuthor).Equals([]string{"Ghost"})
	Expect(preview.Planned).HasLen(1)
}

func TestParse_WrongColumnCount(t *testing.T) {
	RegisterT(t)

	csv := strings.Join([]string{
		validHeader,
		`1,Only two cols`,
	}, "\n")

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.Errors).HasLen(1)
	Expect(preview.Errors[0].Field).Equals("row")
	Expect(preview.Planned).HasLen(0)
}

func TestParse_DuplicateTitleInsideFile(t *testing.T) {
	RegisterT(t)

	csv := strings.Join([]string{
		validHeader,
		`1,Same title,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,`,
		`2,same TITLE,desc,2026-01-01T00:00:00Z,Arya,0,0,open,,,,,,`,
	}, "\n")

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.Errors).HasLen(1)
	Expect(preview.Errors[0].Line).Equals(3)
	Expect(preview.Errors[0].Field).Equals("title")
	Expect(preview.Planned).HasLen(1)
}

func TestParse_ConflictSkip(t *testing.T) {
	RegisterT(t)

	csv := strings.Join([]string{
		validHeader,
		`1,Existing Post,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,`,
		`2,Brand new,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,`,
	}, "\n")

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.Errors).HasLen(0)
	Expect(preview.Planned).HasLen(1)
	Expect(preview.Planned[0].Title).Equals("Brand new")
	Expect(preview.Skipped).HasLen(1)
	Expect(preview.Skipped[0].Conflict.Number).Equals(7)
	Expect(preview.CanImport()).IsTrue()
}

func TestParse_ConflictFail(t *testing.T) {
	RegisterT(t)

	csv := strings.Join([]string{
		validHeader,
		`1,Existing Post,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,`,
	}, "\n")

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictFail)
	Expect(err).IsNil()
	Expect(preview.Errors).HasLen(1)
	Expect(preview.Errors[0].Field).Equals("title")
	Expect(preview.Planned).HasLen(0)
	Expect(preview.Skipped).HasLen(0)
	Expect(preview.CanImport()).IsFalse()
}

func TestParse_RejectsDuplicateAndDeletedStatus(t *testing.T) {
	RegisterT(t)

	for _, bad := range []string{"duplicate", "deleted"} {
		csv := strings.Join([]string{
			validHeader,
			`1,Weird status,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,` + bad + `,,,,,,`,
		}, "\n")

		preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
		Expect(err).IsNil()
		Expect(preview.Errors).HasLen(1)
		Expect(preview.Errors[0].Field).Equals("status")
	}
}

func TestParse_BadHeader(t *testing.T) {
	RegisterT(t)

	_, err := postimport.Parse(strings.NewReader("a,b,c\n1,2,3"), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNotNil()
}

func TestParse_QuotedMultilineDescription(t *testing.T) {
	RegisterT(t)

	csv := validHeader + "\n" +
		`1,Multiline,"line one` + "\n" + `line two",2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,` + "\n" +
		`2,Second,desc,2026-01-01T00:00:00Z,Arya,0,0,open,,,,,,`

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.Errors).HasLen(0)
	Expect(preview.Planned).HasLen(2)
	Expect(preview.Planned[0].Description).Equals("line one\nline two")
	// the second record physically starts on line 4
	Expect(preview.Planned[1].Line).Equals(4)
}

func TestParse_PreservesDescriptionLeadingSpaces(t *testing.T) {
	RegisterT(t)

	// Only validated fields (title, author, status) are trimmed; the free-form
	// description must round-trip byte-for-byte.
	csv := validHeader + "\n" +
		`1,Indented description,"  starts with two spaces",2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,`

	preview, err := postimport.Parse(strings.NewReader(csv), sampleLookups(), postimport.ConflictSkip)
	Expect(err).IsNil()
	Expect(preview.Errors).HasLen(0)
	Expect(preview.Planned).HasLen(1)
	Expect(preview.Planned[0].Description).Equals("  starts with two spaces")
}
