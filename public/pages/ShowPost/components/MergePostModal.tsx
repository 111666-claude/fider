import React from "react"

import { Modal, Button, DisplayError, Form, Field } from "@fider/components"
import { Post } from "@fider/models"
import { actions, Failure, navigator, notify } from "@fider/services"
import { i18n } from "@lingui/core"
import { Trans } from "@lingui/react/macro"
import { PostSearch } from "./PostSearch"

interface MergePostModalProps {
  post: Post
  showModal: boolean
  onCloseModal: () => void
}

interface MergePostModalState {
  targetNumber: number
  error?: Failure
  submitting: boolean
}

// MergePostModal lets a moderator merge this (usually duplicate) post into
// the chosen main post. Votes are deduplicated per user and comments are moved
// with their author and timestamp; the server rejects repeated merges and
// circular merges.
export class MergePostModal extends React.Component<MergePostModalProps, MergePostModalState> {
  constructor(props: MergePostModalProps) {
    super(props)
    this.state = {
      // When the post is already marked as a duplicate, preselect its main post.
      targetNumber: this.props.post.response?.original?.number ?? 0,
      submitting: false,
    }
  }

  private setTargetNumber = (targetNumber: number) => {
    this.setState({ targetNumber, error: undefined })
  }

  private submit = async () => {
    const { post } = this.props
    const { targetNumber } = this.state

    if (!targetNumber || targetNumber === post.number) {
      this.setState({
        error: {
          errors: [
            {
              field: "targetNumber",
              message: i18n._({ id: "validation.custom.selfmerge", message: "A post cannot be merged into itself." }),
            },
          ],
        },
      })
      return
    }

    this.setState({ submitting: true, error: undefined })
    const result = await actions.mergePosts(post.number, targetNumber)
    this.setState({ submitting: false })

    if (result.ok) {
      notify.success(<Trans id="showpost.merge.success">Posts merged successfully</Trans>)
      this.props.onCloseModal()
      navigator.goTo(result.data.redirect)
    } else {
      this.setState({ error: result.error })
    }
  }

  public render() {
    const { post, showModal, onCloseModal } = this.props
    const { targetNumber, error, submitting } = this.state

    return (
      <Modal.Window isOpen={showModal} onClose={onCloseModal} center={false} size="large">
        <Modal.Content>
          <Form error={error} className="c-merge-form">
            <p className="text-sm text-muted mb-4">
              <Trans id="showpost.merge.description">
                Merge{" "}
                <strong>
                  #{post.number} {post.title}
                </strong>{" "}
                into the main post. Votes from users who voted on both posts are counted only once, and comments keep their original authors and timestamps with
                a link back to this post. The old link will redirect to the main post.
              </Trans>
            </p>
            <Field>
              <PostSearch exclude={[post.number]} onChanged={this.setTargetNumber} />
            </Field>
            <DisplayError fields={["targetNumber"]} error={error} />
            {targetNumber > 0 && targetNumber !== post.number && (
              <span className="text-muted text-sm">
                <Trans id="showpost.merge.selected">Selected main post #{targetNumber}</Trans>
              </span>
            )}
          </Form>
        </Modal.Content>

        <Modal.Footer>
          <Button variant="primary" onClick={this.submit} disabled={submitting || !targetNumber || targetNumber === post.number}>
            <Trans id="showpost.merge.submit">Merge into main post</Trans>
          </Button>
          <Button variant="tertiary" onClick={onCloseModal} disabled={submitting}>
            <Trans id="action.cancel">Cancel</Trans>
          </Button>
        </Modal.Footer>
      </Modal.Window>
    )
  }
}
