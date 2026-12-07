import React, { useRef, useState } from "react"
import { Button, Icon, Message } from "@fider/components"
import { http } from "@fider/services"
import IconUpload from "@fider/assets/images/heroicons-upload.svg"

interface Issue {
  level: "error" | "conflict"
  code: string
  message: string
}

interface AttachmentSummary {
  blobKey: string
  postId: number
  present: boolean
  size: number
  existsInTarget: boolean
}

interface EntitySummary {
  users: number
  tags: number
  posts: number
  postTags: number
  attachments: number
  blobs: number
}

interface UserConflict {
  backupUserId: number
  targetUserId: number
  email: string
  name: string
  reused: boolean
}

interface TagConflict {
  backupTagId: number
  targetTagId: number
  name: string
  slug: string
  attributeMismatch: boolean
}

interface PostConflict {
  backupPostId: number
  targetPostId: number
  number: number
  slug: string
  sameContent: boolean
}

interface Preview {
  sourceTenantId: number
  sourceTenantName: string
  summary: EntitySummary
  issues: Issue[]
  attachments: AttachmentSummary[]
  userConflicts: UserConflict[]
  tagConflicts: TagConflict[]
  postConflicts: PostConflict[]
}

interface RestoreResult {
  usersCreated: number
  usersReused: number
  tagsCreated: number
  tagsReused: number
  postsCreated: number
  postsSkipped: number
  postTagsCreated: number
  postTagsSkipped: number
  attachmentsCreated: number
  blobsCreated: number
  blobsSkipped: number
}

interface PreviewResponse {
  canRestore: boolean
  preview: Preview
}

interface RestoreResponse {
  result: RestoreResult
  preview: Preview
}

type Stage = "idle" | "previewing" | "ready" | "restoring" | "done"

const readFileAsBase64 = (file: File): Promise<string> =>
  new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const result = String(reader.result || "")
      const comma = result.indexOf(",")
      resolve(comma >= 0 ? result.slice(comma + 1) : result)
    }
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(file)
  })

