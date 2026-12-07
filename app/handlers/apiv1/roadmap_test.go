package apiv1_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

func roadmapIntPtr(v int) *int { return &v }

func TestSetRoadmapCapacityHandler_Create(t *testing.T) {
	RegisterT(t)

	var received *cmd.SetRoadmapStageCapacity
	bus.AddHandler(func(ctx context.Context, c *cmd.SetRoadmapStageCapacity) error {
		received = c
		c.Result = &entity.RoadmapStageCapacity{Status: c.Status, Capacity: c.Capacity}
		return nil
	})

	code, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("status", "planned").
		ExecutePost(apiv1.SetRoadmapCapacity(), `{"capacity": 2}`)

	Expect(code).Equals(http.StatusOK)
	Expect(received).IsNotNil()
	Expect(received.Status).Equals(enum.PostPlanned)
	Expect(received.Capacity).Equals(roadmapIntPtr(2))

	var response entity.RoadmapStageCapacity
	Expect(json.Unmarshal(recorder.Body.Bytes(), &response)).IsNil()
	Expect(response.Status).Equals(enum.PostPlanned)
	Expect(response.Capacity).Equals(roadmapIntPtr(2))
}

func TestSetRoadmapCapacityHandler_Remove(t *testing.T) {
	RegisterT(t)

	var received *cmd.SetRoadmapStageCapacity
	bus.AddHandler(func(ctx context.Context, c *cmd.SetRoadmapStageCapacity) error {
		received = c
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("status", "started").
		ExecutePost(apiv1.SetRoadmapCapacity(), `{"capacity": null}`)

	Expect(code).Equals(http.StatusOK)
	Expect(received).IsNotNil()
	Expect(received.Status).Equals(enum.PostStarted)
	Expect(received.Capacity).IsNil()
}

func TestSetRoadmapCapacityHandler_InvalidStage(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, c *cmd.SetRoadmapStageCapacity) error {
		t.Fatal("command should not be dispatched for an invalid stage")
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("status", "backlog").
		ExecutePost(apiv1.SetRoadmapCapacity(), `{"capacity": 2}`)

	Expect(code).Equals(http.StatusBadRequest)
}

func TestSetRoadmapCapacityHandler_InvalidCapacity(t *testing.T) {
	RegisterT(t)

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("status", "planned").
		ExecutePost(apiv1.SetRoadmapCapacity(), `{"capacity": -1}`)

	Expect(code).Equals(http.StatusBadRequest)
}

func TestSetRoadmapCapacityHandler_ForbiddenForVisitor(t *testing.T) {
	RegisterT(t)

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("status", "planned").
		ExecutePost(apiv1.SetRoadmapCapacity(), `{"capacity": 2}`)

	Expect(code).Equals(http.StatusForbidden)
}

func TestGetRoadmapWaitlistHandler(t *testing.T) {
	RegisterT(t)

	var received *query.GetRoadmapWaitlist
	bus.AddHandler(func(ctx context.Context, q *query.GetRoadmapWaitlist) error {
		received = q
		q.Result = []*entity.PostWaitlistEntry{
			{ID: 1, PostID: 42, Stage: enum.PostPlanned, Position: 1},
		}
		return nil
	})

	code, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		WithURL("http://demo.test.fider.io/api/v1/roadmap/waitlist?status=planned").
		Execute(apiv1.GetRoadmapWaitlist())

	Expect(code).Equals(http.StatusOK)
	Expect(received).IsNotNil()
	Expect(received.Status).Equals(enum.PostPlanned)

	var payload struct {
		Status   string                      `json:"status"`
		Waitlist []*entity.PostWaitlistEntry `json:"waitlist"`
	}
	Expect(json.Unmarshal(recorder.Body.Bytes(), &payload)).IsNil()
	Expect(payload.Status).Equals("planned")
	Expect(payload.Waitlist).HasLen(1)
	Expect(payload.Waitlist[0].PostID).Equals(42)
	Expect(payload.Waitlist[0].Position).Equals(1)
}

func TestGetRoadmapWaitlistHandler_DefaultsToPlanned(t *testing.T) {
	RegisterT(t)

	var received *query.GetRoadmapWaitlist
	bus.AddHandler(func(ctx context.Context, q *query.GetRoadmapWaitlist) error {
		received = q
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		Execute(apiv1.GetRoadmapWaitlist())

	Expect(code).Equals(http.StatusOK)
	Expect(received.Status).Equals(enum.PostPlanned)
}

func TestGetRoadmapWaitlistHandler_InvalidStatus(t *testing.T) {
	RegisterT(t)

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		WithURL("http://demo.test.fider.io/api/v1/roadmap/waitlist?status=bogus").
		Execute(apiv1.GetRoadmapWaitlist())

	Expect(code).Equals(http.StatusBadRequest)
}

func TestGetRoadmapCapacitiesHandler(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetRoadmapStageCapacities) error {
		q.Result = []*entity.RoadmapStageCapacity{
			{ID: 1, Status: enum.PostPlanned, Capacity: roadmapIntPtr(2), Occupied: 2, Waiting: 1},
		}
		return nil
	})

	code, recorder := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		Execute(apiv1.GetRoadmapCapacities())

	Expect(code).Equals(http.StatusOK)

	var capacities []*entity.RoadmapStageCapacity
	Expect(json.Unmarshal(recorder.Body.Bytes(), &capacities)).IsNil()
	Expect(capacities).HasLen(1)
	Expect(capacities[0].Status).Equals(enum.PostPlanned)
	Expect(capacities[0].Capacity).Equals(roadmapIntPtr(2))
	Expect(capacities[0].Waiting).Equals(1)
}
