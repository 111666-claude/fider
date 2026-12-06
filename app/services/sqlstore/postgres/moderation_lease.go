package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/dbx"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/rand"
	"github.com/lib/pq"
)

// moderationLeaseTokenLength is the length of the opaque claim capability token.
const moderationLeaseTokenLength = 40

// dbModerationClaim is the row mapped from moderation_claims (plus joined claimant name).
type dbModerationClaim struct {
	ID             int64          `db:"id"`
	TenantID       int            `db:"tenant_id"`
	ItemType       string         `db:"item_type"`
	ItemID         int            `db:"item_id"`
	ClaimantUserID int            `db:"claimant_user_id"`
	Token          string         `db:"token"`
	Status         string         `db:"status"`
	Decision       dbx.NullString `db:"decision"`
	ClaimedAt      time.Time      `db:"claimed_at"`
	ExpiresAt      time.Time      `db:"expires_at"`
	ReleasedAt     dbx.NullTime   `db:"released_at"`
	CompletedAt    dbx.NullTime   `db:"completed_at"`
	ClaimantName   string         `db:"claimant_name"`
	Inserted       bool           `db:"inserted"`
}

func (c *dbModerationClaim) toModel(includeToken bool) *entity.ModerationClaim {
	claim := &entity.ModerationClaim{
		ID:             c.ID,
		TenantID:       c.TenantID,
		ItemType:       c.ItemType,
		ItemID:         c.ItemID,
		ClaimantUserID: c.ClaimantUserID,
		ClaimantName:   c.ClaimantName,
		Status:         c.Status,
		ClaimedAt:      c.ClaimedAt,
		ExpiresAt:      c.ExpiresAt,
	}
	if c.Decision.Valid {
		claim.Decision = c.Decision.String
	}
	if c.ReleasedAt.Valid {
		t := c.ReleasedAt.Time
		claim.ReleasedAt = &t
	}
	if c.CompletedAt.Valid {
		t := c.CompletedAt.Time
		claim.CompletedAt = &t
	}
	if includeToken {
		claim.Token = c.Token
	}
	return claim
}

// sanitizedClaim returns the claim without its token, safe to return to another
// moderator who is blocked from claiming.
func sanitizedClaim(c *entity.ModerationClaim) *entity.ModerationClaim {
	if c == nil {
		return nil
	}
	copy := *c
	copy.Token = ""
	return &copy
}

func normalizeModerationItemType(raw string) (string, *entity.ModerationClaimError) {
	switch raw {
	case entity.ModerationItemPost, "posts":
		return entity.ModerationItemPost, nil
	case entity.ModerationItemComment, "comments":
		return entity.ModerationItemComment, nil
	default:
		return "", &entity.ModerationClaimError{
			Code:    entity.ModerationClaimErrInvalidType,
			Message: "item type must be \"post\" or \"comment\"",
		}
	}
}

func claimNotFoundError(itemType string, itemID int) *entity.ModerationClaimError {
	return &entity.ModerationClaimError{
		Code:    entity.ModerationClaimErrNotFound,
		Message: "Moderation item not found in this tenant",
		Claim:   &entity.ModerationClaim{ItemType: itemType, ItemID: itemID},
	}
}

// loadModerationItemState reports whether the polymorphic item exists in the
// tenant and whether it is still awaiting moderation. All lookups are tenant
// scoped, so an item id belonging to another tenant is indistinguishable from
// a missing item.
func loadModerationItemState(trx *dbx.Trx, tenantID int, itemType string, itemID int) (exists bool, pending bool, postID int, err error) {
	if itemType == entity.ModerationItemPost {
		var row struct {
			Pending bool `db:"pending"`
		}
		err = trx.Get(&row, `
			SELECT (p.is_approved = false AND p.status <> $3) AS pending
			FROM posts p
			WHERE p.id = $1 AND p.tenant_id = $2`,
			itemID, tenantID, enum.PostDeleted)
		if errors.Cause(err) == app.ErrNotFound {
			return false, false, 0, nil
		}
		if err != nil {
			return false, false, 0, err
		}
		return true, row.Pending, 0, nil
	}

	var row struct {
		Pending bool `db:"pending"`
		PostID  int  `db:"post_id"`
	}
	err = trx.Get(&row, `
		SELECT (c.is_approved = false AND c.deleted_at IS NULL) AS pending, c.post_id AS post_id
		FROM comments c
		WHERE c.id = $1 AND c.tenant_id = $2`,
		itemID, tenantID)
	if errors.Cause(err) == app.ErrNotFound {
		return false, false, 0, nil
	}
	if err != nil {
		return false, false, 0, err
	}
	return true, row.Pending, row.PostID, nil
}

