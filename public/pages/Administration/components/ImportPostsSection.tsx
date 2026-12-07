import React from "react"

import { Button, Icon } from "@fider/components"
import { actions, notify, Result } from "@fider/services"
import { ConflictStrategy, ImportConfirmResponse, ImportPreviewResponse, PlannedPost, RowError } from "@fider/services/actions/postImport"
import IconUpload from "@fider/assets/images/heroicons-upload.svg"
import IconCheckCircle from "@fider/assets/images/heroicons-check-circle.svg"
import IconExclamation from "@fider/assets/images/heroicons-exclamation-circle.svg"

// errorMessage extracts the server-provided message from a failed result. The
// admin API returns either an { errors: [...] } validation body or a plain
// { error: "..." } body.
const errorMessage = (result: Result<unknown>, fallback: string): string => {
  const fieldErrors = result.error?.errors?.map((item) => item.message).filter((message) => message.length > 0)
  if (fieldErrors && fieldErrors.length > 0) {
    return fieldErrors.join("; ")
  }
  const plainError = (result.data as { error?: string } | undefined)?.error
  return plainError || fallback
}

interface ImportPostsSectionState {
  phase: "idle" | "previewing" | "confirming"
  content: string
  fileName: string
  onConflict: ConflictStrategy
  preview?: ImportPreviewResponse
  confirmResult?: ImportConfirmResponse
  error?: string
}

export class ImportPostsSection extends React.Component<Record<string, unknown>, ImportPostsSectionState> {
  private fileInput: React.RefObject<HTMLInputElement>

  constructor(props: Record<string, unknown>) {
    super(props)
    this.state = {
      phase: "idle",
      content: "",
      fileName: "",
      onConflict: "skip",
    }
    this.fileInput = React.createRef()
  }

  private reset = () => {
    this.setState({ phase: "idle", content: "", fileName: "", preview: undefined, confirmResult: undefined, error: undefined })
    if (this.fileInput.current) {
      this.fileInput.current.value = ""
    }
  }

