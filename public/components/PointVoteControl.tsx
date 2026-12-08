import React, { useState } from "react"
import { Post, PostStatus } from "@fider/models"
import { actions, classSet, notify } from "@fider/services"
import { Icon, SignInModal } from "@fider/components"
import { useFider, useVoteBudget } from "@fider/hooks"
import { HStack, VStack } from "@fider/components/layout"
import IconCheck from "@fider/assets/images/heroicons-check.svg"
import "./PointVoteControl.scss"

export interface PointVoteControlProps {
  post: Post
  /** panel: full allocation editor for the post page; card: compact stepper for lists. */
  variant?: "panel" | "card"
  /** Called with the change in the current user's allocation after a successful update. */
  onScoreDelta?: (delta: number) => void
}

/**
 * PointVoteControl is the voting surface for tenants with the optional fixed
 * per-user point budget enabled. The user distributes points across posts with
 * the stepper; the server enforces the budget atomically under a per-user lock,
 * so concurrent allocations can never exceed it.
 */
export const PointVoteControl: React.FC<PointVoteControlProps> = (props) => {
  const { post, variant = "panel", onScoreDelta } = props
  const fider = useFider()
  const budgetEnabled = !!fider.session.tenant.votePointsBudget && fider.session.tenant.votePointsBudget > 0
  const { budget, loading, refresh, setBudget } = useVoteBudget(budgetEnabled && fider.session.isAuthenticated)
  const [busy, setBusy] = useState(false)
  const [scoreDelta, setScoreDelta] = useState(0)
  const [isSignInModalOpen, setIsSignInModalOpen] = useState(false)

  const status = PostStatus.Get(post.status)
  const isClosed = status.closed || fider.isReadOnly
  const isAuthenticated = fider.session.isAuthenticated

  const allocation = budget?.allocations.find((a) => a.postNumber === post.number)
  const myPoints = allocation?.points ?? 0
  const remaining = budget?.remaining ?? 0
  const budgetTotal = budget?.budget ?? fider.session.tenant.votePointsBudget ?? 0
  const displayScore = post.votesCount + scoreDelta

  const changeAllocation = async (next: number) => {
    if (busy || isClosed || !isAuthenticated) {
      if (!isAuthenticated) {
        setIsSignInModalOpen(true)
      }
      return
    }
    if (next < 0 || next === myPoints) {
      return
    }

    setBusy(true)
    const response = await actions.setVotePoints(post.number, next)
    setBusy(false)

    if (response.ok && response.data?.budget) {
      setBudget(response.data.budget)
      const delta = next - myPoints
      setScoreDelta((current) => current + delta)
      onScoreDelta?.(delta)
    } else {
      const message = response.error?.errors?.[0]?.message ?? "Could not update your point allocation."
      notify.error(message)
      // Resync with the server; a concurrent request may have consumed budget.
      void refresh()
    }
  }

  const step = (direction: -1 | 1) => {
    void changeAllocation(myPoints + direction)
  }

  if (!budgetEnabled) {
    // The parent only renders this component in budget mode; keep a safe fallback.
    return null
  }

  if (!isAuthenticated) {
    return (
      <>
        <SignInModal isOpen={isSignInModalOpen} onClose={() => setIsSignInModalOpen(false)} />
        <button
          type="button"
          className={classSet({
            "c-point-vote__signin": true,
            "c-point-vote__signin--panel": variant === "panel",
          })}
          onClick={() => setIsSignInModalOpen(true)}
          disabled={isClosed}
        >
          {variant === "panel" ? "Sign in to allocate points" : <span className="c-point-vote__score">{displayScore}</span>}
        </button>
      </>
    )
  }

  if (variant === "card") {
    return (
      <div className="c-point-vote c-point-vote--card">
        <button
          type="button"
          className="c-point-vote__step"
          aria-label="Remove one point"
          onClick={() => step(-1)}
          disabled={busy || isClosed || myPoints <= 0}
        >
          −
        </button>
        <button
          type="button"
          className={classSet({
            "c-point-vote__score-button": true,
            "c-point-vote__score-button--allocated": myPoints > 0,
          })}
          onClick={() => step(1)}
          disabled={busy || isClosed || remaining <= 0}
          title={myPoints > 0 ? `You allocated ${myPoints} point(s)` : "Allocate one point"}
        >
          <span className="c-point-vote__score">{displayScore}</span>
          {myPoints > 0 && (
            <span className="c-point-vote__my-points">
              <Icon sprite={IconCheck} className="c-point-vote__check" />
              {myPoints}
            </span>
          )}
        </button>
        <button type="button" className="c-point-vote__step" aria-label="Add one point" onClick={() => step(1)} disabled={busy || isClosed || remaining <= 0}>
          +
        </button>
      </div>
    )
  }

  const usedPct = budgetTotal > 0 && budget ? Math.min(100, Math.round((budget.used / budgetTotal) * 100)) : 0

  return (
    <>
      <SignInModal isOpen={isSignInModalOpen} onClose={() => setIsSignInModalOpen(false)} />
      <VStack spacing={4} className="c-point-vote c-point-vote--panel">
        <HStack align="center" spacing={2}>
          <span className="c-point-vote__total">{displayScore}</span>
          <span className="c-point-vote__total-label">points supported</span>
          {myPoints > 0 && (
            <span className="c-point-vote__allocated-badge">
              <Icon sprite={IconCheck} className="c-point-vote__check" />
              You allocated {myPoints} {myPoints === 1 ? "point" : "points"}
            </span>
          )}
        </HStack>

        <div className="c-point-vote__editor">
          <div className="c-point-vote__stepper">
            <button
              type="button"
              className="c-point-vote__step c-point-vote__step--large"
              aria-label="Remove one point"
              onClick={() => step(-1)}
              disabled={busy || isClosed || myPoints <= 0}
            >
              −
            </button>
            <div className="c-point-vote__my-allocation" aria-live="polite">
              <span className="c-point-vote__my-allocation-value">{loading && budget === null ? "…" : myPoints}</span>
              <span className="c-point-vote__my-allocation-label">your points on this idea</span>
            </div>
            <button
              type="button"
              className="c-point-vote__step c-point-vote__step--large"
              aria-label="Add one point"
              onClick={() => step(1)}
              disabled={busy || isClosed || remaining <= 0}
            >
              +
            </button>
          </div>

          <div className="c-point-vote__budget">
            <div className="c-point-vote__budget-bar" role="progressbar" aria-valuenow={budget?.used ?? 0} aria-valuemin={0} aria-valuemax={budgetTotal}>
              <div className="c-point-vote__budget-fill" style={{ width: `${usedPct}%` }} />
            </div>
            <div className="c-point-vote__budget-text">
              {budget ? (
                <>
                  <strong>{remaining}</strong> of {budgetTotal} points remaining
                  {budget.used > 0 && <> · {budget.used} allocated across ideas</>}
                </>
              ) : (
                "Loading your point budget…"
              )}
            </div>
          </div>
        </div>

        {isClosed && <p className="text-muted c-point-vote__closed-note">This idea is closed, so its point allocation can no longer be changed.</p>}
      </VStack>
    </>
  )
}

export default PointVoteControl
