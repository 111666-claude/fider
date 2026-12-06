import { http, Result, querystring } from "@fider/services"
import { Post, Vote, ImageUpload, UserNames, Comment } from "@fider/models"

export const getAllPosts = async (): Promise<Result<Post[]>> => {
  return await http.get<Post[]>("/api/v1/posts")
}

export const getPost = async (postNumber: number): Promise<Result<Post>> => {
  return await http.get<Post>(`/api/v1/posts/${postNumber}`)
}

export const getComments = async (postNumber: number): Promise<Result<Comment[]>> => {
  return await http.get<Comment[]>(`/api/v1/posts/${postNumber}/comments`)
}

export interface SearchPostsParams {
  query?: string
  view?: string
  limit?: number
  tags?: string[]
  myVotes?: boolean
  noTags?: boolean
  myPosts?: boolean
  statuses?: string[]
  moderation?: string
}

export const searchPosts = async (params: SearchPostsParams): Promise<Result<Post[]>> => {
  let qsParams = querystring.stringify({
    tags: params.tags,
    statuses: params.statuses,
    query: params.query,
    view: params.view,
    limit: params.limit,
    moderation: params.moderation,
  })
  if (params.myVotes) {
    qsParams += `&myvotes=true`
  }
  if (params.noTags) {
    qsParams += `&notags=true`
  }
  if (params.myPosts) {
    qsParams += `&myposts=true`
  }
  return await http.get<Post[]>(`/api/v1/posts${qsParams}`)
}

export const findSimilarPosts = async (query: string): Promise<Result<Post[]>> => {
  const params = querystring.stringify({ query: query })
  return await http.get<Post[]>(`/api/v1/similarposts${params}`)
}

export const deletePost = async (postNumber: number, text: string): Promise<Result> => {
  return http
    .delete(`/api/v1/posts/${postNumber}`, {
      text,
    })
    .then(http.event("post", "delete"))
}

export const addVote = async (postNumber: number): Promise<Result> => {
  return http.post(`/api/v1/posts/${postNumber}/votes`).then(http.event("post", "vote"))
}

export const removeVote = async (postNumber: number): Promise<Result> => {
  return http.delete(`/api/v1/posts/${postNumber}/votes`).then(http.event("post", "unvote"))
}

export const toggleVote = async (postNumber: number): Promise<Result<{ voted: boolean }>> => {
  return http.post<{ voted: boolean }>(`/api/v1/posts/${postNumber}/votes/toggle`).then(http.event("post", "toggle-vote"))
}

export const subscribe = async (postNumber: number): Promise<Result> => {
  return http.post(`/api/v1/posts/${postNumber}/subscription`).then(http.event("post", "subscribe"))
}

export const unsubscribe = async (postNumber: number): Promise<Result> => {
  return http.delete(`/api/v1/posts/${postNumber}/subscription`).then(http.event("post", "unsubscribe"))
}

export const listVotes = async (postNumber: number): Promise<Result<Vote[]>> => {
  return http.get<Vote[]>(`/api/v1/posts/${postNumber}/votes`)
}

export const getTaggableUsers = async (userFilter: string): Promise<Result<UserNames[]>> => {
  return http.get<UserNames[]>(`/api/v1/taggable-users${querystring.stringify({ query: userFilter })}`)
}

export const createComment = async (postNumber: number, content: string, attachments: ImageUpload[], parentId?: number): Promise<Result<{ id: number }>> => {
  return http.post<{ id: number }>(`/api/v1/posts/${postNumber}/comments`, { content, attachments, parentId }).then(http.event("comment", "create"))
}

export const updateComment = async (postNumber: number, commentID: number, content: string, attachments: ImageUpload[]): Promise<Result> => {
  return http.put(`/api/v1/posts/${postNumber}/comments/${commentID}`, { content, attachments }).then(http.event("comment", "update"))
}

export const deleteComment = async (postNumber: number, commentID: number): Promise<Result> => {
  return http.delete(`/api/v1/posts/${postNumber}/comments/${commentID}`).then(http.event("comment", "delete"))
}
interface ToggleReactionResponse {
  added: boolean
}

export const toggleCommentReaction = async (postNumber: number, commentID: number, emoji: string): Promise<Result<ToggleReactionResponse>> => {
  return http.post<ToggleReactionResponse>(`/api/v1/posts/${postNumber}/comments/${commentID}/reactions/${emoji}`)
}

interface SetResponseInput {
  status: string
  text: string
  originalNumber: number
}

export const respond = async (postNumber: number, input: SetResponseInput): Promise<Result> => {
  return http
    .put(`/api/v1/posts/${postNumber}/status`, {
      status: input.status,
      text: input.text,
      originalNumber: input.originalNumber,
    })
    .then(http.event("post", "respond"))
}

