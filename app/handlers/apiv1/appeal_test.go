package apiv1_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/handlers/apiv1"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/mock"
)

var appealDecliner = &entity.User{
	ID:     99,
	Name:   "Declining Mod",
	Email:  "mod@got.com",
	Tenant: mock.DemoTenant,
	Status: enum.UserActive,
	Role:   enum.RoleAdministrator,
}

func declinedPost() *entity.Post {
	declinerID := appealDecliner.ID
	return &entity.Post{
		ID:                   10,
		Number:               10,
		Title:                "Declined post",
		Slug:                 "declined-post",
		Status:               enum.PostDeleted,
		IsApproved:           false,
		User:                 mock.AryaStark,
		ModerationDeclinedBy: &declinerID,
		Response: &entity.PostResponse{
			Text:        "Post declined during moderation",
			RespondedAt: time.Now(),
			User:        appealDecliner,
		},
	}
}

func pendingAppeal() *entity.PostAppeal {
	return &entity.PostAppeal{
		ID:         5,
		PostID:     10,
		Reason:     "Please reconsider",
		Status:     enum.AppealPending,
		User:       mock.AryaStark,
		DeclinedBy: appealDecliner,
	}
}

func TestSubmitAppealHandler(t *testing.T) {
	RegisterT(t)

	post := declinedPost()
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = post
		return nil
	})

	var submitted *cmd.SubmitAppeal
	bus.AddHandler(func(ctx context.Context, c *cmd.SubmitAppeal) error {
		submitted = c
		c.Result = pendingAppeal()
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 10).
		ExecutePost(apiv1.SubmitAppeal(), `{ "reason": "Please reconsider" }`)

	Expect(code).Equals(http.StatusOK)
	Expect(submitted.Post.ID).Equals(10)
	Expect(submitted.Reason).Equals("Please reconsider")
}

func TestSubmitAppealHandler_NotTheAuthor(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = declinedPost()
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("number", 10).
		ExecutePost(apiv1.SubmitAppeal(), `{ "reason": "I am not the author" }`)

	Expect(code).Equals(http.StatusBadRequest)
}

func TestSubmitAppealHandler_NotAppealable(t *testing.T) {
	RegisterT(t)

	// An approved post was never declined during moderation
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = &entity.Post{ID: 10, Number: 10, Status: enum.PostOpen, IsApproved: true, User: mock.AryaStark}
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 10).
		ExecutePost(apiv1.SubmitAppeal(), `{ "reason": "Appealing anyway" }`)

	Expect(code).Equals(http.StatusBadRequest)
}

func TestSubmitAppealHandler_MissingReason(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = declinedPost()
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 10).
		ExecutePost(apiv1.SubmitAppeal(), `{ "reason": "  " }`)

	Expect(code).Equals(http.StatusBadRequest)
}

func TestSubmitAppealHandler_DuplicateAppealConflicts(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = declinedPost()
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.SubmitAppeal) error {
		return app.ErrConflict
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 10).
		ExecutePost(apiv1.SubmitAppeal(), `{ "reason": "One appeal already exists" }`)

	Expect(code).Equals(http.StatusConflict)
}

func TestWithdrawAppealHandler(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = declinedPost()
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.WithdrawAppeal) error {
		c.Result = true
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 10).
		Execute(apiv1.WithdrawAppeal())

	Expect(code).Equals(http.StatusOK)
}

func TestWithdrawAppealHandler_NothingPending(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = declinedPost()
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.WithdrawAppeal) error {
		c.Result = false
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 10).
		Execute(apiv1.WithdrawAppeal())

	Expect(code).Equals(http.StatusNotFound)
}

func TestResolveAppealHandler(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetAppealByID) error {
		q.Result = pendingAppeal()
		return nil
	})
	bus.AddHandler(func(ctx context.Context, c *cmd.ResolveAppeal) error {
		c.Result = true
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetPostByID) error {
		q.Result = declinedPost()
		return nil
	})

	var restored *cmd.RestoreDeclinedPost
	bus.AddHandler(func(ctx context.Context, c *cmd.RestoreDeclinedPost) error {
		restored = c
		return nil
	})

	// Jon Snow did not decline the post, so he may rule on the appeal
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("id", 5).
		ExecutePost(apiv1.ResolveAppeal(), `{ "approve": true }`)

	Expect(code).Equals(http.StatusOK)
	Expect(restored).IsNotNil()
	Expect(restored.PostID).Equals(10)
}

func TestResolveAppealHandler_DecliningModeratorCannotRule(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetAppealByID) error {
		q.Result = pendingAppeal()
		return nil
	})

	// The moderator who declined the post must not rule on the appeal
	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(appealDecliner).
		AddParam("id", 5).
		ExecutePost(apiv1.ResolveAppeal(), `{ "approve": true }`)

	Expect(code).Equals(http.StatusForbidden)
}

func TestResolveAppealHandler_ConcurrentRulingConflicts(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetAppealByID) error {
		q.Result = pendingAppeal()
		return nil
	})
	// Another ruling landed first: the atomic update matched nothing
	bus.AddHandler(func(ctx context.Context, c *cmd.ResolveAppeal) error {
		c.Result = false
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("id", 5).
		ExecutePost(apiv1.ResolveAppeal(), `{ "approve": false }`)

	Expect(code).Equals(http.StatusConflict)
}

func TestResolveAppealHandler_AlreadyResolved(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetAppealByID) error {
		appeal := pendingAppeal()
		appeal.Status = enum.AppealUpheld
		q.Result = appeal
		return nil
	})

	code, _ := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.JonSnow).
		AddParam("id", 5).
		ExecutePost(apiv1.ResolveAppeal(), `{ "approve": false }`)

	Expect(code).Equals(http.StatusConflict)
}

func TestGetAppealHandler(t *testing.T) {
	RegisterT(t)

	bus.AddHandler(func(ctx context.Context, q *query.GetPostByNumber) error {
		q.Result = declinedPost()
		return nil
	})
	bus.AddHandler(func(ctx context.Context, q *query.GetAppealByPost) error {
		q.Result = pendingAppeal()
		return nil
	})

	// The author can see their appeal
	code, json := mock.NewServer().
		OnTenant(mock.DemoTenant).
		AsUser(mock.AryaStark).
		AddParam("number", 10).
		ExecuteAsJSON(apiv1.GetAppeal())

	Expect(code).Equals(http.StatusOK)
	Expect(json.String("appeal.reason")).Equals("Please reconsider")
}
