import { http, Result } from "@fider/services/http"
import { UserSettings, UserAvatarType, ImageUpload, Tag } from "@fider/models"

interface UpdateUserSettings {
  name: string
  avatar?: ImageUpload
  avatarType: UserAvatarType
  settings: UserSettings
}

// getModerationScope returns the tags bounding a collaborator's moderation
// scope. An empty list means the collaborator moderates the whole tenant.
export const getModerationScope = async (userID: number): Promise<Result<{ tags: Tag[] }>> => {
  return await http.get<{ tags: Tag[] }>(`/api/v1/users/${userID}/moderation-scope`)
}

// setModerationScope replaces a collaborator's moderation scope. Pass an empty
// tagSlugs array to restore tenant-wide moderation.
export const setModerationScope = async (userID: number, tagSlugs: string[]): Promise<Result> => {
  return await http.put(`/api/v1/users/${userID}/moderation-scope`, { tagSlugs })
}

export const updateUserSettings = async (request: UpdateUserSettings): Promise<Result> => {
  return await http.post("/_api/user/settings", request)
}

export const changeUserEmail = async (email: string): Promise<Result> => {
  return await http.post("/_api/user/change-email", {
    email,
  })
}

export const deleteCurrentAccount = async (): Promise<Result> => {
  return await http.delete("/_api/user")
}

export const regenerateAPIKey = async (): Promise<Result<{ apiKey: string }>> => {
  return await http.post<{ apiKey: string }>("/_api/user/regenerate-apikey")
}
