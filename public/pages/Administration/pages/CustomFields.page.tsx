import React from "react"

import { Button } from "@fider/components"
import { VStack } from "@fider/components/layout"
import { CustomField, CustomFieldAffectedPosts, CustomFieldType, Tag } from "@fider/models"
import { actions, Failure } from "@fider/services"
import { AdminBasePage } from "../components/AdminBasePage"

interface CustomFieldsPageProps {
  fields?: CustomField[]
  tags: Tag[]
}

interface FieldFormState {
  key: string
  name: string
  type: CustomFieldType
  required: boolean
  adminOnly: boolean
  sortOrder: string
  tagSlugs: string[]
  revision?: number
}

interface CustomFieldsPageState {
  fields: CustomField[]
  tags: Tag[]
  editorOpen: boolean
  editingId?: number
  form: FieldFormState
  saving: boolean
  error?: Failure
  notice?: string
  preview?: CustomFieldAffectedPosts
  previewFieldId?: number
  busyId?: number
}

const FIELD_TYPES: Array<{ value: CustomFieldType; label: string; hint: string }> = [
  { value: "text", label: "Text", hint: "Any short text" },
  { value: "number", label: "Number", hint: "Numeric value" },
  { value: "version", label: "Version", hint: "SemVer like 1.2.3" },
  { value: "boolean", label: "Boolean", hint: "true / false" },
]

const emptyForm = (tags: Tag[]): FieldFormState => ({
  key: "",
  name: "",
  type: "version",
  required: true,
  adminOnly: false,
  sortOrder: "0",
  tagSlugs: tags.length > 0 ? [tags[0].slug] : [],
})

export default class CustomFieldsPage extends AdminBasePage<CustomFieldsPageProps, CustomFieldsPageState> {
  public id = "p-admin-custom-fields"
  public name = "custom-fields"
  public title = "Custom Fields"
  public subtitle = "Collect structured answers on posts, validated per tag"

  constructor(props: CustomFieldsPageProps) {
    super(props)
    this.state = {
      fields: props.fields || [],
      tags: props.tags || [],
      editorOpen: false,
      form: emptyForm(props.tags || []),
      saving: false,
    }
  }

  public componentDidMount() {
    this.refresh()
  }

  private refresh = async () => {
    const result = await actions.listCustomFields()
    if (result.ok) {
      this.setState({ fields: result.data, error: undefined })
    } else {
      this.setState({ error: result.error })
    }
  }

  private openCreate = () => {
    this.setState({ editorOpen: true, editingId: undefined, form: emptyForm(this.state.tags), error: undefined, notice: undefined })
  }

  private openEdit = (field: CustomField) => {
    this.setState({
      editorOpen: true,
      editingId: field.id,
      error: undefined,
      notice: undefined,
      form: {
        key: field.key,
        name: field.name,
        type: field.type,
        required: field.required,
        adminOnly: field.adminOnly,
        sortOrder: String(field.sortOrder),
        tagSlugs: field.tags || [],
        revision: field.revision,
      },
    })
  }

  private cancelEditor = () => {
    this.setState({ editorOpen: false, editingId: undefined, error: undefined })
  }

  private setForm = <K extends keyof FieldFormState>(key: K, value: FieldFormState[K]) => {
    this.setState((s) => ({ form: { ...s.form, [key]: value } }))
  }

  private toggleTag = (slug: string) => {
    const current = this.state.form.tagSlugs
    const next = current.includes(slug) ? current.filter((s) => s !== slug) : current.concat(slug)
    this.setForm("tagSlugs", next)
  }

  private save = async () => {
    const form = this.state.form
    const sortOrder = Number.parseInt(form.sortOrder || "0", 10)
    const input = {
      key: form.key.trim(),
      name: form.name.trim(),
      type: form.type,
      required: form.required,
      adminOnly: form.adminOnly,
      sortOrder: Number.isFinite(sortOrder) ? sortOrder : 0,
      tags: form.tagSlugs,
      revision: this.state.editingId ? form.revision : undefined,
    }

    this.setState({ saving: true, error: undefined })
    const result = this.state.editingId ? await actions.updateCustomField(this.state.editingId, input) : await actions.createCustomField(input)

    this.setState({ saving: false })
    if (result.ok) {
      this.setState({ editorOpen: false, editingId: undefined, notice: this.state.editingId ? "Field configuration updated." : "Custom field created." })
      await this.refresh()
    } else {
      this.setState({ error: result.error })
    }
  }

