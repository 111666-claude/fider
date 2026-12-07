import "./Roadmap.page.scss"
import IconArrowLeft from "@fider/assets/images/heroicons-arrowleft.svg"
import IconCheckCircle from "@fider/assets/images/heroicons-check-circle.svg"
import IconCog from "@fider/assets/images/heroicons-cog.svg"
import IconClock from "@fider/assets/images/heroicons-clock.svg"

import React, { useState, useCallback, useEffect } from "react"
import { Post, Tag, RoadmapStageCapacity, PostWaitlistEntry } from "@fider/models"
import { Button, Icon, Modal, ResponseLozenge, ShowTag, Moment } from "@fider/components"
import { VStack, HStack } from "@fider/components/layout"
import { useFider, usePostOverlay } from "@fider/hooks"
import { actions, notify } from "@fider/services"
import { PostDetails } from "@fider/components/PostDetails"
import { Trans, Plural } from "@lingui/react/macro"

interface RoadmapPageProps {
  plannedPosts?: Post[]
  startedPosts?: Post[]
  completedPosts?: Post[]
  tags?: Tag[]
  stageCapacities?: RoadmapStageCapacity[]
  plannedWaitlist?: PostWaitlistEntry[]
}

interface RoadmapColumnProps {
  status: string
  posts: Post[]
  tags: Tag[]
  currentLimit: number
  onShowMore: () => void
  onPostClick?: (postNumber: number, slug: string) => void
  headerExtra?: React.ReactNode
  footer?: React.ReactNode
}

// Must match the Limit sent by the server-side RoadmapPage handler. The "Show
// more" link uses posts.length >= limit as its heuristic and needs both ends
// to agree on the initial cap.
const ROADMAP_DEFAULT_LIMIT = 10
const ROADMAP_LIMIT_STEP = 10

type RoadmapView = "planned" | "started" | "completed"

const RoadmapPost = (props: { post: Post; tags: Tag[]; status: string; onPostClick?: (postNumber: number, slug: string) => void }) => {
  const fider = useFider()
  const isModerationEnabled = fider.session.tenant.isModerationEnabled
  const isPending = isModerationEnabled && !props.post.isApproved
  const isCompleted = props.status === "completed"
  const votes = props.post.votesCount

  const handleClick = (e: React.MouseEvent<HTMLAnchorElement>) => {
    if (props.onPostClick) {
      e.preventDefault()
      props.onPostClick(props.post.number, props.post.slug)
    }
  }

  return (
    <a href={`/posts/${props.post.number}/${props.post.slug}`} className="c-roadmap-post-link" onClick={handleClick}>
      <VStack className="c-roadmap-post w-full" spacing={2}>
        <HStack spacing={2} align="start" className="w-full">
          <h3 className="c-roadmap-post__title text-break">{props.post.title}</h3>
          {isPending && (
            <span className="text-xs bg-yellow-100 text-yellow-800 px-2 py-1 rounded flex-shrink-0">
              <Trans id="post.pending">pending</Trans>
            </span>
          )}
        </HStack>
        {props.tags.length >= 1 && (
          <HStack spacing={0} className="gap-x-4 flex-wrap">
            {props.tags.map((tag) => (
              <ShowTag key={tag.id} tag={tag} />
            ))}
          </HStack>
        )}
        {isCompleted && props.post.response?.respondedAt ? (
          <HStack spacing={1} className="c-roadmap-post__completed flex-items-center">
            <Icon sprite={IconCheckCircle} className="h-4 w-4 text-green-600" />
            <Moment locale={fider.currentLocale} date={props.post.response.respondedAt} />
          </HStack>
        ) : (
          <span className="c-roadmap-post__votes">
            <span className="text-semibold">{votes}</span> <Plural id="label.votecount" value={votes} one="Vote" other="Votes" />
          </span>
        )}
      </VStack>
    </a>
  )
}