export const RestoreBackupSection: React.FunctionComponent = () => {
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [stage, setStage] = useState<Stage>("idle")
  const [fileName, setFileName] = useState("")
  const [content, setContent] = useState("")
  const [preview, setPreview] = useState<Preview | null>(null)
  const [result, setResult] = useState<RestoreResult | null>(null)
  const [errorMessage, setErrorMessage] = useState("")

  const reset = () => {
    setStage("idle")
    setFileName("")
    setContent("")
    setPreview(null)
    setResult(null)
    setErrorMessage("")
    if (fileInputRef.current) {
      fileInputRef.current.value = ""
    }
  }

  const handleFileSelected = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files && event.target.files[0]
    if (!file) {
      return
    }

    setErrorMessage("")
    setResult(null)
    setPreview(null)
    setStage("previewing")
    setFileName(file.name)

    try {
      const encoded = await readFileAsBase64(file)
      setContent(encoded)
      const response = await http.post<PreviewResponse>("/_api/admin/restore/preview", { content: encoded })
      if (!response.ok) {
        setStage("idle")
        setErrorMessage("The backup could not be validated. Please make sure the file is a valid backup.zip.")
        return
      }
      setPreview(response.data.preview)
      setStage("ready")
    } catch (err) {
      setStage("idle")
      setErrorMessage(err instanceof Error ? err.message : "Failed to read the selected file.")
    }
  }

  const handleConfirm = async () => {
    if (!content) {
      return
    }
    setStage("restoring")
    setErrorMessage("")
    try {
      const response = await http.post<RestoreResponse>("/_api/admin/restore", { content })
      if (!response.ok) {
        setStage("ready")
        setErrorMessage("The restore was rejected because the backup still has unresolved conflicts.")
        return
      }
      setResult(response.data.result)
      setPreview(response.data.preview)
      setStage("done")
    } catch (err) {
      setStage("ready")
      setErrorMessage(err instanceof Error ? err.message : "The restore failed and was rolled back.")
    }
  }

  const errors = (preview?.issues || []).filter((issue) => issue.level === "error")
  const conflicts = (preview?.issues || []).filter((issue) => issue.level === "conflict")
  const missingAttachments = (preview?.attachments || []).filter((attachment) => !attachment.present)

  return (
    <div className="mt-8">
      <h2 className="text-display">Restore a backup</h2>
      <p className="text-muted">
        Upload a <code>backup.zip</code> exported from another Fider instance to preview what would be imported into this site. Nothing is written until you
        confirm. The restore is limited to this site: users, posts, tags and attachments are remapped to this tenant, while credentials and secrets are never
        imported.
      </p>

      <div className="flex gap-2">
        <label>
          <input
            ref={fileInputRef}
            type="file"
            accept=".zip,application/zip"
            className="hidden"
            onChange={handleFileSelected}
            disabled={stage === "previewing" || stage === "restoring"}
            id="restore-backup-input"
          />
          <Button
            variant="secondary"
            onClick={() => fileInputRef.current?.click()}
            disabled={stage === "previewing" || stage === "restoring"}
          >
            <Icon sprite={IconUpload} />
            <span>{stage === "previewing" ? "Validating…" : "Select backup.zip"}</span>
          </Button>
        </label>
        {stage !== "idle" && stage !== "previewing" && (
          <Button variant="tertiary" onClick={reset} disabled={stage === "restoring"}>
            <span>Cancel</span>
          </Button>
        )}
      </div>

      {fileName && stage !== "idle" && stage !== "previewing" && (
        <p className="text-muted text-sm mt-2">
          Selected file: <strong>{fileName}</strong>
        </p>
      )}

      {errorMessage && (
        <div className="mt-2">
          <Message type="error" showIcon={true}>
            {errorMessage}
          </Message>
        </div>
      )}

      {preview && (stage === "ready" || stage === "restoring" || stage === "done") && (
        <div className="mt-4 space-y-4">
          <div className="rounded-md border border-gray-200 p-4">
            <h3 className="text-category mb-2">Backup summary</h3>
            <ul className="text-sm text-muted grid grid-cols-2 gap-1">
              <li>Source tenant: {preview.sourceTenantName || "(unknown)"} (#{preview.sourceTenantId})</li>
              <li>Posts: {preview.summary.posts}</li>
              <li>Users: {preview.summary.users}</li>
              <li>Tags: {preview.summary.tags}</li>
              <li>Tag assignments: {preview.summary.postTags}</li>
              <li>Attachments: {preview.summary.attachments}</li>
              <li>Blob files: {preview.summary.blobs}</li>
            </ul>
          </div>

          {preview.userConflicts.length > 0 && (
            <div className="rounded-md border border-gray-200 p-4">
              <h3 className="text-category mb-2">Users already present ({preview.userConflicts.length})</h3>
              <p className="text-muted text-sm">
                Matching accounts are reused as-is. Their passwords, API keys and sign-in providers on this site are never overwritten.
              </p>
              <ul className="text-sm mt-2 list-disc list-inside">
                {preview.userConflicts.map((conflict) => (
                  <li key={conflict.backupUserId}>
                    {conflict.name || conflict.email} ({conflict.email})
                  </li>
                ))}
              </ul>
            </div>
          )}

          {preview.tagConflicts.length > 0 && (
            <div className="rounded-md border border-gray-200 p-4">
              <h3 className="text-category mb-2">Tag conflicts ({preview.tagConflicts.length})</h3>
              <ul className="text-sm mt-2 list-disc list-inside">
                {preview.tagConflicts.map((conflict) => (
                  <li key={conflict.backupTagId} className={conflict.attributeMismatch ? "text-red-600" : ""}>
                    {conflict.name}
                    {conflict.attributeMismatch ? " — existing tag has different color or visibility" : " — existing tag will be reused"}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {preview.postConflicts.length > 0 && (
            <div className="rounded-md border border-gray-200 p-4">
              <h3 className="text-category mb-2">Post conflicts ({preview.postConflicts.length})</h3>
              <ul className="text-sm mt-2 list-disc list-inside">
                {preview.postConflicts.map((conflict) => (
                  <li key={conflict.backupPostId} className={conflict.sameContent ? "" : "text-red-600"}>
                    #{conflict.number} {conflict.slug}
                    {conflict.sameContent ? " — already imported, will be skipped" : " — number is used by a different post"}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {missingAttachments.length > 0 && (
            <div className="rounded-md border border-gray-200 p-4">
              <h3 className="text-category mb-2">Missing attachment files ({missingAttachments.length})</h3>
              <ul className="text-sm mt-2 list-disc list-inside text-red-600">
                {missingAttachments.map((attachment) => (
                  <li key={attachment.blobKey}>{attachment.blobKey}</li>
                ))}
              </ul>
            </div>
          )}

          {conflicts.length > 0 && (
            <div className="rounded-md border border-gray-200 p-4">
              <h3 className="text-category mb-2">Reconcilable notices ({conflicts.length})</h3>
              <ul className="text-sm mt-2 list-disc list-inside">
                {conflicts.map((issue, index) => (
                  <li key={`${issue.code}-${index}`}>{issue.message}</li>
                ))}
              </ul>
            </div>
          )}

          {errors.length > 0 && (
            <Message type="error" showIcon={true}>
              This backup has {errors.length} blocking error{errors.length === 1 ? "" : "s"} and cannot be restored. Fix the source backup and try again.
            </Message>
          )}

          {stage === "ready" && errors.length === 0 && (
            <div>
              <Message type="warning" showIcon={true}>
                Restoring will write the content above into this site. The operation runs in a single transaction: if anything fails, every change is rolled
                back automatically.
              </Message>
              <div className="mt-3">
                <Button variant="primary" onClick={handleConfirm}>
                  <span>Confirm restore</span>
                </Button>
              </div>
            </div>
          )}

          {stage === "done" && result && (
            <Message type="success" showIcon={true}>
              Restore complete — {result.postsCreated} post(s), {result.tagsCreated} tag(s), {result.usersCreated} user(s), {result.attachmentsCreated}{" "}
              attachment(s) and {result.blobsCreated} file(s) imported. Re-importing the same backup would not duplicate any of them.
            </Message>
          )}
        </div>
      )}
    </div>
  )
}
