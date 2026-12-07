import React, { useState } from "react"
import { i18n } from "@lingui/core"
import { Post, Tag } from "@fider/models"
import { actions, notify } from "@fider/services"
import { useFider } from "@fider/hooks"
import { TagsSelect } from "@fider/components/common/TagsSelect"

export interface TagsPanelProps {
  onDataChanged?: () => void
  post: Post
  tags: Tag[]
}

export const TagsPanel = (props: TagsPanelProps) => {
  const fider = useFider()
  const canEdit = fider.session.isAuthenticated && fider.session.user.isCollaborator && props.tags.length > 0

  const [assignedTags, setAssignedTags] = useState(props.tags.filter((t) => props.post.tags.indexOf(t.slug) >= 0))

  // Thread the post revision through the tag mutations so each conditional write
  // carries the version produced by the previous one. A stale revision aborts
  // the batch, surfaces the conflict and reloads the latest post/tags.
  const assignOrUnassignTag = async (tags: Tag[]) => {
    const toAssign = tags.filter((t) => !assignedTags.includes(t))
    const toUnassign = assignedTags.filter((t) => !tags.includes(t))

    let version = props.post.version

    const handleConflict = (currentVersion?: number) => {
      if (typeof currentVersion === "number") {
        version = currentVersion
      }
      notify.error(
        i18n._({
          id: "showpost.tags.conflict",
          message: "The tags for this feedback were changed by someone else. The latest tags are being loaded; please try again.",
        })
      )
      props.onDataChanged?.()
    }

    for (const tag of toAssign) {
      const result = await actions.assignTag(tag.slug, props.post.number, version)
      if (!result.ok) {
        if (result.error?.conflict) {
          handleConflict(result.error.conflict.currentVersion ?? result.error.conflict.version)
        }
        return
      }
      if (result.data?.version != null) {
        version = result.data.version
      }
    }

    for (const tag of toUnassign) {
      const result = await actions.unassignTag(tag.slug, props.post.number, version)
      if (!result.ok) {
        if (result.error?.conflict) {
          handleConflict(result.error.conflict.currentVersion ?? result.error.conflict.version)
        }
        return
      }
      if (result.data?.version != null) {
        version = result.data.version
      }
    }

    setAssignedTags(tags)
    props.onDataChanged?.()
  }

  return <TagsSelect tags={props.tags} selected={assignedTags} canEdit={canEdit} selectionChanged={assignOrUnassignTag} asLinks />
}