// RoadmapWaitlist renders the stable FIFO queue of feedback waiting for a free
// slot in a capped stage.
const RoadmapWaitlist = (props: { entries: PostWaitlistEntry[]; onPostClick?: (postNumber: number, slug: string) => void }) => {
  const fider = useFider()

  const handleClick = (entry: PostWaitlistEntry) => (e: React.MouseEvent<HTMLAnchorElement>) => {
    if (entry.post && props.onPostClick) {
      e.preventDefault()
      props.onPostClick(entry.post.number, entry.post.slug)
    }
  }

  return (
    <div className="c-roadmap-waitlist" data-testid="roadmap-waitlist">
      <div className="c-roadmap-waitlist__header">
        <Icon sprite={IconClock} className="c-roadmap-waitlist__icon" />
        <span className="c-roadmap-waitlist__title">
          <Trans id="roadmap.waitlist.title">Waitlist</Trans>
        </span>
        <span className="c-roadmap-waitlist__count">{props.entries.length}</span>
      </div>
      <div className="c-roadmap-waitlist__body">
        {props.entries.map((entry) => (
          <a
            key={entry.id}
            className="c-roadmap-waitlist__item"
            href={entry.post ? `/posts/${entry.post.number}/${entry.post.slug}` : "#"}
            onClick={handleClick(entry)}
          >
            <span className="c-roadmap-waitlist__position">#{entry.position}</span>
            <span className="c-roadmap-waitlist__name text-break">{entry.post?.title ?? `Post #${entry.postId}`}</span>
            <Moment className="c-roadmap-waitlist__time" locale={fider.currentLocale} date={entry.enqueuedAt} />
          </a>
        ))}
      </div>
      <p className="c-roadmap-waitlist__hint">
        <Trans id="roadmap.waitlist.hint">The first request is promoted automatically when a slot opens.</Trans>
      </p>
    </div>
  )
}

// CapacityBadge shows occupied/capacity for a capped stage and flags it full.
const CapacityBadge = (props: { capacity: RoadmapStageCapacity }) => {
  const limit = props.capacity.capacity ?? 0
  const occupied = props.capacity.occupied ?? 0
  const isFull = occupied >= limit
  return (
    <span className={`c-roadmap-capacity${isFull ? " c-roadmap-capacity--full" : ""}`} data-testid="roadmap-capacity-badge">
      <Trans id="roadmap.capacity.usage">
        {occupied}/{limit} slots
      </Trans>
    </span>
  )
}

