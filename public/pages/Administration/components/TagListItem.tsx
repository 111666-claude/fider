import React, { useState } from "react"
import { Tag } from "@fider/models"
import { ShowTag, Button, Icon } from "@fider/components"
import { TagFormState, TagForm } from "./TagForm"
import { actions, Failure } from "@fider/services"
import { useFider } from "@fider/hooks"

import IconX from "@fider/assets/images/heroicons-x.svg"
import IconPencilAlt from "@fider/assets/images/heroicons-pencil-alt.svg"
import { VStack } from "@fider/components/layout"

interface TagListItemProps {
  tag: Tag
  allTags: Tag[]
  gridTemplateColumns: string
  isLast?: boolean
  onTagEdited: (tag: Tag) => void
  onTagDeleted: (tag: Tag) => void
}

export const TagListItem = (props: TagListItemProps) => {
  const fider = useFider()
  const [tag] = useState(props.tag)
  const [state, setState] = useState<"view" | "edit" | "delete">("view")

  const parent = props.allTags.find((t) => t.id === tag.parentId)

  const startDelete = async () => setState("delete")
  const startEdit = async () => setState("edit")
  const resetState = async () => setState("view")

  const deleteTag = async () => {
    const result = await actions.deleteTag(tag.slug)
    if (result.ok) {
      resetState()
      props.onTagDeleted(tag)
    }
  }

  const updateTag = async (data: TagFormState): Promise<Failure | undefined> => {
    const result = await actions.updateTag(tag.slug, data.name, data.color, data.isPublic, data.parentId)
    if (result.ok) {
      tag.name = result.data.name
      tag.slug = result.data.slug
      tag.color = result.data.color
      tag.isPublic = result.data.isPublic
      tag.parentId = result.data.parentId || undefined

      resetState()
      props.onTagEdited(tag)
    } else {
      return result.error
    }
  }

  const rowClass = `border-b border-gray-200 py-4 px-4 bg-white ${props.isLast ? "rounded-md-b" : ""}`

  if (state === "delete") {
    return (
      <div className={rowClass}>
        <VStack spacing={2}>
          <div>
            <b>Are you sure?</b>{" "}
            <span>
              The tag <ShowTag tag={tag} /> will be removed from all posts.
            </span>
          </div>
          <div>
            <Button variant="danger" onClick={deleteTag}>
              Delete tag
            </Button>
            <Button onClick={resetState} variant="tertiary">
              Cancel
            </Button>
          </div>
        </VStack>
      </div>
    )
  }

  if (state === "edit") {
    return (
      <div className={rowClass}>
        <TagForm
          name={props.tag.name}
          color={props.tag.color}
          isPublic={props.tag.isPublic}
          parentId={props.tag.parentId || 0}
          tagId={props.tag.id}
          tags={props.allTags}
          onSave={updateTag}
          onCancel={resetState}
        />
      </div>
    )
  }

  return (
    <div className={`${rowClass} grid sm:block gap-4 flex-items-center hover`} style={{ gridTemplateColumns: props.gridTemplateColumns }}>
      <div style={tag.parentId ? { paddingLeft: "1.75rem" } : undefined}>
        {tag.parentId && (
          <span className="text-muted text-xs mr-1" aria-hidden="true">
            ↳
          </span>
        )}
        <ShowTag tag={tag} link />
        {parent && <span className="text-xs text-muted ml-2">child of {parent.name}</span>}
      </div>
      <div>
        {tag.isPublic ? (
          <span className="text-xs bg-blue-100 text-blue-800 px-2 py-1 rounded">public</span>
        ) : (
          <span className="text-xs bg-gray-200 text-gray-800 px-2 py-1 rounded">private</span>
        )}
      </div>
      <div className="flex justify-end gap-2">
        {fider.session.user.isAdministrator && (
          <>
            <Button size="small" onClick={startEdit}>
              <Icon sprite={IconPencilAlt} />
              <span>Edit</span>
            </Button>
            <Button size="small" onClick={startDelete}>
              <Icon sprite={IconX} />
              <span>Delete</span>
            </Button>
          </>
        )}
      </div>
    </div>
  )
}
