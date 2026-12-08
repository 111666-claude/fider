export type CustomFieldType = "text" | "number" | "version" | "boolean"

export interface CustomField {
  id: number
  key: string
  name: string
  type: CustomFieldType
  required: boolean
  adminOnly: boolean
  isActive: boolean
  sortOrder: number
  revision: number
  tagIds?: number[]
  tags: string[]
  createdAt?: string
  updatedAt?: string
}

export interface CustomFieldValue {
  fieldId: number
  key: string
  name: string
  type: CustomFieldType
  required: boolean
  adminOnly: boolean
  isActive: boolean
  revision?: number
  value: string
  updatedAt?: string
}

export interface CustomFieldAffectedPost {
  postId: number
  number: number
  title: string
  slug: string
  value: string
  authorName: string
  createdAt: string
  updatedAt: string
}

export interface CustomFieldAffectedPosts {
  fieldId: number
  total: number
  posts: CustomFieldAffectedPost[]
}

export interface CustomFieldInput {
  key?: string
  name: string
  type: CustomFieldType
  required: boolean
  adminOnly: boolean
  sortOrder: number
  tags: string[]
  revision?: number
}

// Post payload accepts either an object map keyed by field key or an array of
// {key|fieldId, value} entries; the server normalizes both.
export type CustomFieldsPayload = Record<string, string | number | boolean> | Array<{ key?: string; fieldId?: number; value: string }>