// CapacityModal lets an administrator set, change or remove the optional
// capacity of the planned stage. An empty value means unlimited.
const CapacityModal = (props: { isOpen: boolean; current?: RoadmapStageCapacity; onClose: () => void; onSaved: () => void }) => {
  const [value, setValue] = useState<string>("")
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (props.isOpen) {
      setValue(props.current?.capacity != null ? String(props.current.capacity) : "")
      setSaving(false)
    }
  }, [props.isOpen, props.current])

  const parseCapacity = (): number | null | "invalid" => {
    const trimmed = value.trim()
    if (trimmed === "") {
      return null
    }
    const parsed = Number(trimmed)
    if (!Number.isInteger(parsed) || parsed < 0) {
      return "invalid"
    }
    return parsed
  }

  const save = async (removeLimit: boolean) => {
    const capacity = removeLimit ? null : parseCapacity()
    if (capacity === "invalid") {
      notify.error(<Trans id="roadmap.capacity.invalid">Capacity must be zero or a positive whole number.</Trans>)
      return
    }

    setSaving(true)
    const result = await actions.setRoadmapCapacity("planned", capacity)
    setSaving(false)

    if (result.ok) {
      notify.success(
        capacity == null ? (
          <Trans id="roadmap.capacity.removed">Capacity removed; the stage is unlimited again.</Trans>
        ) : (
          <Trans id="roadmap.capacity.saved">Roadmap capacity set to {capacity}.</Trans>
        )
      )
      props.onSaved()
      props.onClose()
    } else {
      const message = result.error?.errors?.[0]?.message
      notify.error(message || <Trans id="roadmap.capacity.saveerror">Could not save the roadmap capacity.</Trans>)
    }
  }

  return (
    <Modal.Window isOpen={props.isOpen} onClose={props.onClose} size="small">
      <Modal.Header>
        <h2 className="text-display text-lg">
          <Trans id="roadmap.capacity.modal.title">Quarter-plan capacity</Trans>
        </h2>
      </Modal.Header>
      <Modal.Content>
        <VStack spacing={4}>
          <p className="text-muted text-sm">
            <Trans id="roadmap.capacity.modal.description">
              Limit how many feedback posts can be committed to the planned stage. When the limit is reached, new requests join a time-ordered waitlist; moving
              a post out automatically promotes the first waiting post.
            </Trans>
          </p>
          <div className="c-form-field">
            <label htmlFor="roadmap-capacity-input">
              <Trans id="roadmap.capacity.label">Maximum planned posts (leave empty for unlimited)</Trans>
            </label>
            <input
              id="roadmap-capacity-input"
              name="roadmap-capacity"
              className="c-input"
              type="text"
              inputMode="numeric"
              value={value}
              onChange={(e) => setValue(e.currentTarget.value)}
              placeholder={props.current?.capacity != null ? String(props.current.capacity) : "Unlimited"}
              disabled={saving}
              autoFocus
            />
          </div>
        </VStack>
      </Modal.Content>
      <Modal.Footer>
        <HStack spacing={2} className="w-full" align="center">
          {props.current?.capacity != null && (
            <Button variant="tertiary" disabled={saving} onClick={() => save(true)}>
              <Trans id="roadmap.capacity.remove">Remove limit</Trans>
            </Button>
          )}
          <span className="flex-1" />
          <Button variant="secondary" onClick={props.onClose} disabled={saving}>
            <Trans id="action.cancel">Cancel</Trans>
          </Button>
          <Button variant="primary" onClick={() => save(false)} disabled={saving}>
            <Trans id="action.save">Save</Trans>
          </Button>
        </HStack>
      </Modal.Footer>
    </Modal.Window>
  )
}

const RoadmapColumn = (props: RoadmapColumnProps) => {
  // If we received at least as many posts as we asked for there may be more on
  // the server — same heuristic the Home feed uses (PostsContainer.getShowMoreLink).
  const hasMore = props.posts.length >= props.currentLimit

  return (
    <div className="c-roadmap-column">
      <div className="c-roadmap-column__header">
        <ResponseLozenge status={props.status} response={null} />
        {props.headerExtra && <div className="c-roadmap-column__header-extra">{props.headerExtra}</div>}
      </div>
      <div className="c-roadmap-column__body">
        {props.posts.map((post) => (
          <RoadmapPost
            key={post.id}
            post={post}
            tags={props.tags.filter((tag) => post.tags.indexOf(tag.slug) >= 0)}
            status={props.status}
            onPostClick={props.onPostClick}
          />
        ))}
        {hasMore && (
          <div className="my-4 text-center">
            <a
              href="#"
              className="text-primary-base text-medium hover:underline"
              onClick={(e) => {
                e.preventDefault()
                props.onShowMore()
              }}
            >
              <Trans id="roadmap.column.showmore">Show more</Trans>
            </a>
          </div>
        )}
        {props.footer}
      </div>
    </div>
  )
}

