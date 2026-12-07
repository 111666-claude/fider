import React, { useState } from "react"
import { PostStatus, Post } from "@fider/models"
import { actions, Failure, notify, navigator } from "@fider/services"
import { Form, Modal, Button, TextArea } from "@fider/components"
import { useFider } from "@fider/hooks"
import { i18n } from "@lingui/core"
import { Trans } from "@lingui/react/macro"

interface DeletePostModalProps {
  post: Post
  showModal: boolean
  onModalClose: () => void
  onDeleted: () => void
}

export const DeletePostModal = (props: DeletePostModalProps) => {
  const fider = useFider()
  const [text, setText] = useState("")
  const [error, setError] = useState<Failure>()
  const [conflict, setConflict] = useState<Failure["conflict"]>()

  const handleDelete = async () => {
    const response = await actions.deletePost(props.post.number, text, props.post.version)
    if (response.ok) {
      props.onModalClose()
      props.onDeleted()
    } else if (response.error?.conflict) {
      setError(response.error)
      setConflict(response.error.conflict)
      notify.error(
        i18n._({
          id: "showpost.delete.conflict",
          message: "This feedback was modified by someone else. Reload the page to load the latest version before deleting.",
        })
      )
    } else if (response.error) {
      setError(response.error)
    }
  }

  const status = PostStatus.Get(props.post.status)
  if (!fider.session.isAuthenticated || !fider.session.user.isAdministrator || status.closed) {
    return null
  }

  const modal = (
    <Modal.Window isOpen={props.showModal} onClose={props.onModalClose} center={false} size="large">
      <Modal.Content>
        <Form error={error}>
          {conflict && (
            <div role="alert" className="mb-3 p-3 bg-yellow-50 rounded-md border border-yellow-400 text-sm text-yellow-900">
              <Trans id="showpost.delete.conflict.banner">
                The post has a newer revision ({conflict.currentVersion ?? conflict.version ?? "?"}). Please reload the latest page and try deleting again.
              </Trans>
              <div>
                <Button variant="tertiary" size="small" className="mt-2" onClick={() => navigator.reload()}>
                  <Trans id="action.reload">Reload</Trans>
                </Button>
              </div>
            </div>
          )}
          <TextArea
            field="text"
            onChange={setText}
            value={text}
            placeholder={i18n._({ id: "showpost.moderationpanel.text.placeholder", message: "Why are you deleting this post? (optional)" })}
          >
            <span className="text-muted">
              <Trans id="showpost.moderationpanel.text.help">
                This operation <strong>cannot</strong> be undone.
              </Trans>
            </span>
          </TextArea>
        </Form>
      </Modal.Content>

      <Modal.Footer>
        <Button variant="danger" onClick={handleDelete}>
          <Trans id="action.delete">Delete</Trans>
        </Button>
        <Button variant="tertiary" onClick={props.onModalClose}>
          <Trans id="action.cancel">Cancel</Trans>
        </Button>
      </Modal.Footer>
    </Modal.Window>
  )

  return modal
}
