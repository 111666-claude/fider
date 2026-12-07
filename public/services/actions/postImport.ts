import { http, Result } from "@fider/services/http"

export type ConflictStrategy = "skip" | "fail"

export interface RowError {
  line: number
  field: string
  message: string
}

export interface ConflictInfo {
  number: number
  title: string
}

export interface PlannedPost {
  line: number
  title: string
  description: string
  authorName: string
  status: string
  tags: string[]
  conflict?: ConflictInfo
}

export interface ImportPreview {
  errors: RowError[]
  planned: PlannedPost[]
  skipped: PlannedPost[]
  unknownTags: string[]
  unknownAuthors: string[]
  totalRows: number
}

export interface ImportPreviewResponse {
  batchKey: string
  fileHash: string
  onConflict: ConflictStrategy
  preview: ImportPreview
}

export interface ImportedPost {
  number: number
  title: string
  line: number
}

export interface ImportConfirmResponse {
  created: ImportedPost[]
  skipped: ImportedPost[]
  alreadyDone: boolean
}

export interface ImportFilePayload {
  content: string
  onConflict: ConflictStrategy
  batchKey?: string
}

export const previewPostsImport = async (payload: ImportFilePayload): Promise<Result<ImportPreviewResponse>> => {
  return http.post<ImportPreviewResponse>(`/_api/admin/import/posts/preview`, payload).then(http.event("post", "import-preview"))
}

export const confirmPostsImport = async (payload: ImportFilePayload): Promise<Result<ImportConfirmResponse>> => {
  return http.post<ImportConfirmResponse>(`/_api/admin/import/posts/confirm`, payload).then(http.event("post", "import-confirm"))
}
