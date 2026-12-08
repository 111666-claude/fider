import { http, Result } from "@fider/services/http"
import { CustomField, CustomFieldAffectedPosts, CustomFieldInput } from "@fider/models"

// listCustomFields returns the full configuration for the current tenant,
// including inactive and admin-only fields. Administrator only.
export const listCustomFields = async (): Promise<Result<CustomField[]>> => {
  return await http.get<CustomField[]>(`/api/v1/admin/custom-fields`)
}

// listApplicableCustomFields returns the active fields usable by the post
// form. When tagSlugs is provided, only fields bound to any of those tags are
// returned; admin-only fields are stripped for non-staff viewers by the server.
export const listApplicableCustomFields = async (tagSlugs: string[] = []): Promise<Result<CustomField[]>> => {
  const qs = tagSlugs.length > 0 ? `?tags=${encodeURIComponent(tagSlugs.join(","))}` : ""
  return await http.get<CustomField[]>(`/api/v1/custom-fields${qs}`)
}

export const createCustomField = async (input: CustomFieldInput): Promise<Result<CustomField>> => {
  return await http.post<CustomField>(`/api/v1/admin/custom-fields`, input)
}

export const updateCustomField = async (id: number, input: CustomFieldInput): Promise<Result<CustomField>> => {
  return await http.put<CustomField>(`/api/v1/admin/custom-fields/${id}`, input)
}

export const deactivateCustomField = async (id: number): Promise<Result<CustomField>> => {
  return await http.delete<CustomField>(`/api/v1/admin/custom-fields/${id}`, {})
}

export const activateCustomField = async (id: number): Promise<Result<CustomField>> => {
  return await http.post<CustomField>(`/api/v1/admin/custom-fields/${id}/activate`, {})
}

export const listCustomFieldAffectedPosts = async (id: number): Promise<Result<CustomFieldAffectedPosts>> => {
  return await http.get<CustomFieldAffectedPosts>(`/api/v1/admin/custom-fields/${id}/affected-posts`)
}