const RoadmapBoard = (props: RoadmapPageProps) => {
  const fider = useFider()
  const isAdministrator = fider.session.isAuthenticated && !!fider.session.user?.isAdministrator

  const [plannedPosts, setPlannedPosts] = useState<Post[]>(props.plannedPosts || [])
  const [startedPosts, setStartedPosts] = useState<Post[]>(props.startedPosts || [])
  const [completedPosts, setCompletedPosts] = useState<Post[]>(props.completedPosts || [])
  const [plannedLimit, setPlannedLimit] = useState(ROADMAP_DEFAULT_LIMIT)
  const [startedLimit, setStartedLimit] = useState(ROADMAP_DEFAULT_LIMIT)
  const [completedLimit, setCompletedLimit] = useState(ROADMAP_DEFAULT_LIMIT)
  const [capacities, setCapacities] = useState<RoadmapStageCapacity[]>(props.stageCapacities || [])
  const [plannedWaitlist, setPlannedWaitlist] = useState<PostWaitlistEntry[]>(props.plannedWaitlist || [])
  const [capacityModalOpen, setCapacityModalOpen] = useState(false)
  const tags = props.tags || []

  const plannedCapacity = capacities.find((c) => c.status === "planned")

  const refreshRoadmap = useCallback(async () => {
    const [capsResult, waitlistResult] = await Promise.all([actions.getRoadmapCapacities(), actions.getRoadmapWaitlist("planned")])
    if (capsResult.ok) {
      setCapacities(capsResult.data)
    }
    if (waitlistResult.ok) {
      setPlannedWaitlist(waitlistResult.data.waitlist || [])
    }
  }, [])

  const reloadPosts = useCallback(async () => {
    const [planned, started, completed] = await Promise.all([
      actions.searchPosts({ view: "planned", limit: plannedLimit }),
      actions.searchPosts({ view: "started", limit: startedLimit }),
      actions.searchPosts({ view: "completed", limit: completedLimit }),
    ])
    if (planned.ok) setPlannedPosts(planned.data)
    if (started.ok) setStartedPosts(started.data)
    if (completed.ok) setCompletedPosts(completed.data)
  }, [plannedLimit, startedLimit, completedLimit])

  const showMore = async (view: RoadmapView) => {
    const currentLimit = view === "planned" ? plannedLimit : view === "started" ? startedLimit : completedLimit
    const nextLimit = currentLimit + ROADMAP_LIMIT_STEP
    const result = await actions.searchPosts({ view, limit: nextLimit })
    if (!result.ok) return
    if (view === "planned") {
      setPlannedLimit(nextLimit)
      setPlannedPosts(result.data)
    } else if (view === "started") {
      setStartedLimit(nextLimit)
      setStartedPosts(result.data)
    } else {
      setCompletedLimit(nextLimit)
      setCompletedPosts(result.data)
    }
  }

  const { selectedPostId, handlePostClick, handleCloseOverlay, setIsPostDirty } = usePostOverlay({
    basePath: "/roadmap",
    onPostClosed: () => {
      reloadPosts()
      refreshRoadmap()
    },
  })

  const hasNoActivePosts = plannedPosts.length === 0 && startedPosts.length === 0 && plannedWaitlist.length === 0

  if (hasNoActivePosts && selectedPostId === null) {
    return <RoadmapBlankState />
  }

  const plannedHeaderExtra = (
    <HStack spacing={2} align="center" className="c-roadmap-column__header-extra-group">
      {plannedCapacity && plannedCapacity.capacity != null && <CapacityBadge capacity={plannedCapacity} />}
      {isAdministrator && (
        <button
          type="button"
          className="c-roadmap-capacity__config"
          data-testid="roadmap-capacity-config"
          onClick={() => setCapacityModalOpen(true)}
          title="Configure stage capacity"
          aria-label="Configure stage capacity"
        >
          <Icon sprite={IconCog} className="h-4 w-4" />
        </button>
      )}
    </HStack>
  )

  return (
    <div id="p-roadmap" className="page container">
      <div style={selectedPostId !== null ? { display: "none" } : undefined}>
        <VStack spacing={4}>
          <div className="c-roadmap-board">
            <RoadmapColumn
              status="planned"
              posts={plannedPosts}
              tags={tags}
              currentLimit={plannedLimit}
              onShowMore={() => showMore("planned")}
              onPostClick={handlePostClick}
              headerExtra={plannedHeaderExtra}
              footer={plannedWaitlist.length > 0 ? <RoadmapWaitlist entries={plannedWaitlist} onPostClick={handlePostClick} /> : undefined}
            />
            <RoadmapColumn
              status="started"
              posts={startedPosts}
              tags={tags}
              currentLimit={startedLimit}
              onShowMore={() => showMore("started")}
              onPostClick={handlePostClick}
            />
            <RoadmapColumn
              status="completed"
              posts={completedPosts}
              tags={tags}
              currentLimit={completedLimit}
              onShowMore={() => showMore("completed")}
              onPostClick={handlePostClick}
            />
          </div>
        </VStack>
      </div>
      {selectedPostId !== null && (
        <div>
          <Button onClick={handleCloseOverlay} variant="link">
            <HStack spacing={2}>
              <Icon sprite={IconArrowLeft} />
              <span className="text-body clickable text-blue-600 hover">
                <Trans id="postdetails.backtoroadmap">Back to roadmap</Trans>
              </span>
            </HStack>
          </Button>
          <PostDetails
            postNumber={selectedPostId}
            onDataChanged={() => setIsPostDirty(true)}
            onPostRemoved={() => {
              setIsPostDirty(true)
              handleCloseOverlay()
            }}
          />
        </div>
      )}
      <CapacityModal
        isOpen={capacityModalOpen}
        current={plannedCapacity}
        onClose={() => setCapacityModalOpen(false)}
        onSaved={() => {
          refreshRoadmap()
          reloadPosts()
        }}
      />
    </div>
  )
}

