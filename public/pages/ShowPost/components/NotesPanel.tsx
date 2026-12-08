import React, { useState } from "react"

import { Note, Post } from "@fider/models"
import { Avatar, UserName, Moment, Form, Button, Markdown, Modal, TextArea, Icon } from "@fider/components"
import { HStack, VStack } from "@fider/components/layout"
import { formatDate, Failure, actions, Fider } from "@fider/services"
import { useFider } from "@fider/hooks"
import IconShieldCheck from "@fider/assets/images/heroicons-shieldcheck.svg"
import { Trans } from "@lingui/react/macro"
import { i18n } from "@lingui/core"

interface NotesPanelProps {
  post: Post
  notes: Note[]
  onChanged: () => void
}

const NOTE_MAX_LENGTH = 4000

// NotesPanel lists the staff-only internal notes of a post. It is only rendered
// for collaborators/administrators; the notes never appear in the public API,
// e-mail notifications, Atom feeds or webhooks.
export const NotesPanel = (props: NotesPanelProps) => {
  const fider = useFider()
  const [newNote, setNewNote] = useState("")
  const [error, setError] = useState<Failure | undefined>(undefined)
  const [editError, setEditError] = useState<Failure | undefined>(undefined)
  const [editingID, setEditingID] = useState<number | undefined>(undefined)
  const [editContent, setEditContent] = useState("")
  const [deletingNote, setDeletingNote] = useState<Note | undefined>(undefined)

  const submit = async () => {
    setError(undefined)
    const result = await actions.createNote(props.post.number, newNote)
    if (result.ok) {
      setNewNote("")
      props.onChanged()
    } else {
      setError(result.error)
    }
  }

  const startEdit = (note: Note) => {
    setEditingID(note.id)
    setEditContent(note.content)
    setEditError(undefined)
  }

  const cancelEdit = () => {
    setEditingID(undefined)
    setEditContent("")
    setEditError(undefined)
  }

  const saveEdit = async (note: Note) => {
    setEditError(undefined)
    const result = await actions.updateNote(props.post.number, note.id, editContent)
    if (result.ok) {
      setEditingID(undefined)
      setEditContent("")
      props.onChanged()
    } else {
      setEditError(result.error)
    }
  }

  const confirmDelete = async () => {
    if (!deletingNote) {
      return
    }
    const result = await actions.deleteNote(props.post.number, deletingNote.id)
    if (result.ok) {
      setDeletingNote(undefined)
      props.onChanged()
    }
  }

  const canMutate = Fider.session.isAuthenticated && Fider.session.user.isCollaborator && !Fider.isReadOnly

  return (
    <div className="p-4 bg-yellow-50 rounded-md border border-yellow-200" data-testid="notes-panel">
      <Modal.Window isOpen={!!deletingNote} onClose={() => setDeletingNote(undefined)} center={false} size="small">
        <Modal.Header>
          <Trans id="modal.deletenote.header">Delete Note</Trans>
        </Modal.Header>
        <Modal.Content>
          <p>
            <Trans id="modal.deletenote.text">
              This process is irreversible. <strong>Are you sure?</strong>
            </Trans>
          </p>
        </Modal.Content>
        <Modal.Footer>
          <Button variant="danger" onClick={confirmDelete}>
            <Trans id="action.delete">Delete</Trans>
          </Button>
          <Button variant="tertiary" onClick={() => setDeletingNote(undefined)}>
            <Trans id="action.cancel">Cancel</Trans>
          </Button>
        </Modal.Footer>
      </Modal.Window>

      <HStack spacing={2} align="center" className="mb-3">
        <Icon sprite={IconShieldCheck} className="h-4 w-4 text-yellow-800" />
        <h2 className="text-sm font-semibold uppercase tracking-wide text-yellow-800">
          <Trans id="showpost.notes.title">Internal notes</Trans>
        </h2>
        <span className="text-xs text-yellow-700">
          <Trans id="showpost.notes.staffonly">Only visible to your team</Trans>
        </span>
      </HStack>

      {props.notes.length > 0 && (
        <VStack spacing={4} className="mb-4">
          {props.notes.map((note) => (
            <div key={note.id} className="bg-white rounded-md border border-yellow-200 p-3">
              <HStack justify="between" align="start">
                <HStack spacing={2} align="center" className="flex-wrap">
                  <Avatar user={note.user} size="small" />
                  <UserName user={note.user} />
                  <span className="text-xs text-gray-500">
                    <Moment locale={fider.currentLocale} date={note.createdAt} />
                    {!!note.editedAt && !!note.editedBy && (
                      <span data-tooltip={`Edited by ${note.editedBy.name} on ${formatDate(fider.currentLocale, note.editedAt)}`}> · edited</span>
                    )}
                  </span>
                </HStack>
                {canMutate && editingID !== note.id && (
                  <HStack spacing={2}>
                    <Button size="small" variant="tertiary" onClick={() => startEdit(note)}>
                      <Trans id="action.edit">Edit</Trans>
                    </Button>
                    <Button size="small" variant="tertiary" className="text-red-700" onClick={() => setDeletingNote(note)}>
                      <Trans id="action.delete">Delete</Trans>
                    </Button>
                  </HStack>
                )}
              </HStack>
              <div className="mt-2">
                {editingID === note.id ? (
                  <Form error={editError}>
                    <TextArea field="content" value={editContent} onChange={setEditContent} minRows={2} />
                    <HStack spacing={2} className="mt-2">
                      <Button
                        size="small"
                        variant="primary"
                        onClick={() => saveEdit(note)}
                        disabled={editContent.trim() === "" || editContent.length > NOTE_MAX_LENGTH}
                      >
                        <Trans id="action.save">Save</Trans>
                      </Button>
                      <Button size="small" variant="tertiary" onClick={cancelEdit}>
                        <Trans id="action.cancel">Cancel</Trans>
                      </Button>
                    </HStack>
                  </Form>
                ) : (
                  <Markdown text={note.content} style="full" />
                )}
              </div>
            </div>
          ))}
        </VStack>
      )}

      <Form error={error}>
        <TextArea
          field="content"
          value={newNote}
          onChange={setNewNote}
          minRows={2}
          placeholder={i18n._({ id: "showpost.notes.placeholder", message: "Add an internal note for your team…" })}
        />
        <Button
          variant="primary"
          size="small"
          className="mt-2"
          onClick={submit}
          disabled={!canMutate || newNote.trim() === "" || newNote.length > NOTE_MAX_LENGTH}
        >
          <Trans id="showpost.notes.add">Add note</Trans>
        </Button>
      </Form>
    </div>
  )
}
