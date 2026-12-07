import React, { useEffect, useState } from "react"

import { Post, PostAppeal } from "@fider/models"
import { actions, Failure, notify } from "@fider/services"
import { Button, Form, TextArea } from "@fider/components"
import { VStack } from "@fider/components/layout"
import { Trans } from "@lingui/react/macro"
import { i18n } from "@lingui/core"
import { useFider } from "@fider/hooks"

interface AppealPanelProps {
  post: Post
}

// AppealPanel lets the author of a post declined during moderation file one
// appeal, follow its status and withdraw it while it is still pending.
export const AppealPanel: React.FC<AppealPanelProps> = (props) => {
  const [appeal, setAppeal] = useState<PostAppeal | null | undefined>(undefined)
  const [reason, setReason] = useState("")
  const [error, setError] = useState<Failure | undefined>(undefined)
  const fider = useFider()

  const isAuthor = fider.session.isAuthenticated && fider.session.user.id === props.post.user.id

  useEffect(() => {
    if (!isAuthor) {
      return
    }
    const fetchAppeal = async () => {
      const result = await actions.getAppeal(props.post.number)
      if (result.ok) {
        setAppeal(result.data.appeal)
      }
    }
    fetchAppeal()
  }, [props.post.number, isAuthor])

  if (!isAuthor || appeal === undefined) {
    return null
  }

  const submit = async () => {
    const result = await actions.submitAppeal(props.post.number, reason)
    if (result.ok) {
      setAppeal(result.data)
      setError(undefined)
      notify.success(<Trans id="showpost.appeal.submitted">Your appeal was submitted for review</Trans>)
    } else {
      setError(result.error)
    }
  }

  const withdraw = async () => {
    const result = await actions.withdrawAppeal(props.post.number)
    if (result.ok && appeal) {
      setAppeal({ ...appeal, status: "withdrawn" })
      notify.success(<Trans id="showpost.appeal.withdrawn">Your appeal was withdrawn</Trans>)
    } else {
      notify.error(<Trans id="showpost.appeal.withdraw.error">Failed to withdraw the appeal</Trans>)
    }
  }

  return (
    <div className="p-3 bg-yellow-50 rounded-md mt-2 border-yellow-500" data-testid="appeal-panel">
      <VStack spacing={2}>
        {appeal === null && (
          <>
            <div className="text-sm">
              <Trans id="showpost.appeal.intro">
                This post was declined during moderation. If you believe this was a mistake, you can appeal once. Another moderator will review your appeal.
              </Trans>
            </div>
            <Form error={error}>
              <TextArea
                field="reason"
                value={reason}
                onChange={setReason}
                minRows={3}
                placeholder={i18n._({
                  id: "showpost.appeal.reason.placeholder",
                  message: "Explain why this post should be published...",
                })}
              />
            </Form>
            <div>
              <Button variant="primary" size="small" onClick={submit} disabled={reason.trim().length === 0}>
                <Trans id="showpost.appeal.submit">Submit appeal</Trans>
              </Button>
            </div>
          </>
        )}

        {appeal !== null && appeal.status === "pending" && (
          <>
            <div className="text-sm">
              <Trans id="showpost.appeal.pending">Your appeal is waiting for review by another moderator.</Trans>
            </div>
            <div className="text-sm text-muted text-break">{appeal.reason}</div>
            <div>
              <Button variant="secondary" size="small" onClick={withdraw}>
                <Trans id="showpost.appeal.withdraw">Withdraw appeal</Trans>
              </Button>
            </div>
          </>
        )}

        {appeal !== null && appeal.status === "upheld" && (
          <div className="text-sm">
            <Trans id="showpost.appeal.upheld">Your appeal was reviewed and the moderation decision was upheld.</Trans>
          </div>
        )}

        {appeal !== null && appeal.status === "approved" && (
          <div className="text-sm">
            <Trans id="showpost.appeal.approved">Your appeal was approved and this post has been published.</Trans>
          </div>
        )}

        {appeal !== null && appeal.status === "withdrawn" && (
          <div className="text-sm">
            <Trans id="showpost.appeal.withdrawn.state">You withdrew your appeal. The moderation decision stands.</Trans>
          </div>
        )}
      </VStack>
    </div>
  )
}
