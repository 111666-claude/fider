import "./ContentModeration.page.scss"

import React, { useState, useEffect, useCallback, useRef } from "react"
import { Button, Avatar, Loader, Icon, Markdown } from "@fider/components/common"
import { HStack, VStack } from "@fider/components/layout"
import { actions, chopString, http, notify, Result } from "@fider/services"
import { ModerationClaim, ModerationDecisionResponse, ModerationItemType } from "@fider/services/actions/post"
import { User, UserStatus } from "@fider/models"
import { useFider } from "@fider/hooks"
import { Trans } from "@lingui/react/macro"
import IconCheck from "@fider/assets/images/heroicons-check.svg"
import IconX from "@fider/assets/images/heroicons-x.svg"
import IconShieldCheck from "@fider/assets/images/heroicons-shieldcheck.svg"
import IconBan from "@fider/assets/images/heroicons-x-circle.svg"
import IconLockClosed from "@fider/assets/images/heroicons-lock-closed.svg"
import IconUnlock from "@fider/assets/images/heroicons-lock-open.svg"
import { Moment } from "@fider/components/common"

interface ModerationItem {
  type: "post" | "comment"
  id: number
  postId?: number
  postNumber?: number
  postSlug?: string
  title?: string
  content: string
  user: User
  createdAt: string
  postTitle?: string
  claim?: ModerationClaim
}

interface ContentModerationPageState {
  items: ModerationItem[]
  loading: boolean
}

type ModerationActionKind =
  | "approve"
  | "decline"
  | "approve-and-verify"
  | "decline-and-block"
  | "approve-comment"
  | "decline-comment"
  | "approve-comment-and-verify"
  | "decline-comment-and-block"

const CLAIM_LEASE_SECONDS = 120
const POLL_INTERVAL_MS = 15000

const itemKey = (type: ModerationItemType, id: number) => `${type}:${id}`

// remainingSeconds returns the whole seconds left on a claim lease (never negative).
const remainingSeconds = (expiresAt: string, now: number): number => {
  const ms = new Date(expiresAt).getTime() - now
  return Math.max(0, Math.ceil(ms / 1000))
}

const formatLeaseRemaining = (seconds: number): string => {
  if (seconds >= 60) {
    const m = Math.floor(seconds / 60)
    const s = seconds % 60
    return s > 0 ? `${m}m ${s}s` : `${m}m`
  }
  return `${seconds}s`
}

// errorCode extracts the machine-readable claim error code from a failed Result body.
const errorCode = (result: { ok: boolean; data?: unknown }): string | undefined => {
  if (result.ok || !result.data || typeof result.data !== "object") {
    return undefined
  }
  const data = result.data as { error?: string }
  return typeof data.error === "string" ? data.error : undefined
}