// lockModerationClaim loads the current claim row for an item and locks it for
// the remainder of the transaction. Returns app.ErrNotFound when no claim exists.
func lockModerationClaim(trx *dbx.Trx, tenantID int, itemType string, itemID int) (*dbModerationClaim, error) {
	claim := &dbModerationClaim{}
	err := trx.Get(claim, `
		SELECT mc.id, mc.tenant_id, mc.item_type, mc.item_id, mc.claimant_user_id, mc.token,
		       mc.status, mc.decision, mc.claimed_at, mc.expires_at, mc.released_at, mc.completed_at,
		       COALESCE(u.name, '') AS claimant_name
		FROM moderation_claims mc
		LEFT JOIN users u ON u.id = mc.claimant_user_id AND u.tenant_id = mc.tenant_id
		WHERE mc.tenant_id = $1 AND mc.item_type = $2 AND mc.item_id = $3
		FOR UPDATE OF mc`,
		tenantID, itemType, itemID)
	if err != nil {
		return nil, err
	}
	return claim, nil
}

func insertModerationAudit(trx *dbx.Trx, tenantID, actorUserID int, itemType string, itemID int, action, result string, detail map[string]any) error {
	detailJSON, err := json.Marshal(detail)
	if err != nil {
		return errors.Wrap(err, "failed to encode moderation audit detail")
	}
	actor := sql.NullInt64{}
	if actorUserID > 0 {
		actor.Int64 = int64(actorUserID)
		actor.Valid = true
	}
	_, err = trx.Execute(`
		INSERT INTO moderation_audit_events
			(tenant_id, item_type, item_id, actor_user_id, action, result, detail)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7::jsonb)`,
		tenantID, itemType, itemID, actor, action, result, string(detailJSON))
	if err != nil {
		return errors.Wrap(err, "failed to insert moderation audit event")
	}
	return nil
}

func isUniqueViolation(err error) bool {
	pqErr, ok := errors.Cause(err).(*pq.Error)
	return ok && pqErr.Code == "23505"
}

