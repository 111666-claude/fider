import React from "react"

import { Modal, Button, DisplayError, Select, Form, TextArea, Field, SelectOption } from "@fider/components"
import { Post, PostStatus } from "@fider/models"

import { actions, Failure, navigator } from "@fider/services"
import { PostSearch } from "./PostSearch"
import { i18n } from "@lingui/core"
import { Trans } from "@lingui/react/macro"

interface ResponseModalProps {
  post: Post
  showModal: boolean
  onCloseModal: () => void
  onResponded?: () => void
}

interface ResponseModalState {
  status: string
  text: string
  originalNumber: number
  version: number
  error?: Failure
  conflict?: Failure["conflict"]
}

export class ResponseModal extends React.Component<ResponseModalProps, ResponseModalState> {
  constructor(props: ResponseModalProps) {
    super(props)

    this.state = {
      status: this.props.post.status,
      originalNumber: 0,
      text: this.props.post.response ? this.props.post.response.text : "",
      version: this.props.post.version ?? 0,
    }
  }

  private submit = async () => {
    const result = await actions.respond(this.props.post.number, {
      status: this.state.status,
      text: this.state.text,
      originalNumber: this.state.originalNumber,
      version: this.state.version > 0 ? this.state.version : undefined,
    })
    if (result.ok) {
      if (this.props.onResponded) {
        this.props.onResponded()
      } else {
        navigator.reload()
      }
    } else {
      if (result.error?.conflict) {
        const conflict = result.error.conflict
        const latest = (conflict.post ?? conflict.currentPost) as Post | undefined
        // Adopt the current revision so the next submit is a valid retry; keep
        // the staff member's chosen status/text in the form.
        this.setState({
          conflict,
          error: result.error,
          version: latest?.version ?? conflict.currentVersion ?? this.state.version,
        })
      } else {
        this.setState({
          error: result.error,
          conflict: undefined,
        })
      }
    }
  }

  private reloadLatest = () => {
    if (this.props.onResponded) {
      this.props.onResponded()
    } else {
      navigator.reload()
    }
  }

  private setStatus = (opt?: SelectOption) => {
    if (opt) {
      this.setState({ status: opt.value })
    }
  }

  private setOriginalNumber = (originalNumber: number) => {
    this.setState({ originalNumber })
  }

  private setText = (text: string) => {
    this.setState({ text })
  }

  public render() {
    const options = PostStatus.All.map((s) => {
      const id = `enum.poststatus.${s.value.toString()}`
      return {
        value: s.value.toString(),
        label: i18n._(id, { message: s.title }),
      }
    })

    const modal = (
      <Modal.Window isOpen={this.props.showModal} onClose={this.props.onCloseModal} center={false} size="large">
        <Modal.Content>
          <Form error={this.state.error} className="c-response-form">
            {this.state.conflict && (
              <div role="alert" className="mb-3 p-3 bg-yellow-50 rounded-md border border-yellow-400 text-sm text-yellow-900">
                <div className="font-medium">
                  <Trans id="showpost.responseform.conflict.title">This feedback was changed by someone else before your status update.</Trans>
                </div>
                <div className="mt-1">
                  <Trans id="showpost.responseform.conflict.description">
                    The current revision is {this.state.version}. Your status/text choices are kept; click Submit again to apply them on the latest version, or
                    reload the latest post.
                  </Trans>
                </div>
                <Button variant="tertiary" size="small" className="mt-2" onClick={this.reloadLatest}>
                  <Trans id="showpost.responseform.conflict.reload">Reload latest post</Trans>
                </Button>
              </div>
            )}
            <Select
              field="status"
              label={i18n._({ id: "home.postfilter.label.status", message: "Status" })}
              defaultValue={this.state.status}
              options={options}
              onChange={this.setStatus}
            />
            {this.state.status === PostStatus.Duplicate.value ? (
              <>
                <Field>
                  <PostSearch exclude={[this.props.post.number]} onChanged={this.setOriginalNumber} />
                </Field>
                <DisplayError fields={["originalNumber"]} error={this.state.error} />
                <span className="text-muted">
                  <Trans id="showpost.responseform.message.mergedvotes">Votes from this post will be merged into original post.</Trans>
                </span>
              </>
            ) : (
              <TextArea
                field="text"
                onChange={this.setText}
                value={this.state.text}
                minRows={5}
                placeholder={i18n._({
                  id: "showpost.responseform.text.placeholder",
                  message: "What's going on with this post? Let your users know what are your plans...",
                })}
              />
            )}
          </Form>
        </Modal.Content>

        <Modal.Footer>
          <Button variant="primary" onClick={this.submit}>
            <Trans id="action.submit">Submit</Trans>
          </Button>
          <Button variant="tertiary" onClick={this.props.onCloseModal}>
            <Trans id="action.cancel">Cancel</Trans>
          </Button>
        </Modal.Footer>
      </Modal.Window>
    )

    return modal
  }
}