const SkeletonCard = () => (
  <div className="c-roadmap-upsell__card">
    <div className="c-roadmap-upsell__bar c-roadmap-upsell__bar--lg" />
    <div className="c-roadmap-upsell__bar c-roadmap-upsell__bar--sm" />
    <div className="c-roadmap-upsell__bar c-roadmap-upsell__bar--md" />
    <div className="c-roadmap-upsell__bar c-roadmap-upsell__bar--md" />
  </div>
)

const SkeletonColumn = ({ status }: { status: string }) => (
  <div className="c-roadmap-column">
    <div className="c-roadmap-column__header">
      <ResponseLozenge status={status} response={null} />
    </div>
    <div className="c-roadmap-column__body">
      <SkeletonCard />
      <SkeletonCard />
    </div>
  </div>
)

const RoadmapSkeletonBackdrop = () => (
  <div className="c-roadmap-upsell__skeleton" aria-hidden="true">
    <div className="c-roadmap-board">
      <SkeletonColumn status="planned" />
      <SkeletonColumn status="started" />
      <SkeletonColumn status="completed" />
    </div>
  </div>
)

const RoadmapUpsell = () => {
  const fider = useFider()
  const isAdmin = fider.session.isAuthenticated && fider.session.user.isAdministrator
  const showBillingCta = isAdmin && fider.settings.isBillingEnabled

  return (
    <div id="p-roadmap-upsell" className="page container">
      <RoadmapSkeletonBackdrop />
      <VStack spacing={4} className="c-roadmap-upsell flex-items-center text-center">
        <h1 className="c-roadmap-upsell__title text-display">
          <Trans id="roadmap.upsell.title">See what&apos;s happening in the Roadmap view</Trans>
        </h1>
        <p className="c-roadmap-upsell__subtitle text-muted">
          <Trans id="roadmap.upsell.description">Upgrade to Pro to unlock your Roadmap</Trans>
        </p>
        {showBillingCta && (
          <a href="/admin/billing">
            <Button variant="primary" size="large">
              <Trans id="roadmap.upsell.billing">Upgrade to PRO</Trans>
            </Button>
          </a>
        )}
      </VStack>
    </div>
  )
}

const RoadmapBlankState = () => (
  <div id="p-roadmap-blank" className="page container">
    <RoadmapSkeletonBackdrop />
    <VStack spacing={4} className="c-roadmap-upsell flex-items-center text-center">
      <h1 className="c-roadmap-upsell__title text-display">
        <Trans id="roadmap.blank.title">Your roadmap is waiting for its first update</Trans>
      </h1>
      <p className="c-roadmap-upsell__subtitle text-muted">
        <Trans id="roadmap.blank.description">Mark posts as planned or in progress and they&apos;ll show up here on the roadmap.</Trans>
      </p>
    </VStack>
  </div>
)

const RoadmapPage = (props: RoadmapPageProps) => {
  const fider = useFider()
  const hasRoadmap = fider.isSingleHostMode() || fider.session.tenant.isPro

  return hasRoadmap ? <RoadmapBoard {...props} /> : <RoadmapUpsell />
}

export default RoadmapPage