interface CreatePostResponse {
  id: number
  number: number
  title: string
  slug: string
  isApproved: boolean
}

export const createPost = async (title: string, description: string, attachments: ImageUpload[], tags: string[]): Promise<Result<CreatePostResponse>> => {
  return http.post<CreatePostResponse>(`/api/v1/posts`, { title, description, attachments, tags }).then(http.event("post", "create"))
}

export const updatePost = async (postNumber: number, title: string, description: string, attachments: ImageUpload[]): Promise<Result> => {
  return http.put(`/api/v1/posts/${postNumber}`, { title, description, attachments }).then(http.event("post", "update"))
}

export type ModerationItemType = "post" | "comment"

export interface ModerationClaim {
  claimId: number
  type: ModerationItemType
  id: number
  claimantUserId: number
  claimantName?: string
  /** Opaque capability token; only present for the current claimant. */
  token?: string
  status: "active" | "released" | "completed"
  decision?: "approved" | "declined"
  claimedAt: string
  expiresAt: string
}

export interface ModerationClaimResponse {
  outcome: "claimed" | "renewed" | "taken_over"
  claim: ModerationClaim
}

export interface ModerationDecisionResponse {
  duplicated?: boolean
  decision?: "approved" | "declined"
  released?: boolean
}

/**
 * Claim (or renew / take over after expiry) the lease on a pending item.
 * The returned claim.token must be presented with the approve/decline request.
 */
export const claimModerationItem = async (type: ModerationItemType, id: number, leaseSeconds = 120): Promise<Result<ModerationClaimResponse>> => {
  return http.post<ModerationClaimResponse>("/api/v1/admin/moderation/claims", { type, id, leaseSeconds })
}

/** Release the caller's current lease on an item. */
export const releaseModerationClaim = async (type: ModerationItemType, id: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http.post<ModerationDecisionResponse>(`/api/v1/admin/moderation/claims/${type}/${id}/release`, { claimToken })
}

/**
 * Claims the item and runs the decision with the lease token. Any lease
 * conflict (held by another moderator, expired, etc.) is returned as a failed
 * Result whose body carries the API error code and current claim.
 */
export const runClaimedModerationDecision = async <T = ModerationDecisionResponse>(
  type: ModerationItemType,
  id: number,
  decide: (claimToken: string) => Promise<Result<T>>
): Promise<Result<T>> => {
  const claimResult = await claimModerationItem(type, id)
  if (!claimResult.ok || !claimResult.data?.claim?.token) {
    return { ok: false, data: claimResult.data as unknown as T, error: claimResult.error }
  }
  return decide(claimResult.data.claim.token)
}

export const approvePost = async (postID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http.post<ModerationDecisionResponse>(`/api/v1/admin/moderation/posts/${postID}/approve`, { claimToken }).then(http.event("post", "approve"))
}

export const declinePost = async (postID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http.post<ModerationDecisionResponse>(`/api/v1/admin/moderation/posts/${postID}/decline`, { claimToken }).then(http.event("post", "decline"))
}

export const approveComment = async (commentID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http.post<ModerationDecisionResponse>(`/api/v1/admin/moderation/comments/${commentID}/approve`, { claimToken }).then(http.event("comment", "approve"))
}

export const declineComment = async (commentID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http.post<ModerationDecisionResponse>(`/api/v1/admin/moderation/comments/${commentID}/decline`, { claimToken }).then(http.event("comment", "decline"))
}

export const approvePostAndVerify = async (postID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http
    .post<ModerationDecisionResponse>(`/api/v1/admin/moderation/posts/${postID}/approve-and-verify`, { claimToken })
    .then(http.event("post", "approve-and-verify"))
}

export const declinePostAndBlock = async (postID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http
    .post<ModerationDecisionResponse>(`/api/v1/admin/moderation/posts/${postID}/decline-and-block`, { claimToken })
    .then(http.event("post", "decline-and-block"))
}

export const approveCommentAndVerify = async (commentID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http
    .post<ModerationDecisionResponse>(`/api/v1/admin/moderation/comments/${commentID}/approve-and-verify`, { claimToken })
    .then(http.event("comment", "approve-and-verify"))
}

export const declineCommentAndBlock = async (commentID: number, claimToken?: string): Promise<Result<ModerationDecisionResponse>> => {
  return http
    .post<ModerationDecisionResponse>(`/api/v1/admin/moderation/comments/${commentID}/decline-and-block`, { claimToken })
    .then(http.event("comment", "decline-and-block"))
}
