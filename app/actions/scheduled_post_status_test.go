package actions_test

import (
	"context"
	"testing"
	"time"

	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/clock"
	"github.com/getfider/fider/app/pkg/mock"
)

var actionFrozenNow = time.Date(2026, time.December, 7, 12, 0, 0, 0, time.UTC)

func TestScheduleStatusChange_Validate(t *testing.T) {
	RegisterT(t)
	t.Cleanup(clock.Freeze(actionFrozenNow))

	collaborator := mock.JonSnow
	Expect((&actions.ScheduleStatusChange{}).IsAuthorized(context.Background(), collaborator)).IsTrue()
	Expect((&actions.ScheduleStatusChange{}).IsAuthorized(context.Background(), mock.AryaStark)).IsFalse()
	Expect((&actions.ScheduleStatusChange{}).IsAuthorized(context.Background(), nil)).IsFalse()

	valid := &actions.ScheduleStatusChange{
		Number:    1,
		Status:    enum.PostPlanned.Name(),
		Text:      "roadmap",
		ExecuteAt: actionFrozenNow.Add(2 * time.Hour).Format(time.RFC3339),
		Post:      &entity.Post{ID: 1, Status: enum.PostOpen},
	}
	ExpectSuccess(valid.Validate(context.Background(), collaborator))
	Expect(valid.TargetStatus).Equals(enum.PostPlanned)

	// Unknown status.
	badStatus := &actions.ScheduleStatusChange{
		Status:    "nonsense",
		ExecuteAt: actionFrozenNow.Add(2 * time.Hour).Format(time.RFC3339),
		Post:      &entity.Post{ID: 1, Status: enum.PostOpen},
	}
	ExpectFailed(badStatus.Validate(context.Background(), collaborator), "status")

	// Unscheduleable statuses.
	for _, status := range []enum.PostStatus{enum.PostDuplicate, enum.PostDeleted} {
		unschedulable := &actions.ScheduleStatusChange{
			Status:    status.Name(),
			ExecuteAt: actionFrozenNow.Add(2 * time.Hour).Format(time.RFC3339),
			Post:      &entity.Post{ID: 1, Status: enum.PostOpen},
		}
		ExpectFailed(unschedulable.Validate(context.Background(), collaborator), "status")
	}

	// Missing and malformed execute time.
	noTime := &actions.ScheduleStatusChange{
		Status: enum.PostPlanned.Name(),
		Post:   &entity.Post{ID: 1, Status: enum.PostOpen},
	}
	ExpectFailed(noTime.Validate(context.Background(), collaborator), "executeAt")

	badTime := &actions.ScheduleStatusChange{
		Status:    enum.PostPlanned.Name(),
		ExecuteAt: "not-a-time",
		Post:      &entity.Post{ID: 1, Status: enum.PostOpen},
	}
	ExpectFailed(badTime.Validate(context.Background(), collaborator), "executeAt")

	// A time in the past is rejected.
	pastTime := &actions.ScheduleStatusChange{
		Status:    enum.PostPlanned.Name(),
		ExecuteAt: actionFrozenNow.Add(-time.Hour).Format(time.RFC3339),
		Post:      &entity.Post{ID: 1, Status: enum.PostOpen},
	}
	ExpectFailed(pastTime.Validate(context.Background(), collaborator), "executeAt")

	// Target equal to the current status is pointless and rejected.
	sameStatus := &actions.ScheduleStatusChange{
		Status:    enum.PostOpen.Name(),
		ExecuteAt: actionFrozenNow.Add(2 * time.Hour).Format(time.RFC3339),
		Post:      &entity.Post{ID: 1, Status: enum.PostOpen},
	}
	ExpectFailed(sameStatus.Validate(context.Background(), collaborator), "status")
}
