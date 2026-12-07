import { Post } from "./post"

// RoadmapStageCapacity is the optional commitment limit of a single roadmap
// stage (post status). capacity === null means the stage is unlimited.
export interface RoadmapStageCapacity {
  id: number
  tenantId: number
  status: string
  capacity: number | null
  createdAt: string
  updatedAt: string
  occupied?: number
  waiting?: number
}

// PostWaitlistEntry is a feedback post waiting for a free slot in a capped stage.
// Entries are ordered by enqueuedAt then id (stable FIFO).
export interface PostWaitlistEntry {
  id: number
  tenantId: number
  postId: number
  stage: string
  enqueuedAt: string
  promotedAt?: string | null
  position: number
  post?: Post | null
}

export interface RoadmapWaitlistResponse {
  status: string
  waitlist: PostWaitlistEntry[]
}

// Outcome of the capacity-aware PUT /api/v1/posts/:number/status transition.
export interface SetPostStatusOutcome {
  admitted: boolean
  waitlisted: boolean
  waitlistPosition: number
  promoted: boolean
  promotedPostId: number
}