// claimModerationItem implements cmd.ClaimModerationItem.
func claimModerationItem(ctx context.Context, c *cmd.ClaimModerationItem) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if user == nil {
			return &entity.ModerationClaimError{Code: entity.ModerationClaimErrRequired, Message: "authenticated moderator required"}
		}

		itemType, claimErr := normalizeModerationItemType(c.Type)
		if claimErr != nil {
			return claimErr
		}

		lease := c.Lease
		if lease <= 0 {
			lease = cmd.DefaultModerationLease
		}
		leaseSeconds := int64(lease.Seconds())
		if leaseSeconds < 1 {
			leaseSeconds = 1
		}

		exists, pending, _, err := loadModerationItemState(trx, tenant.ID, itemType, c.ItemID)
		if err != nil {
			return errors.Wrap(err, "failed to load moderation item")
		}
		if !exists {
			return claimNotFoundError(itemType, c.ItemID)
		}
		if !pending {
			return &entity.ModerationClaimError{
				Code:    entity.ModerationClaimErrNotPending,
				Message: "This item has already been moderated",
				Claim:   &entity.ModerationClaim{ItemType: itemType, ItemID: c.ItemID},
			}
		}

		now := time.Now()

		// Fast path: read the current claim (if any) to decide the outcome and
		// produce the right audit event. The atomic UPSERT below is the real
		// concurrency guard; this read only shapes the result/audit.
		existing, lockErr := lockModerationClaim(trx, tenant.ID, itemType, c.ItemID)
		if lockErr != nil && errors.Cause(lockErr) != app.ErrNotFound {
			return errors.Wrap(lockErr, "failed to lock moderation claim")
		}
		hasExisting := lockErr == nil

		outcome := "claimed"
		auditAction := entity.ModerationAuditClaim
		auditDetail := map[string]any{"leaseSeconds": leaseSeconds}
		rotateToken := true

		switch {
		case !hasExisting:
			outcome = "claimed"
		case existing.Status == entity.ModerationClaimCompleted:
			return &entity.ModerationClaimError{
				Code:    entity.ModerationClaimErrAlreadyDecided,
				Message: "This item has already been decided",
				Claim:   sanitizedClaim(existing.toModel(false)),
			}
		case existing.ClaimantUserID == user.ID && existing.Status == entity.ModerationClaimActive:
			// Renewal by the same claimant: keep the token so in-flight
			// submissions and page refreshes keep working.
			outcome = "renewed"
			rotateToken = false
		case existing.Status == entity.ModerationClaimActive && existing.ExpiresAt.After(now):
			// Another moderator holds a valid lease: reject, but record the
			// denied attempt for the audit trail. Never leak the token.
			if auditErr := insertModerationAudit(trx, tenant.ID, user.ID, itemType, c.ItemID,
				entity.ModerationAuditClaimDenied, entity.ModerationClaimErrHeldByOther,
				map[string]any{"reason": "held_by_other", "claimantUserId": existing.ClaimantUserID}); auditErr != nil {
				return auditErr
			}
			return &entity.ModerationClaimError{
				Code:    entity.ModerationClaimErrHeldByOther,
				Message: "Another moderator is currently reviewing this item",
				Claim:   sanitizedClaim(existing.toModel(false)),
			}
		case existing.Status == entity.ModerationClaimActive:
			// Lease expired while active: takeover.
			outcome = "taken_over"
			auditAction = entity.ModerationAuditClaimTakeover
			auditDetail["previousClaimantUserId"] = existing.ClaimantUserID
		case existing.Status == entity.ModerationClaimReleased:
			// A released lease is free; this is a fresh claim.
			outcome = "claimed"
			auditDetail["previousClaimantUserId"] = existing.ClaimantUserID
		}

		token := rand.String(moderationLeaseTokenLength)
		if !rotateToken && hasExisting {
			token = existing.Token
		}

		// Atomic claim write. The unique key guarantees a single current claim
		// per item; the WHERE clause makes a competing valid lease block the
		// update (RETURNING then yields no row).
		row := &dbModerationClaim{}
		err = trx.Get(row, `
			INSERT INTO moderation_claims
				(tenant_id, item_type, item_id, claimant_user_id, token, status,
				 decision, claimed_at, expires_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'active', NULL, NOW(),
			        NOW() + make_interval(secs => $6), NOW(), NOW())
			ON CONFLICT (tenant_id, item_type, item_id) DO UPDATE SET
				claimant_user_id = EXCLUDED.claimant_user_id,
				token            = CASE
					WHEN moderation_claims.claimant_user_id = EXCLUDED.claimant_user_id
					     AND moderation_claims.status = 'active'
					THEN moderation_claims.token
					ELSE EXCLUDED.token
				END,
				status           = 'active',
				decision         = NULL,
				claimed_at       = CASE
					WHEN moderation_claims.claimant_user_id = EXCLUDED.claimant_user_id
					     AND moderation_claims.status = 'active'
					THEN moderation_claims.claimed_at
					ELSE NOW()
				END,
				expires_at       = NOW() + make_interval(secs => $6),
				released_at      = NULL,
				completed_at     = NULL,
				updated_at       = NOW()
			WHERE moderation_claims.claimant_user_id = EXCLUDED.claimant_user_id
			   OR moderation_claims.status = 'released'
			   OR moderation_claims.expires_at < NOW()
			RETURNING id, tenant_id, item_type, item_id, claimant_user_id, token, status,
			          decision, claimed_at, expires_at, released_at, completed_at,
			          (xmax = 0) AS inserted`,
			tenant.ID, itemType, c.ItemID, user.ID, token, leaseSeconds)
		if err != nil {
			if errors.Cause(err) == app.ErrNotFound {
				// The UPSERT matched a row but its WHERE failed: a concurrent
				// claim by another moderator won the race. Report the holder.
				holder, lockErr := lockModerationClaim(trx, tenant.ID, itemType, c.ItemID)
				if lockErr != nil {
					return errors.Wrap(lockErr, "failed to load winning claim")
				}
				_ = insertModerationAudit(trx, tenant.ID, user.ID, itemType, c.ItemID,
					entity.ModerationAuditClaimDenied, entity.ModerationClaimErrHeldByOther,
					map[string]any{"reason": "lost_race", "claimantUserId": holder.ClaimantUserID})
				return &entity.ModerationClaimError{
					Code:    entity.ModerationClaimErrHeldByOther,
					Message: "Another moderator claimed this item at the same time",
					Claim:   sanitizedClaim(holder.toModel(false)),
				}
			}
			if isUniqueViolation(err) {
				// Defensive: the ON CONFLICT clause should handle this, but if
				// the constraint was hit anyway, re-read the winner.
				holder, lockErr := lockModerationClaim(trx, tenant.ID, itemType, c.ItemID)
				if lockErr != nil {
					return errors.Wrap(lockErr, "failed to load claim after conflict")
				}
				return &entity.ModerationClaimError{
					Code:    entity.ModerationClaimErrHeldByOther,
					Message: "Another moderator is currently reviewing this item",
					Claim:   sanitizedClaim(holder.toModel(false)),
				}
			}
			return errors.Wrap(err, "failed to claim moderation item")
		}

		if err := insertModerationAudit(trx, tenant.ID, user.ID, itemType, c.ItemID,
			auditAction, "", auditDetail); err != nil {
			return err
		}

		c.Outcome = outcome
		c.Result = row.toModel(true)
		c.Result.ClaimantName = user.Name
		return nil
	})
}

