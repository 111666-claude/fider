import React, { useEffect, useState } from "react"
import { Button, Modal, Hint, Loader } from "@fider/components"
import { Tag, User } from "@fider/models"
import { actions, notify } from "@fider/services"

interface ModerationScopeModalProps {
  user: User
  isOpen: boolean
  onClose: () => void
  onSaved: (tagSlugs: string[]) => void
}

export const ModerationScopeModal: React.FC<ModerationScopeModalProps> = (props) => {
  const [allTags, setAllTags] = useState<Tag[]>([])
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)

  // Load every tag and the user's current scope whenever the modal opens.
  useEffect(() => {
    if (!props.isOpen) {
      return
    }
    let cancelled = false
    setLoading(true)
    Promise.all([actions.listTags(), actions.getModerationScope(props.user.id)])
      .then(([tagsResult, scopeResult]) => {
        if (cancelled) {
          return
        }
        const tags = tagsResult.ok ? tagsResult.data : []
        setAllTags(tags)
        const current = new Set<string>((scopeResult.ok ? scopeResult.data.tags : []).map((t) => t.slug))
        setSelected(current)
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [props.isOpen, props.user.id])

  const toggle = (slug: string) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(slug)) {
        next.delete(slug)
      } else {
        next.add(slug)
      }
      return next
    })
  }

  const save = async () => {
    setSaving(true)
    const tagSlugs = Array.from(selected)
    const result = await actions.setModerationScope(props.user.id, tagSlugs)
    setSaving(false)
    if (result.ok) {
      notify.success("Moderation scope updated")
      props.onSaved(tagSlugs)
      props.onClose()
    } else {
      notify.error("Failed to update moderation scope")
    }
  }

  return (
    <Modal.Window isOpen={props.isOpen} onClose={props.onClose} size="small">
      <Modal.Header>Moderation scope · {props.user.name}</Modal.Header>
      <Modal.Content>
        <p className="text-muted mb-4">
          Limit this collaborator to posts carrying the selected tags. They can review, edit and receive moderation notifications only for in-scope posts. Leave
          everything unchecked for tenant-wide moderation.
        </p>
        {loading ? (
          <Loader />
        ) : allTags.length === 0 ? (
          <Hint>There are no tags yet. Create tags on the Tags page before scoping a moderator.</Hint>
        ) : (
          <div className="flex flex-col gap-2">
            {allTags.map((tag) => (
              <label key={tag.slug} className="flex flex-items-center gap-2 cursor-pointer">
                <input type="checkbox" checked={selected.has(tag.slug)} onChange={() => toggle(tag.slug)} />
                <span className="text-xs px-2 py-1 rounded" style={{ backgroundColor: `#${tag.color}22`, color: `#${tag.color}` }}>
                  {tag.name}
                </span>
                {!tag.isPublic && <span className="text-2xs text-muted">(private)</span>}
              </label>
            ))}
          </div>
        )}
      </Modal.Content>
      <Modal.Footer align="right">
        <Button variant="tertiary" onClick={props.onClose}>
          Cancel
        </Button>
        <Button variant="primary" disabled={loading || saving} onClick={save}>
          Save
        </Button>
      </Modal.Footer>
    </Modal.Window>
  )
}