  private handleFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) {
      return
    }

    this.setState({ phase: "previewing", error: undefined, preview: undefined, confirmResult: undefined })
    try {
      const content = await file.text()
      const result = await actions.previewPostsImport({ content, onConflict: this.state.onConflict })
      if (result.ok) {
        this.setState({ content, fileName: file.name, phase: "idle", preview: result.data })
      } else {
        this.setState({
          phase: "idle",
          error: errorMessage(result, "Preview failed."),
        })
      }
    } catch {
      this.setState({ phase: "idle", error: "An unexpected error occurred while reading the file." })
    }
  }

  private handleStrategyChange = (onConflict: ConflictStrategy) => {
    this.setState({ onConflict }, async () => {
      // Re-run the preview so the conflict policy is reflected immediately.
      if (this.state.content) {
        this.setState({ phase: "previewing" })
        const result = await actions.previewPostsImport({ content: this.state.content, onConflict })
        if (result.ok) {
          this.setState({ phase: "idle", preview: result.data })
        } else {
          this.setState({ phase: "idle", error: "Preview failed after changing the conflict strategy." })
        }
      }
    })
  }

  private handleConfirm = async () => {
    const { content, onConflict, preview } = this.state
    if (!preview) {
      return
    }
    this.setState({ phase: "confirming", error: undefined })
    const result = await actions.confirmPostsImport({
      content,
      onConflict,
      batchKey: preview.batchKey,
    })
    if (result.ok) {
      this.setState({ phase: "idle", confirmResult: result.data })
      notify.success("Posts imported successfully.")
    } else {
      this.setState({ phase: "idle", error: errorMessage(result, "Import failed.") })
    }
  }

  private renderErrors(errors: RowError[]) {
    if (errors.length === 0) {
      return null
    }
    return (
      <div className="mt-4 rounded-md border border-red-200 bg-red-50 p-4">
        <h3 className="flex items-center text-display text-red-700">
          <Icon sprite={IconExclamation} />
          <span className="ml-2">{errors.length} row error(s) must be fixed before importing</span>
        </h3>
        <ul className="mt-2 text-sm text-red-700 list-disc pl-5">
          {errors.map((rowErr, index) => (
            <li key={index}>
              Line {rowErr.line} ({rowErr.field}): {rowErr.message}
            </li>
          ))}
        </ul>
      </div>
    )
  }

  private renderPlanned(title: string, posts: PlannedPost[], emptyText: string) {
    if (posts.length === 0) {
      return <p className="text-muted mt-2">{emptyText}</p>
    }
    return (
      <div className="mt-2">
        <h4 className="text-category">{title}</h4>
        <ul className="mt-1 text-sm list-disc pl-5">
          {posts.map((post) => (
            <li key={post.line}>
              Line {post.line}: <strong>{post.title}</strong> — {post.status}
              {post.tags.length > 0 ? ` · tags: ${post.tags.join(", ")}` : ""}
              {post.authorName ? ` · author: ${post.authorName}` : ""}
              {post.conflict ? ` · conflicts with #${post.conflict.number}` : ""}
            </li>
          ))}
        </ul>
      </div>
    )
  }

  public render() {
    const { phase, preview, confirmResult, error, fileName, onConflict } = this.state
    const busy = phase === "previewing" || phase === "confirming"
    const canConfirm = !!preview && preview.preview.errors.length === 0 && preview.preview.planned.length > 0 && !confirmResult

    return (
      <div className="mt-8">
        <h2 className="text-display">Import Posts</h2>
        <p className="text-muted">
          Upload a <code>posts.csv</code> file (for example, one previously exported from this site) to import feedback in bulk. A preview first validates every
          row; nothing is created until you confirm the import.
        </p>

        <div className="mt-4 flex flex-wrap items-center gap-4">
          <input ref={this.fileInput} type="file" accept=".csv,text/csv" className="hidden" onChange={this.handleFile} data-testid="post-import-file-input" />
          <Button variant="secondary" onClick={() => this.fileInput.current?.click()} disabled={busy}>
            <Icon sprite={IconUpload} />
            <span>{fileName || "Choose posts.csv"}</span>
          </Button>

          <label className="flex items-center gap-2 text-sm">
            <span className="text-muted">When a post with the same title already exists:</span>
            <select
              className="border border-gray-300 rounded-md px-2 py-1"
              value={onConflict}
              disabled={busy}
              onChange={(e) => this.handleStrategyChange(e.target.value as ConflictStrategy)}
              data-testid="post-import-conflict-strategy"
            >
              <option value="skip">Skip it</option>
              <option value="fail">Reject the whole file</option>
            </select>
          </label>
        </div>

        {error && (
          <div className="mt-4 rounded-md border border-red-200 bg-red-50 p-4 text-sm text-red-700" role="alert">
            {error}
          </div>
        )}

        {preview && (
          <div className="mt-4 rounded-md border border-gray-200 p-4">
            <h3 className="text-display">
              Preview of {fileName} — {preview.preview.totalRows} row(s)
            </h3>
            {this.renderErrors(preview.preview.errors)}
            {this.renderPlanned(`Posts that will be created (${preview.preview.planned.length})`, preview.preview.planned, "No posts will be created.")}
            {this.renderPlanned(`Rows skipped due to existing titles (${preview.preview.skipped.length})`, preview.preview.skipped, "No conflicting rows.")}

            {(preview.preview.unknownTags.length > 0 || preview.preview.unknownAuthors.length > 0) && (
              <div className="mt-3 text-sm text-muted">
                {preview.preview.unknownTags.length > 0 && <div>Unknown tags: {preview.preview.unknownTags.join(", ")}</div>}
                {preview.preview.unknownAuthors.length > 0 && <div>Unknown authors: {preview.preview.unknownAuthors.join(", ")}</div>}
              </div>
            )}

            <div className="mt-4 flex gap-3">
              <Button variant="primary" onClick={this.handleConfirm} disabled={!canConfirm || busy}>
                <Icon sprite={IconCheckCircle} />
                <span>
                  {phase === "confirming"
                    ? "Importing…"
                    : `Confirm import (${preview.preview.planned.length} post${preview.preview.planned.length === 1 ? "" : "s"})`}
                </span>
              </Button>
              <Button variant="tertiary" onClick={this.reset} disabled={busy}>
                Cancel
              </Button>
            </div>
          </div>
        )}

        {confirmResult && (
          <div className="mt-4 rounded-md border border-green-200 bg-green-50 p-4" data-testid="post-import-result">
            <h3 className="flex items-center text-display text-green-700">
              <Icon sprite={IconCheckCircle} />
              <span className="ml-2">
                {confirmResult.alreadyDone
                  ? "This import was already confirmed — no duplicate posts were created."
                  : `Import finished: ${confirmResult.created.length} created, ${confirmResult.skipped.length} skipped.`}
              </span>
            </h3>
            {confirmResult.created.length > 0 && (
              <ul className="mt-2 text-sm list-disc pl-5">
                {confirmResult.created.map((post) => (
                  <li key={post.line}>
                    #{post.number} {post.title}
                  </li>
                ))}
              </ul>
            )}
            <div className="mt-3">
              <Button variant="tertiary" onClick={this.reset}>
                Import another file
              </Button>
            </div>
          </div>
        )}
      </div>
    )
  }
}