// releaseModerationClaim implements cmd.ReleaseModerationClaim.
func releaseModerationClaim(ctx context.Context, c *cmd.ReleaseModerationClaim) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		itemType, claimErr := normalizeModerationItemType(c.Type)
		if claimErr != nil {
			return claimErr
		}

		claim, err := lockModerationClaim(trx, tenant.ID, itemType, c.ItemID)
		if errors.Cause(err) == app.ErrNotFound {
			// Nothing to release: treat as success (idempotent).
			c.Result = false
			return nil
		}
		if err != nil {
			return errors.Wrap(err, "failed to lock moderation claim")
		}

		// Only the current claimant can release; a stale token or a claim now
		// held by someone else is a no-op rather than an error.
		if claim.ClaimantUserID != user.ID {
			c.Result = false
			return nil
		}
		if c.Token != "" && claim.Token != c.Token {
			c.Result = false
			return nil
		}
		if claim.Status != entity.ModerationClaimActive {
			c.Result = false
			return nil
		}

		rows, err := trx.Execute(`
			UPDATE moderation_claims
			SET status = 'released', released_at = NOW(), updated_at = NOW()
			WHERE id = $1 AND status = 'active'`, claim.ID)
		if err != nil {
			return errors.Wrap(err, "failed to release moderation claim")
		}
		if rows == 0 {
			c.Result = false
			return nil
		}

		if err := insertModerationAudit(trx, tenant.ID, user.ID, itemType, c.ItemID,
			entity.ModerationAuditRelease, "", nil); err != nil {
			return err
		}
		c.Result = true
		return nil
	})
}

// applyModerationDecision performs the conditional state transition. It returns
// performed=false when the item was no longer pending (another path moved it).
func applyModerationDecision(trx *dbx.Trx, tenantID, actorUserID int, c *cmd.SubmitModerationDecision) (performed bool, postID int, err error) {
	switch c.Decision {
	case entity.ModerationDecisionApproved:
		if c.Type == entity.ModerationItemPost {
			rows, err := trx.Execute(`
				UPDATE posts SET is_approved = true
				WHERE id = $1 AND tenant_id = $2
				  AND is_approved = false AND status <> $3`,
				c.ItemID, tenantID, enum.PostDeleted)
			if err != nil {
				return false, 0, errors.Wrap(err, "failed to approve post under claim")
			}
			return rows > 0, 0, nil
		}

		err = trx.Scalar(&postID, `
			UPDATE comments SET is_approved = true
			WHERE id = $1 AND tenant_id = $2
			  AND is_approved = false AND deleted_at IS NULL
			RETURNING post_id`, c.ItemID, tenantID)
		if errors.Cause(err) == app.ErrNotFound {
			return false, 0, nil
		}
		if err != nil {
			return false, 0, errors.Wrap(err, "failed to approve comment under claim")
		}
		return true, postID, nil

	case entity.ModerationDecisionDeclined:
		note := c.Note
		if note == "" {
			if c.Type == entity.ModerationItemPost {
				note = "Post declined during moderation"
			} else {
				note = "Comment declined during moderation"
			}
		}

		if c.Type == entity.ModerationItemPost {
			rows, err := trx.Execute(`
				UPDATE posts
				SET status = $3, response = $4, response_date = NOW(), response_user_id = $5
				WHERE id = $1 AND tenant_id = $2
				  AND is_approved = false AND status <> $3`,
				c.ItemID, tenantID, enum.PostDeleted, note, actorUserID)
			if err != nil {
				return false, 0, errors.Wrap(err, "failed to decline post under claim")
			}
			if rows == 0 {
				return false, 0, nil
			}
			// Mirrors setPostResponse: held notifications for a deleted post go away.
			if _, err := trx.Execute("DELETE FROM notifications WHERE tenant_id = $1 AND post_id = $2", tenantID, c.ItemID); err != nil {
				return false, 0, errors.Wrap(err, "failed to delete notifications of declined post")
			}
			return true, 0, nil
		}

		rows, err := trx.Execute(`
			UPDATE comments SET deleted_at = NOW(), deleted_by_id = $3
			WHERE id = $1 AND tenant_id = $2
			  AND is_approved = false AND deleted_at IS NULL`,
			c.ItemID, tenantID, actorUserID)
		if err != nil {
			return false, 0, errors.Wrap(err, "failed to decline comment under claim")
		}
		if rows == 0 {
			return false, 0, nil
		}
		if err := trx.Scalar(&postID, `SELECT post_id FROM comments WHERE id = $1 AND tenant_id = $2`,
			c.ItemID, tenantID); err != nil {
			return false, 0, errors.Wrap(err, "failed to load declined comment's post")
		}
		return true, postID, nil

	default:
		return false, 0, &entity.ModerationClaimError{
			Code:    entity.ModerationClaimErrInvalidType,
			Message: "decision must be \"approve\" or \"decline\"",
		}
	}
}

