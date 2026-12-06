import "./WebhookDeliveries.scss"

import React, { useEffect, useState } from "react"
import { Webhook, WebhookDelivery, WebhookDeliveryStatus } from "@fider/models"
import { actions, notify } from "@fider/services"
import { Button, Modal } from "@fider/components"
import { HStack, VStack } from "@fider/components/layout"
import { HoverInfo } from "@fider/components/common/HoverInfo"

interface WebhookDeliveriesProps {
  webhook: Webhook
  isOpen: boolean
  onClose: () => void
}

const statusLabel = (status: WebhookDeliveryStatus): string => {
  switch (status) {
    case WebhookDeliveryStatus.PENDING:
      return "Pending"
    case WebhookDeliveryStatus.SUCCESS:
      return "Success"
    case WebhookDeliveryStatus.FAILED:
      return "Failed"
    case WebhookDeliveryStatus.CANCELLED:
      return "Cancelled"
  }
}

const formatDate = (value: string | null): string => {
  if (!value) {
    return "—"
  }
  return new Date(value).toLocaleString()
}

export const WebhookDeliveries = (props: WebhookDeliveriesProps) => {
  const [deliveries, setDeliveries] = useState<WebhookDelivery[]>([])
  const [loading, setLoading] = useState(false)
  const [replayingId, setReplayingId] = useState<number | undefined>(undefined)

  const load = async () => {
    setLoading(true)
    const result = await actions.listWebhookDeliveries(props.webhook.id)
    if (result.ok) {
      setDeliveries(result.data)
    } else {
      notify.error("Could not load delivery history")
    }
    setLoading(false)
  }

  useEffect(() => {
    if (props.isOpen) {
      load()
    }
  }, [props.isOpen, props.webhook.id])

  const replay = async (delivery: WebhookDelivery) => {
    setReplayingId(delivery.id)
    const result = await actions.replayWebhookDelivery(props.webhook.id, delivery.id)
    if (result.ok) {
      notify.success(`Event ${result.data.event_id} redelivered: ${statusLabel(result.data.status)}`)
      await load()
    } else {
      notify.error("Replay failed")
    }
    setReplayingId(undefined)
  }

  const canReplay = (delivery: WebhookDelivery) => {
    return (
      (delivery.status === WebhookDeliveryStatus.FAILED ||
        delivery.status === WebhookDeliveryStatus.PENDING ||
        delivery.status === WebhookDeliveryStatus.CANCELLED) &&
      replayingId === undefined
    )
  }

  return (
    <Modal.Window isOpen={props.isOpen} onClose={props.onClose} size="large">
      <Modal.Header>
        Delivery history · #{props.webhook.id} {props.webhook.name}
      </Modal.Header>
      <Modal.Content>
        <VStack className="c-webhook-deliveries" spacing={4}>
          <p className="text-muted text-small">
            Each row is one business event. Replay resends the stored request snapshot and never creates a new event. Sensitive headers are redacted.
          </p>
          {loading ? (
            <p className="text-muted">Loading…</p>
          ) : deliveries.length === 0 ? (
            <p className="text-muted">No deliveries recorded yet.</p>
          ) : (
            <div className="c-webhook-deliveries__table" role="table">
              <div className="c-webhook-deliveries__row c-webhook-deliveries__row--head" role="row">
                <span role="columnheader">Event ID</span>
                <span role="columnheader">Status</span>
                <span role="columnheader">Attempts</span>
                <span role="columnheader">Last code</span>
                <span role="columnheader">Next attempt</span>
                <span role="columnheader">Details</span>
                <span role="columnheader">Actions</span>
              </div>
              {deliveries.map((delivery) => (
                <div key={delivery.id} className="c-webhook-deliveries__row" role="row">
                  <span role="cell" className="c-webhook-deliveries__event" title={delivery.event_id}>
                    {delivery.event_id}
                  </span>
                  <span role="cell">
                    <span className={`c-webhook-deliveries__badge c-webhook-deliveries__badge--${delivery.status}`}>{statusLabel(delivery.status)}</span>
                  </span>
                  <span role="cell">
                    {delivery.attempts}/{delivery.max_attempts}
                  </span>
                  <span role="cell">{delivery.last_status_code || "—"}</span>
                  <span role="cell">{formatDate(delivery.next_attempt_at)}</span>
                  <span role="cell">{delivery.last_error ? <HoverInfo text={delivery.last_error} /> : <span className="text-muted">—</span>}</span>
                  <span role="cell">
                    {canReplay(delivery) ? (
                      <Button size="small" variant="tertiary" onClick={() => replay(delivery)} disabled={replayingId === delivery.id}>
                        {replayingId === delivery.id ? "Replaying…" : "Replay"}
                      </Button>
                    ) : (
                      <span className="text-muted">—</span>
                    )}
                  </span>
                </div>
              ))}
            </div>
          )}
        </VStack>
      </Modal.Content>
      <Modal.Footer>
        <HStack>
          <Button variant="tertiary" onClick={load} disabled={loading}>
            Refresh
          </Button>
          <Button variant="tertiary" onClick={props.onClose}>
            Close
          </Button>
        </HStack>
      </Modal.Footer>
    </Modal.Window>
  )
}
