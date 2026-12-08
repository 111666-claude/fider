package postgres

import (
	"context"
	"strconv"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/services/sqlstore/dbEntities"
)

// voteAllocationRow is the scan target for the current user's allocations.
type voteAllocationRow struct {
	PostID     int    `db:"post_id"`
	PostNumber int    `db:"post_number"`
	Title      string `db:"title"`
	Points     int    `db:"points"`
}

// maxVotePoints is a sanity ceiling for a single allocation; the tenant budget
// (which is at most actions.MaxVotePointsBudget) is the real enforced ceiling.
const maxVotePoints = 10000

func addVote(ctx context.Context, c *cmd.AddVote) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if !c.Post.CanBeVoted() {
			return nil
		}

		// In tenants with the point budget enabled every vote is an allocation of
		// exactly one point, so it goes through the same budget-guarded path as the
		// explicit point API. Internal callers (post creation auto-vote, merging a
		// duplicate) treat a full budget as a best-effort no-op instead of failing
		// the surrounding operation.
		if tenant.IsVotePointsEnabled() {
			_, err := applyVotePoints(trx, tenant, c.User, c.Post, 1)
			if errors.Cause(err) == app.ErrVotePointsBudgetExceeded {
				return nil
			}
			return err
		}

		_, err := trx.Execute(
			`INSERT INTO post_votes (tenant_id, user_id, post_id, created_at) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
			tenant.ID, c.User.ID, c.Post.ID, time.Now(),
		)

		if err != nil {
			return errors.Wrap(err, "failed add vote to post")
		}

		return nil
	})
}

func removeVote(ctx context.Context, c *cmd.RemoveVote) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if !c.Post.CanBeVoted() {
			return nil
		}

		_, err := trx.Execute(`DELETE FROM post_votes WHERE user_id = $1 AND post_id = $2 AND tenant_id = $3`, c.User.ID, c.Post.ID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to remove vote from post")
		}

		return nil
	})
}

// setVotePoints applies an explicit point allocation request. The tenant budget
// and the concurrency invariant are enforced inside applyVotePoints.
func setVotePoints(ctx context.Context, c *cmd.SetVotePoints) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if c.Points < 0 || c.Points > maxVotePoints {
			return errors.Wrap(app.ErrVotePointsInvalid, "points must be between 0 and %d", maxVotePoints)
		}

		// Legacy tenants never expose the point API; keep the command usable by
		// falling back to the classic insert/delete semantics.
		if !tenant.IsVotePointsEnabled() {
			if c.Points == 0 {
				return deleteVoteAllocation(trx, tenant, c.User, c.Post)
			}
			if c.Points != 1 {
				return errors.Wrap(app.ErrVotePointsInvalid, "point allocations are disabled for this tenant")
			}
			_, err := insertVoteRow(trx, tenant, c.User, c.Post, 1)
			return err
		}

		budget, err := applyVotePoints(trx, tenant, c.User, c.Post, c.Points)
		if err != nil {
			return err
		}
		c.Result = budget
		return nil
	})
}

func getMyVoteBudget(ctx context.Context, q *query.GetMyVoteBudget) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = &entity.VoteBudget{
			Budget:      tenant.VotePointsBudget,
			Allocations: make([]*entity.VoteAllocation, 0),
		}

		if !tenant.IsVotePointsEnabled() || user == nil {
			return nil
		}

		var used int
		if err := trx.Scalar(&used,
			`SELECT COALESCE(SUM(points), 0) FROM post_votes WHERE tenant_id = $1 AND user_id = $2`,
			tenant.ID, user.ID,
		); err != nil {
			return errors.Wrap(err, "failed to get used vote points")
		}
		q.Result.Used = used
		q.Result.Remaining = tenant.VotePointsBudget - used
		if q.Result.Remaining < 0 {
			q.Result.Remaining = 0
		}

		rows := []*voteAllocationRow{}
		if err := trx.Select(&rows, `
			SELECT p.id AS post_id, p.number AS post_number, p.title AS title, pv.points AS points
			FROM post_votes pv
			INNER JOIN posts p ON p.id = pv.post_id AND p.tenant_id = pv.tenant_id
			WHERE pv.tenant_id = $1 AND pv.user_id = $2
			ORDER BY pv.created_at ASC, pv.post_id ASC`,
			tenant.ID, user.ID,
		); err != nil {
			return errors.Wrap(err, "failed to get vote point allocations")
		}

		q.Result.Allocations = make([]*entity.VoteAllocation, len(rows))
		for i, row := range rows {
			q.Result.Allocations[i] = &entity.VoteAllocation{
				PostID:     row.PostID,
				PostNumber: row.PostNumber,
				Title:      row.Title,
				Points:     row.Points,
			}
		}
		return nil
	})
}

// applyVotePoints upserts the user's allocation on post with exactly points and
// returns the resulting budget state.
//
// Concurrency safety: every allocation change for a user first takes a row lock
// on that user's users row (SELECT ... FOR UPDATE). Concurrent requests for the
// same user are therefore serialized, and the used-points sum is computed and the
// budget checked while holding that lock. With the default Read Committed isolation
// the second transaction sees the first one's committed allocation, so the sum of
// all committed allocations can never exceed tenant.VotePointsBudget.
func applyVotePoints(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User, post *entity.Post, points int) (*entity.VoteBudget, error) {
	budget := tenant.VotePointsBudget
	if budget <= 0 {
		_, err := insertVoteRow(trx, tenant, user, post, 1)
		return nil, err
	}
	if points < 0 || points > budget {
		return nil, errors.Wrap(app.ErrVotePointsInvalid, "allocation of %d points is outside the 0..%d budget", points, budget)
	}
	if post != nil && !post.CanBeVoted() {
		// Mirror the legacy vote behaviour: closed/declined/duplicate posts do not
		// accept vote changes, and the request is a no-op.
		return loadVoteBudget(trx, tenant, user)
	}

	// Serialize all allocation changes of this user across concurrent requests.
	var lockedUserID int
	if err := trx.Scalar(&lockedUserID,
		`SELECT id FROM users WHERE id = $1 AND tenant_id = $2 FOR UPDATE`,
		user.ID, tenant.ID,
	); err != nil {
		return nil, errors.Wrap(err, "failed to lock vote budget for user '%d'", user.ID)
	}

	if points == 0 {
		if err := deleteVoteAllocation(trx, tenant, user, post); err != nil {
			return nil, err
		}
		return loadVoteBudget(trx, tenant, user)
	}

	var currentPoints int
	if err := trx.Scalar(&currentPoints,
		`SELECT COALESCE(MAX(points), 0) FROM post_votes WHERE tenant_id = $1 AND user_id = $2 AND post_id = $3`,
		tenant.ID, user.ID, post.ID,
	); err != nil {
		return nil, errors.Wrap(err, "failed to get current allocation of post '%d'", post.ID)
	}

	var pointsOnOtherPosts int
	if err := trx.Scalar(&pointsOnOtherPosts,
		`SELECT COALESCE(SUM(points), 0) FROM post_votes WHERE tenant_id = $1 AND user_id = $2 AND post_id <> $3`,
		tenant.ID, user.ID, post.ID,
	); err != nil {
		return nil, errors.Wrap(err, "failed to sum allocated vote points")
	}

	newTotal := pointsOnOtherPosts + points
	if newTotal > budget {
		remaining := budget - (pointsOnOtherPosts + currentPoints)
		if remaining < 0 {
			remaining = 0
		}
		return nil, errors.Wrap(app.ErrVotePointsBudgetExceeded,
			"cannot allocate %d points to post %d: only %d of %d budget points remain (other allocations use %d)",
			points, post.Number, remaining, budget, pointsOnOtherPosts)
	}

	if _, err := trx.Execute(`
		INSERT INTO post_votes (tenant_id, user_id, post_id, created_at, points)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, post_id) DO UPDATE SET points = EXCLUDED.points`,
		tenant.ID, user.ID, post.ID, time.Now(), points,
	); err != nil {
		return nil, errors.Wrap(err, "failed to set vote points on post '%d'", post.ID)
	}

	return loadVoteBudget(trx, tenant, user)
}

func insertVoteRow(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User, post *entity.Post, points int) (int64, error) {
	return trx.Execute(
		`INSERT INTO post_votes (tenant_id, user_id, post_id, created_at, points)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (user_id, post_id) DO NOTHING`,
		tenant.ID, user.ID, post.ID, time.Now(), points,
	)
}

func deleteVoteAllocation(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User, post *entity.Post) error {
	_, err := trx.Execute(
		`DELETE FROM post_votes WHERE tenant_id = $1 AND user_id = $2 AND post_id = $3`,
		tenant.ID, user.ID, post.ID,
	)
	if err != nil {
		return errors.Wrap(err, "failed to remove vote allocation from post '%d'", post.ID)
	}
	return nil
}

// loadVoteBudget recomputes the user's budget state inside the current transaction.
func loadVoteBudget(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) (*entity.VoteBudget, error) {
	budget := &entity.VoteBudget{
		Budget:      tenant.VotePointsBudget,
		Allocations: make([]*entity.VoteAllocation, 0),
	}
	var used int
	if err := trx.Scalar(&used,
		`SELECT COALESCE(SUM(points), 0) FROM post_votes WHERE tenant_id = $1 AND user_id = $2`,
		tenant.ID, user.ID,
	); err != nil {
		return nil, errors.Wrap(err, "failed to get used vote points")
	}
	budget.Used = used
	budget.Remaining = tenant.VotePointsBudget - used
	if budget.Remaining < 0 {
		budget.Remaining = 0
	}

	rows := []*voteAllocationRow{}
	if err := trx.Select(&rows, `
		SELECT p.id AS post_id, p.number AS post_number, p.title AS title, pv.points AS points
		FROM post_votes pv
		INNER JOIN posts p ON p.id = pv.post_id AND p.tenant_id = pv.tenant_id
		WHERE pv.tenant_id = $1 AND pv.user_id = $2
		ORDER BY pv.created_at ASC, pv.post_id ASC`,
		tenant.ID, user.ID,
	); err != nil {
		return nil, errors.Wrap(err, "failed to get vote point allocations")
	}
	for _, row := range rows {
		budget.Allocations = append(budget.Allocations, &entity.VoteAllocation{
			PostID:     row.PostID,
			PostNumber: row.PostNumber,
			Title:      row.Title,
			Points:     row.Points,
		})
	}
	return budget, nil
}

func listPostVotes(ctx context.Context, q *query.ListPostVotes) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		q.Result = make([]*entity.Vote, 0)
		sqlLimit := "ALL"
		if q.Limit > 0 {
			sqlLimit = strconv.Itoa(q.Limit)
		}

		emailColumn := "''"
		if q.IncludeEmail {
			emailColumn = "u.email"
		}

		votes := []*dbEntities.Vote{}
		err := trx.Select(&votes, `
		SELECT
			pv.created_at,
			pv.points,
			u.id AS user_id,
			u.name AS user_name,
			`+emailColumn+` AS user_email,
			u.avatar_type AS user_avatar_type,
			u.avatar_bkey AS user_avatar_bkey
		FROM post_votes pv
		INNER JOIN users u
		ON u.id = pv.user_id
		AND u.tenant_id = pv.tenant_id
		WHERE pv.post_id = $1
		AND pv.tenant_id = $2
		ORDER BY pv.created_at
		LIMIT `+sqlLimit, q.PostID, tenant.ID)
		if err != nil {
			return errors.Wrap(err, "failed to get votes of post")
		}

		q.Result = make([]*entity.Vote, len(votes))
		for i, vote := range votes {
			q.Result[i] = vote.ToModel(ctx)
		}

		return nil
	})
}