// submitModerationDecision implements cmd.SubmitModerationDecision: the
// claim token is validated against the locked lease row, the conditional
// transition runs, the claim is completed and one audit decision row is
// written — all in the caller's transaction.
func submitModerationDecision(ctx context.Context, c *cmd.SubmitModerationDecision) error {
	return using(ctx, func(trx *dbx.Trx, tenant *entity.Tenant, user *entity.User) error {
		if user == nil {
			return &entity.ModerationClaimError{Code: entity.ModerationClaimErrRequired, Message: "authenticated moderator required"}
		}
		itemType, claimErr := normalizeModerationItemType(c.Type)
		if claimErr != nil {
			return claimErr
		}
		c.Type = itemType
		if c.Decision != entity.ModerationDecisionApproved && c.Decision != entity.ModerationDecisionDeclined {
			return &entity.ModerationClaimError{Code: entity.ModerationClaimErrInvalidType, Message: "decision must be \"approve\" or \"decline\""}
		}
		if c.ClaimToken == "" {
			return &entity.ModerationClaimError{Code: entity.ModerationClaimErrRequired, Message: "a valid claim token is required"}
		}

		claim, err := lockModerationClaim(trx, tenant.ID, itemType, c.ItemID)
		if errors.Cause(err) == app.ErrNotFound {
			return &entity.ModerationClaimError{
				Code:    entity.ModerationClaimErrInvalidToken,
				Message: "No active claim exists for this item; claim it first",
			}
		}
		if err != nil {
			return errors.Wrap(err, "failed to lock moderation claim")
		}

		// Idempotent retry of a decision already made under this exact token.
		if claim.Status == entity.ModerationClaimCompleted {
			if claim.Token == c.ClaimToken {
				if claim.Decision.String == c.Decision {
					c.Result = &cmd.ModerationDecisionResult{
						Performed: false,
						Duplicate: true,
						Decision:  c.Decision,
						PostID:    0,
						Claim:     claim.toModel(true),
					}
					if itemType == entity.ModerationItemComment {
						_ = trx.Scalar(&c.Result.PostID, "SELECT post_id FROM comments WHERE id = $1 AND tenant_id = $2", c.ItemID, tenant.ID)
					}
					return nil
				}
				return &entity.ModerationClaimError{
					Code:    entity.ModerationClaimErrDecisionMismatch,
					Message: "This claim was already used for a different decision",
					Claim:   sanitizedClaim(claim.toModel(false)),
				}
			}
			return &entity.ModerationClaimError{
				Code:    entity.ModerationClaimErrInvalidToken,
				Message: "The claim token does not match the completed claim",
				Claim:   sanitizedClaim(claim.toModel(false)),
			}
		}

		if claim.Status == entity.ModerationClaimReleased {
			return denySubmit(trx, tenant.ID, user.ID, c, claim,
				entity.ModerationClaimErrInvalidToken, "The claim was released; claim the item again")
		}

		// Active claim: the token and the authenticated user must both match.
		if claim.Token != c.ClaimToken || claim.ClaimantUserID != user.ID {
			return denySubmit(trx, tenant.ID, user.ID, c, claim,
				entity.ModerationClaimErrInvalidToken, "The claim is held by another moderator or the token is invalid")
		}

		if !claim.ExpiresAt.After(time.Now()) {
			return denySubmit(trx, tenant.ID, user.ID, c, claim,
				entity.ModerationClaimErrExpired, "The claim lease has expired; another moderator may take the item over")
		}

		exists, pending, _, err := loadModerationItemState(trx, tenant.ID, itemType, c.ItemID)
		if err != nil {
			return errors.Wrap(err, "failed to load moderation item")
		}
		if !exists {
			return claimNotFoundError(itemType, c.ItemID)
		}
		if !pending {
			return &entity.ModerationClaimError{
				Code:    entity.ModerationClaimErrNotPending,
				Message: "This item has already been moderated",
				Claim:   sanitizedClaim(claim.toModel(false)),
			}
		}

		performed, postID, err := applyModerationDecision(trx, tenant.ID, user.ID, c)
		if err != nil {
			return err
		}
		if !performed {
			// The conditional write matched nothing: the item moved between the
			// pending check and the update (concurrent legacy action).
			return &entity.ModerationClaimError{
				Code:    entity.ModerationClaimErrNotPending,
				Message: "This item was already moderated by another request",
				Claim:   sanitizedClaim(claim.toModel(false)),
			}
		}

		decision := c.Decision
		_, err = trx.Execute(`
			UPDATE moderation_claims
			SET status = 'completed', decision = $3, completed_at = NOW(), updated_at = NOW()
			WHERE id = $1 AND status = 'active' AND token = $2`,
			claim.ID, c.ClaimToken, decision)
		if err != nil {
			return errors.Wrap(err, "failed to complete moderation claim")
		}

		auditAction := entity.ModerationAuditApprove
		if decision == entity.ModerationDecisionDeclined {
			auditAction = entity.ModerationAuditDecline
		}
		auditDetail := map[string]any{"token": c.ClaimToken}
		if c.Note != "" {
			auditDetail["note"] = c.Note
		}
		if err := insertModerationAudit(trx, tenant.ID, user.ID, itemType, c.ItemID,
			auditAction, decision, auditDetail); err != nil {
			return err
		}

		completed := claim.toModel(true)
		completed.Status = entity.ModerationClaimCompleted
		completed.Decision = decision
		now := time.Now()
		completed.CompletedAt = &now

		c.Result = &cmd.ModerationDecisionResult{
			Performed: true,
			Duplicate: false,
			Decision:  decision,
			PostID:    postID,
			Claim:     completed,
		}
		return nil
	})
}