  private toggleActive = async (field: CustomField) => {
    const goingOffline = field.isActive
    if (goingOffline && !window.confirm(`Take "${field.name}" offline? Existing posts keep their stored values.`)) {
      return
    }
    this.setState({ busyId: field.id, notice: undefined })
    const result = goingOffline ? await actions.deactivateCustomField(field.id) : await actions.activateCustomField(field.id)
    this.setState({ busyId: undefined })
    if (result.ok) {
      this.setState({ notice: goingOffline ? `Field "${field.name}" is offline; historical values are preserved.` : `Field "${field.name}" is back online.` })
      await this.refresh()
    } else {
      this.setState({ error: result.error })
    }
  }

  private togglePreview = async (field: CustomField) => {
    if (this.state.previewFieldId === field.id) {
      this.setState({ preview: undefined, previewFieldId: undefined })
      return
    }
    this.setState({ previewFieldId: field.id, preview: undefined })
    const result = await actions.listCustomFieldAffectedPosts(field.id)
    if (result.ok) {
      this.setState({ preview: result.data, previewFieldId: field.id })
    } else {
      this.setState({ error: result.error, previewFieldId: undefined })
    }
  }

  private renderEditor() {
    const { form, saving, error } = this.state
    const editing = this.state.editingId !== undefined

    return (
      <div className="py-4 px-4 bg-white rounded-md border border-gray-200">
        <h2 className="text-display mb-3">{editing ? "Edit custom field" : "New custom field"}</h2>
        {error && error.errors && error.errors.length > 0 && (
          <div className="mb-3 text-red-600 text-sm">
            {error.errors.map((e, i) => (
              <div key={i}>
                {e.field ? <strong>{e.field}:</strong> : null} {e.message}
              </div>
            ))}
          </div>
        )}
        <div className="grid gap-3 lg:grid-cols-2">
          <label className="block">
            <span className="text-sm font-medium">Key (stable API identifier)</span>
            <input
              className="c-input mt-1 w-full"
              value={form.key}
              disabled={editing || saving}
              placeholder="e.g. version"
              onChange={(e) => this.setForm("key", e.target.value)}
            />
          </label>
          <label className="block">
            <span className="text-sm font-medium">Display name</span>
            <input
              className="c-input mt-1 w-full"
              value={form.name}
              placeholder="e.g. Affected Version"
              onChange={(e) => this.setForm("name", e.target.value)}
            />
          </label>
          <label className="block">
            <span className="text-sm font-medium">Type</span>
            <select className="c-input mt-1 w-full" value={form.type} onChange={(e) => this.setForm("type", e.target.value as CustomFieldType)}>
              {FIELD_TYPES.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label} — {t.hint}
                </option>
              ))}
            </select>
          </label>
          <label className="block">
            <span className="text-sm font-medium">Sort order</span>
            <input className="c-input mt-1 w-full" type="number" value={form.sortOrder} onChange={(e) => this.setForm("sortOrder", e.target.value)} />
          </label>
          <fieldset className="lg:col-span-2">
            <legend className="text-sm font-medium">Bound tags (validation applies when a post carries any selected tag)</legend>
            <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
              {this.state.tags.length === 0 && <span className="text-muted text-sm">No tags exist yet. Create tags first.</span>}
              {this.state.tags.map((tag) => (
                <label key={tag.id} className="flex items-center gap-2 text-sm">
                  <input type="checkbox" checked={form.tagSlugs.includes(tag.slug)} onChange={() => this.toggleTag(tag.slug)} />
                  <span>{tag.name}</span>
                  <code className="text-xs text-muted">{tag.slug}</code>
                </label>
              ))}
            </div>
          </fieldset>
          <div className="flex gap-6 lg:col-span-2">
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={form.required} onChange={(e) => this.setForm("required", e.target.checked)} />
              Required on matching posts
            </label>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={form.adminOnly} onChange={(e) => this.setForm("adminOnly", e.target.checked)} />
              Admin-only (hidden from members and anonymous readers)
            </label>
          </div>
          {editing && form.revision !== undefined && (
            <div className="text-xs text-muted lg:col-span-2">Revision {form.revision} — saved with optimistic concurrency.</div>
          )}
        </div>
        <div className="mt-4 flex gap-2">
          <Button variant="primary" onClick={this.save} disabled={saving}>
            {saving ? "Saving…" : editing ? "Save changes" : "Create field"}
          </Button>
          <Button variant="tertiary" onClick={this.cancelEditor} disabled={saving}>
            Cancel
          </Button>
        </div>
      </div>
    )
  }

  private renderPreview() {
    const preview = this.state.preview
    if (this.state.previewFieldId === undefined) {
      return null
    }
    return (
      <div className="py-4 px-4 bg-white rounded-md border border-gray-200">
        <h2 className="text-display mb-2">Affected posts preview</h2>
        {!preview && <div className="text-muted text-sm">Loading affected posts…</div>}
        {preview && (
          <>
            <p className="text-muted text-sm mb-2">
              <strong>{preview.total}</strong> post(s) currently hold a value for this field. Taking the field offline keeps these historical values.
            </p>
            {preview.posts.length === 0 && <div className="text-muted text-sm">No posts use this field yet.</div>}
            {preview.posts.length > 0 && (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="text-left text-category">
                      <th className="py-1 pr-3">Post</th>
                      <th className="py-1 pr-3">Value</th>
                      <th className="py-1 pr-3">Author</th>
                    </tr>
                  </thead>
                  <tbody>
                    {preview.posts.map((p) => (
                      <tr key={p.postId} className="border-t border-gray-100">
                        <td className="py-1 pr-3">
                          <a href={`/posts/${p.number}/${p.slug}`} className="text-link">
                            #{p.number} {p.title}
                          </a>
                        </td>
                        <td className="py-1 pr-3">
                          <code>{p.value}</code>
                        </td>
                        <td className="py-1 pr-3 text-muted">{p.authorName}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </>
        )}
      </div>
    )
  }

  public content() {
    const fields = this.state.fields.slice().sort((a, b) => (a.sortOrder === b.sortOrder ? a.id - b.id : a.sortOrder - b.sortOrder))
    return (
      <VStack spacing={6}>
        {this.state.notice && <div className="py-2 px-3 rounded-md bg-green-50 text-green-800 text-sm">{this.state.notice}</div>}
        {this.state.error && !this.state.editorOpen && this.state.error.errors && this.state.error.errors.length > 0 && (
          <div className="py-2 px-3 rounded-md bg-red-50 text-red-700 text-sm">{this.state.error.errors.map((e) => e.message).join(" ")}</div>
        )}

        {!this.state.editorOpen && (
          <div className="py-3 px-4 bg-white rounded-md">
            <Button variant="tertiary" onClick={this.openCreate}>
              + Add custom field
            </Button>
            <span className="ml-3 text-muted text-sm">Up to 25 fields; each binds to 1–10 tags.</span>
          </div>
        )}

        {this.state.editorOpen && this.renderEditor()}

        <div className="rounded-md border border-gray-200 overflow-hidden">
          <div
            className="grid gap-2 py-3 px-4 bg-gray-100 text-category text-sm"
            style={{ gridTemplateColumns: "minmax(180px,1.4fr) minmax(120px,1fr) minmax(160px,1.4fr) 120px 220px" }}
          >
            <div>Field</div>
            <div>Type / rules</div>
            <div>Bound tags</div>
            <div>Status</div>
            <div>Actions</div>
          </div>
          {fields.length === 0 && <div className="py-4 px-4 bg-white text-muted">No custom fields configured yet.</div>}
          {fields.map((field) => (
            <div
              key={field.id}
              className="grid gap-2 py-3 px-4 bg-white border-t border-gray-200 text-sm items-center"
              style={{ gridTemplateColumns: "minmax(180px,1.4fr) minmax(120px,1fr) minmax(160px,1.4fr) 120px 220px" }}
            >
              <div>
                <div className="font-medium">{field.name}</div>
                <code className="text-xs text-muted">{field.key}</code>
              </div>
              <div>
                <span className="uppercase">{field.type}</span>
                <div className="text-xs text-muted">
                  {field.required ? "required" : "optional"}
                  {field.adminOnly ? " · admin-only" : ""} · rev {field.revision}
                </div>
              </div>
              <div className="flex flex-wrap gap-1">
                {(field.tags || []).map((slug) => (
                  <span key={slug} className="px-2 py-0.5 rounded bg-gray-100 text-xs">
                    {slug}
                  </span>
                ))}
              </div>
              <div>{field.isActive ? <span className="text-green-700">Active</span> : <span className="text-muted">Offline</span>}</div>
              <div className="flex flex-wrap gap-1">
                <Button size="small" variant="secondary" onClick={() => this.openEdit(field)}>
                  Edit
                </Button>
                <Button size="small" variant="tertiary" onClick={() => this.togglePreview(field)}>
                  {this.state.previewFieldId === field.id ? "Hide preview" : "Preview posts"}
                </Button>
                <Button
                  size="small"
                  variant={field.isActive ? "danger" : "secondary"}
                  disabled={this.state.busyId === field.id}
                  onClick={() => this.toggleActive(field)}
                >
                  {this.state.busyId === field.id ? "…" : field.isActive ? "Take offline" : "Activate"}
                </Button>
              </div>
            </div>
          ))}
        </div>

        {this.renderPreview()}
      </VStack>
    )
  }
}
