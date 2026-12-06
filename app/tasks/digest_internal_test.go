package tasks

import (
	"testing"
	"time"

	"github.com/getfider/fider/app/models/entity"
	. "github.com/getfider/fider/app/pkg/assert"
)

func TestDedupeDigestEvents_RemovesDuplicateKeysAndSortsStably(t *testing.T) {
	RegisterT(t)

	base := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	events := []*entity.DigestEvent{
		{ID: 3, EventKey: "post:3:new_post", EventAt: base.Add(2 * time.Hour)},
		{ID: 1, EventKey: "post:1:new_post", EventAt: base},
		{ID: 2, EventKey: "post:2:new_comment", EventAt: base},
		// Duplicate of event ID 1 (same event key) must be dropped even though
		// it carries a different row id and a later timestamp.
		{ID: 10, EventKey: "post:1:new_post", EventAt: base.Add(30 * time.Minute)},
		// Empty key falls back to a unique identity and is kept.
		{ID: 4, EventKey: "", PostID: 9, EventKind: "mention", EventAt: base.Add(time.Hour)},
	}

	out := dedupeDigestEvents(events)

	Expect(len(out)).Equals(4)
	// Tied EventAt (ID 1 and ID 2 both at base) is broken by id ascending,
	// giving a deterministic stable order independent of input order.
	Expect(out[0].ID).Equals(1)
	Expect(out[1].ID).Equals(2)
	Expect(out[2].ID).Equals(4)
	Expect(out[3].ID).Equals(3)
}

func TestDigestWindowStart_UsesConfiguredTimezoneAndClosesAtLocalMidnight(t *testing.T) {
	RegisterT(t)

	ny, err := time.LoadLocation("America/New_York")
	Expect(err).IsNil()

	// A DATE value of 2026-01-19 is scanned at UTC midnight; the window start
	// must be local midnight in New York (05:00 UTC during EST).
	scanned := time.Date(2026, 1, 19, 0, 0, 0, 0, time.UTC)
	start := digestWindowStart(scanned, ny)
	Expect(start.Format("2006-01-02 15:04 MST")).Equals("2026-01-19 00:00 EST")

	end := start.Add(24 * time.Hour)
	Expect(end.Equal(time.Date(2026, 1, 20, 5, 0, 0, 0, time.UTC))).IsTrue()

	// Just before local midnight on Jan 20 the window is still open.
	open := time.Date(2026, 1, 20, 4, 59, 0, 0, time.UTC)
	Expect(open.Before(end)).IsTrue()

	// One minute after local midnight the window is closed and due.
	closed := time.Date(2026, 1, 20, 5, 1, 0, 0, time.UTC)
	Expect(closed.Before(end)).IsFalse()
}