const ContentModerationPage = () => {
  const [state, setState] = useState<ContentModerationPageState>({
    items: [],
    loading: true,
  })
  // claimTokens holds the opaque token returned by the claim endpoint for the
  // leases this browser session holds. Server-provided tokens for the current
  // user are also folded in after each fetch.
  const [claimTokens, setClaimTokens] = useState<Record<string, string>>({})
  const [busyKeys, setBusyKeys] = useState<Record<string, boolean>>({})
  const [now, setNow] = useState<number>(() => Date.now())
  const fider = useFider()
  const pollTimer = useRef<number | null>(null)

  const fetchItems = useCallback(
    async (silent = false) => {
      if (!silent) {
        setState((prev) => ({ ...prev, loading: true }))
      }
      const result = await http.get<{ items: ModerationItem[] }>("/_api/admin/moderation/items")
      if (result.ok) {
        const items = result.data.items
        setState({ items, loading: false })

        // Fold in tokens the server exposes for claims owned by this user
        // (e.g. after a page refresh within the lease window).
        setClaimTokens((prev) => {
          const next = { ...prev }
          const myId = fider.session.user.id
          for (const item of items) {
            const claim = item.claim
            if (claim && claim.claimantUserId === myId && claim.token) {
              next[itemKey(item.type, item.id)] = claim.token
            } else if (claim && claim.claimantUserId !== myId) {
              delete next[itemKey(item.type, item.id)]
            }
          }
          return next
        })
      } else {
        setState((prev) => ({ ...prev, loading: false }))
        notify.error(<Trans id="moderation.fetch.error">Failed to fetch moderation items</Trans>)
      }
    },
    [fider.session.user.id]
  )

  useEffect(() => {
    fetchItems()
    const ticker = window.setInterval(() => setNow(Date.now()), 1000)
    pollTimer.current = window.setInterval(() => fetchItems(true), POLL_INTERVAL_MS)
    const onVisible = () => {
      if (document.visibilityState === "visible") {
        fetchItems(true)
      }
    }
    document.addEventListener("visibilitychange", onVisible)
    return () => {
      window.clearInterval(ticker)
      if (pollTimer.current !== null) {
        window.clearInterval(pollTimer.current)
      }
      document.removeEventListener("visibilitychange", onVisible)
    }
  }, [fetchItems])

  const setBusy = (key: string, busy: boolean) => {
    setBusyKeys((prev) => ({ ...prev, [key]: busy }))
  }

  // claimItem explicitly claims (or renews) the lease for an item and stores
  // the token. Returns the token or null after showing an error.
  const claimItem = async (item: ModerationItem): Promise<string | null> => {
    const key = itemKey(item.type, item.id)
    setBusy(key, true)
    try {
      const result = await actions.claimModerationItem(item.type, item.id, CLAIM_LEASE_SECONDS)
      if (result.ok && result.data.claim?.token) {
        const token = result.data.claim.token
        setClaimTokens((prev) => ({ ...prev, [key]: token }))
        // Reflect the new claim immediately in the row without a full refetch.
        const claim = result.data.claim
        setState((prev) => ({
          ...prev,
          items: prev.items.map((it) => (itemKey(it.type, it.id) === key ? { ...it, claim } : it)),
        }))
        return token
      }

      const code = errorCode(result)
      if (code === "claim_held") {
        notify.error(
          <Trans id="moderation.claim.held" comment="Shown when another moderator holds the lease">
            Another moderator is currently reviewing this item. The list will refresh.
          </Trans>
        )
      } else {
        notify.error(<Trans id="moderation.claim.error">Could not claim this item. Please try again.</Trans>)
      }
      fetchItems(true)
      return null
    } finally {
      setBusy(key, false)
    }
  }

  const handleRelease = async (item: ModerationItem) => {
    const key = itemKey(item.type, item.id)
    const token = claimTokens[key]
    setBusy(key, true)
    const result = await actions.releaseModerationClaim(item.type, item.id, token)
    setBusy(key, false)
    if (result.ok) {
      setClaimTokens((prev) => {
        const next = { ...prev }
        delete next[key]
        return next
      })
      await fetchItems(true)
    } else {
      notify.error(<Trans id="moderation.release.error">Could not release the claim.</Trans>)
      fetchItems(true)
    }
  }

  // runItemAction performs the lease-guarded decision: claim first (the atomic
  // claim is the race gate), then submit with the token. Duplicate retries are
  // reported as success because the server already applied the decision once.
  const runItemAction = async (item: ModerationItem, kind: ModerationActionKind) => {
    const key = itemKey(item.type, item.id)
    if (busyKeys[key]) {
      return
    }

    const token = await claimItem(item)
    if (!token) {
      return
    }

    setBusy(key, true)
    let result: Result<ModerationDecisionResponse>
    switch (kind) {
      case "approve":
        result = item.type === "post" ? await actions.approvePost(item.id, token) : await actions.approveComment(item.id, token)
        break
      case "decline":
        result = item.type === "post" ? await actions.declinePost(item.id, token) : await actions.declineComment(item.id, token)
        break
      case "approve-and-verify":
        result = item.type === "post" ? await actions.approvePostAndVerify(item.id, token) : await actions.approveCommentAndVerify(item.id, token)
        break
      case "decline-and-block":
        result = item.type === "post" ? await actions.declinePostAndBlock(item.id, token) : await actions.declineCommentAndBlock(item.id, token)
        break
      default:
        setBusy(key, false)
        return
    }
    setBusy(key, false)

    if (result.ok) {
      const duplicated = result.data?.duplicated === true
      const isApprove = kind.startsWith("approve")
      if (duplicated) {
        notify.success(
          isApprove ? (
            <Trans id="moderation.action.already.approved">This item was already approved; no duplicate notification was sent.</Trans>
          ) : (
            <Trans id="moderation.action.already.declined">This item was already declined.</Trans>
          )
        )
      } else if (isApprove) {
        notify.success(
          item.type === "post" ? (
            <Trans id="moderation.post.published">Post published successfully</Trans>
          ) : (
            <Trans id="moderation.comment.published">Comment published successfully</Trans>
          )
        )
      } else {
        notify.success(
          item.type === "post" ? (
            <Trans id="moderation.post.deleted">Post deleted successfully</Trans>
          ) : (
            <Trans id="moderation.comment.deleted">Comment deleted successfully</Trans>
          )
        )
      }
      setClaimTokens((prev) => {
        const next = { ...prev }
        delete next[key]
        return next
      })
      setState((prev) => ({
        ...prev,
        items: prev.items.filter((it) => itemKey(it.type, it.id) !== key),
      }))
      return
    }

    const code = errorCode(result)
    if (code === "claim_held" || code === "claim_expired" || code === "invalid_claim_token" || code === "already_decided" || code === "item_not_pending") {
      notify.error(
        <Trans id="moderation.action.lease-lost">Your claim is no longer valid (another moderator may have taken over). Refreshing the queue.</Trans>
      )
      setClaimTokens((prev) => {
        const next = { ...prev }
        delete next[key]
        return next
      })
      fetchItems(true)
    } else {
      notify.error(<Trans id="moderation.action.failed">The moderation action failed. Please try again.</Trans>)
    }
  }

  const renderDivider = (title: string, count: number) => {
    return (
      <div className="c-moderation-page__divider">
        <div className="c-moderation-page__divider-title">
          {title} ({count})
        </div>
      </div>
    )
  }

  const handlePostClick = (link: string) => {
    window.location.href = link
  }

  const renderClaimBar = (item: ModerationItem) => {
    const key = itemKey(item.type, item.id)
    const claim = item.claim
    const myId = fider.session.user.id
    const isMine = !!claim && claim.claimantUserId === myId
    const isHeldByOther = !!claim && claim.claimantUserId !== myId && claim.status === "active"
    const busy = !!busyKeys[key]

    if (isHeldByOther && claim) {
      const seconds = remainingSeconds(claim.expiresAt, now)
      return (
        <div className="c-moderation-item__claim c-moderation-item__claim--held">
          <Icon sprite={IconLockClosed} width="16" height="16" />
          <span className="c-moderation-item__claim-text">
            <Trans id="moderation.claim.held-by">Claimed by {claim.claimantName || "another moderator"}</Trans>
            {seconds > 0 && <span className="c-moderation-item__claim-lease"> · {formatLeaseRemaining(seconds)}</span>}
          </span>
        </div>
      )
    }

    if (isMine && claim) {
      const seconds = remainingSeconds(claim.expiresAt, now)
      return (
        <div className="c-moderation-item__claim c-moderation-item__claim--mine">
          <Icon sprite={IconUnlock} width="16" height="16" />
          <span className="c-moderation-item__claim-text">
            <Trans id="moderation.claim.mine">You have the claim</Trans>
            {seconds > 0 && <span className="c-moderation-item__claim-lease"> · {formatLeaseRemaining(seconds)}</span>}
          </span>
          <Button size="small" variant="tertiary" disabled={busy} onClick={() => handleRelease(item)}>
            <Trans id="moderation.claim.release">Release</Trans>
          </Button>
        </div>
      )
    }

    return (
      <div className="c-moderation-item__claim c-moderation-item__claim--free">
        <Button size="small" variant="secondary" disabled={busy} onClick={() => claimItem(item)}>
          <Icon sprite={IconLockClosed} width="16" height="16" />
          <span>
            <Trans id="moderation.claim.take">Claim to review</Trans>
          </span>
        </Button>
      </div>
    )
  }

  const renderModerationItem = (item: ModerationItem) => {
    const title = item.type == "post" ? item.title : item.postTitle
    const link = item.type == "post" ? `/posts/${item.postNumber}/${item.postSlug}` : `/posts/${item.postNumber}/${item.postSlug}#comment-${item.id}`
    const blocked = item.user.status === UserStatus.Blocked && <span className="text-red-700">blocked</span>
    const key = itemKey(item.type, item.id)
    const busy = !!busyKeys[key]
    const claimedByOther = !!item.claim && item.claim.claimantUserId !== fider.session.user.id && item.claim.status === "active"

    return (
      <div key={key} className="c-moderation-item" onClick={() => handlePostClick(link)}>
        <div className="c-moderation-item__content">
          <div className="c-moderation-item__header">
            <HStack spacing={4} align="start">
              <Avatar user={item.user} size="large" />
              <VStack spacing={1} className="flex-grow c-moderation-item__user-info">
                <div className="text-semibold c-moderation-item__user-name">{item.user.name}</div>
                <div className="c-moderation-item__user-email">&lt;{item.user.email}&gt;</div>
                {blocked && <span className="text-red-700">{blocked}</span>}
              </VStack>
            </HStack>
            <div className="c-moderation-item__timestamp">
              <Moment date={item.createdAt} locale={fider.currentLocale} />
            </div>
          </div>

          <VStack spacing={2} className="c-moderation-item__body">
            {item.type === "post" && <h3 className="text-semibold m-0">{title}</h3>}
            <div className="text-body text-break">
              <Markdown text={chopString(item.content, 200)} style="plainText" />
            </div>
            {item.type === "comment" && <div className="text-muted text-break">{title}</div>}

            {renderClaimBar(item)}

            <div className="c-moderation-item__actions invisible" onClick={(e) => e.stopPropagation()}>
              <Button
                size="small"
                variant="secondary"
                disabled={busy || claimedByOther}
                onClick={() => runItemAction(item, item.type === "post" ? "approve" : "approve-comment")}
              >
                <Icon sprite={IconCheck} />
                <span>
                  <Trans id="action.publish">Publish</Trans>
                </span>
              </Button>
              <Button
                size="small"
                variant="secondary"
                disabled={busy || claimedByOther}
                onClick={() => runItemAction(item, item.type === "post" ? "decline" : "decline-comment")}
              >
                <Icon sprite={IconX} />
                <span>
                  <Trans id="action.delete">Delete</Trans>
                </span>
              </Button>
              {/* Trusting and blocking users is admin-only */}
              {fider.session.user.isAdministrator && (
                <>
                  <Button
                    size="small"
                    variant="secondary"
                    disabled={busy || claimedByOther}
                    onClick={() => runItemAction(item, item.type === "post" ? "approve-and-verify" : "approve-comment-and-verify")}
                  >
                    <Icon sprite={IconShieldCheck} />
                    <span>
                      <Trans id="action.publish.verify">Publish & Trust</Trans>
                    </span>
                  </Button>
                  <Button
                    size="small"
                    variant="secondary"
                    disabled={busy || claimedByOther}
                    onClick={() => runItemAction(item, item.type === "post" ? "decline-and-block" : "decline-comment-and-block")}
                  >
                    <Icon sprite={IconBan} />
                    <span>
                      <Trans id="action.delete.block">Delete & Block</Trans>
                    </span>
                  </Button>
                </>
              )}
              {claimedByOther && (
                <span className="c-moderation-item__actions-hint">
                  <Trans id="moderation.claim.disabled-hint">Waiting for the current claimant&apos;s lease to expire…</Trans>
                </span>
              )}
            </div>
          </VStack>
        </div>
      </div>
    )
  }

  const posts = state.items.filter((item) => item.type === "post")
  const comments = state.items.filter((item) => item.type === "comment")

  return (
    <>
      <div id="p-admin-moderation" className="page container">
        <VStack spacing={2}>
          <h1 className="text-display">
            <Trans id="moderation.title">Moderation Queue</Trans>
          </h1>
          <p className="text-body">
            <Trans id="moderation.subtitle">
              These ideas and comments are from people outside of your trusted users list, you decide if they get published.
            </Trans>
          </p>
          <p className="c-moderation-page__lease-hint text-muted">
            <Trans id="moderation.lease.explainer">
              Claim an item before reviewing it. Claims expire after {CLAIM_LEASE_SECONDS / 60} minutes; if a moderator walks away, another moderator can take
              over once the lease expires.
            </Trans>
          </p>
        </VStack>

        <div className="c-moderation-page">
          {state.loading ? (
            <Loader />
          ) : state.items.length === 0 ? (
            <div className="text-center p-8 rounded mt-4">
              <p>
                <Trans id="moderation.empty">All content has been moderated. You&apos;re all caught up!</Trans>
              </p>
            </div>
          ) : (
            <>
              {posts.length > 0 && (
                <>
                  {renderDivider("New ideas", posts.length)}
                  <div className="c-moderation-page__list">{posts.map(renderModerationItem)}</div>
                </>
              )}

              {comments.length > 0 && (
                <>
                  {renderDivider("New comments", comments.length)}
                  <div className="c-moderation-page__list">{comments.map(renderModerationItem)}</div>
                </>
              )}
            </>
          )}
        </div>
      </div>
    </>
  )
}

export default ContentModerationPage
