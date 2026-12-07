package apiv1

import (
	"net/http"

	"github.com/getfider/fider/app/actions"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/web"
)

// GetRoadmapCapacities returns every configured roadmap stage capacity with
// its current occupied and waitlist counts.
func GetRoadmapCapacities() web.HandlerFunc {
	return func(c *web.Context) error {
		q := &query.GetRoadmapStageCapacities{}
		if err := bus.Dispatch(c, q); err != nil {
			return c.Failure(err)
		}
		return c.Ok(q.Result)
	}
}

// SetRoadmapCapacity creates, updates or removes the optional capacity of one
// roadmap stage. Body: {"capacity": 2} or {"capacity": null} for unlimited.
func SetRoadmapCapacity() web.HandlerFunc {
	return func(c *web.Context) error {
		action := new(actions.SetRoadmapStageCapacity)
		if result := c.BindTo(action); !result.Ok {
			return c.HandleValidation(result)
		}

		command := &cmd.SetRoadmapStageCapacity{
			Status:   action.Stage,
			Capacity: action.Capacity,
		}
		if err := bus.Dispatch(c, command); err != nil {
			return c.Failure(err)
		}

		return c.Ok(command.Result)
	}
}

// GetRoadmapWaitlist returns the active, time-ordered waitlist of one roadmap
// stage. The stage is given as ?status=planned (defaults to "planned").
func GetRoadmapWaitlist() web.HandlerFunc {
	return func(c *web.Context) error {
		statusName := c.QueryParam("status")
		if statusName == "" {
			statusName = enum.PostPlanned.Name()
		}

		status, ok := enum.ParseRoadmapStage(statusName)
		if !ok {
			return c.BadRequest(web.Map{
				"errors": web.Map{"status": "Invalid roadmap stage."},
			})
		}

		q := &query.GetRoadmapWaitlist{Status: status}
		if err := bus.Dispatch(c, q); err != nil {
			return c.Failure(err)
		}
		return c.Ok(web.Map{
			"status":   status.Name(),
			"waitlist": q.Result,
		})
	}
}

// RemoveRoadmapCapacity is the DELETE counterpart of SetRoadmapCapacity: it
// removes the cap and drains the stage waitlist.
func RemoveRoadmapCapacity() web.HandlerFunc {
	return func(c *web.Context) error {
		status, ok := enum.ParseRoadmapStage(c.Param("status"))
		if !ok {
			return c.BadRequest(web.Map{
				"errors": web.Map{"status": "Invalid roadmap stage."},
			})
		}

		command := &cmd.SetRoadmapStageCapacity{Status: status, Capacity: nil}
		if err := bus.Dispatch(c, command); err != nil {
			return c.Failure(err)
		}
		return c.JSON(http.StatusOK, web.Map{})
	}
}