// denySubmit records a rejected conditional submission in the audit trail and
// returns the corresponding claim error.
func denySubmit(trx *dbx.Trx, tenantID, actorUserID int, c *cmd.SubmitModerationDecision, claim *dbModerationClaim, code, message string) error {
	_ = insertModerationAudit(trx, tenantID, actorUserID, c.Type, c.ItemID,
		entity.ModerationAuditSubmitDenied, code,
		map[string]any{"reason": code, "claimantUserId": claim.ClaimantUserID})
	return &entity.ModerationClaimError{
		Code:    code,
		Message: message,
		Claim:   sanitizedClaim(claim.toModel(false)),
	}
}

// attachActiveClaims adds the current active lease (if any) to moderation items.
// The claim token is only exposed to the claimant themselves.
func attachActiveClaims(trx *dbx.Trx, tenantID, currentUserID int, items []*query.ModerationItem) error {
	if len(items) == 0 {
		return nil
	}

	var claims []*dbModerationClaim
	if err := trx.Select(&claims, `
		SELECT mc.id, mc.tenant_id, mc.item_type, mc.item_id, mc.claimant_user_id, mc.token,
		       mc.status, mc.decision, mc.claimed_at, mc.expires_at, mc.released_at, mc.completed_at,
		       COALESCE(u.name, '') AS claimant_name
		FROM moderation_claims mc
		LEFT JOIN users u ON u.id = mc.claimant_user_id AND u.tenant_id = mc.tenant_id
		WHERE mc.tenant_id = $1 AND mc.status = 'active'`, tenantID); err != nil {
		return errors.Wrap(err, "failed to load moderation claims")
	}

	byKey := make(map[string]*dbModerationClaim, len(claims))
	for _, cl := range claims {
		byKey[cl.ItemType+":"+strconv.Itoa(cl.ItemID)] = cl
	}

	for _, item := range items {
		cl, ok := byKey[item.Type+":"+strconv.Itoa(item.ID)]
		if !ok {
			continue
		}
		item.Claim = cl.toModel(cl.ClaimantUserID == currentUserID)
	}
	return nil
}
