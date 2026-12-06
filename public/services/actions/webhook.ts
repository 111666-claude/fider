import { http, Result, StringObject } from "@fider/services"
import { WebhookData, WebhookDelivery, WebhookPreviewResult, WebhookTriggerResult, WebhookType } from "@fider/models"

export const createWebhook = async (data: WebhookData): Promise<Result<{ id: number }>> => {
  return await http.post(`/_api/admin/webhook`, data)
}

export const updateWebhook = async (id: number, data: WebhookData): Promise<Result> => {
  return await http.put(`/_api/admin/webhook/${id}`, data)
}

export const deleteWebhook = async (id: number): Promise<Result> => {
  return await http.delete(`/_api/admin/webhook/${id}`)
}

export const testWebhook = async (id: number): Promise<Result<WebhookTriggerResult>> => {
  return await http.post(`/_api/admin/webhook/test/${id}`)
}

export const previewWebhook = async (type: WebhookType, url: string, content: string): Promise<Result<WebhookPreviewResult>> => {
  return await http.post("/_api/admin/webhook/preview", { type, url, content })
}

export const getWebhookHelp = async (type: WebhookType): Promise<Result<StringObject>> => {
  return await http.get(`/_api/admin/webhook/props/${type}`)
}

export const listWebhookDeliveries = async (id: number): Promise<Result<WebhookDelivery[]>> => {
  const result = await http.get<{ deliveries: WebhookDelivery[] }>(`/_api/admin/webhook/deliveries/${id}`)
  return {
    ok: result.ok,
    data: result.ok ? result.data.deliveries : [],
    error: result.error,
  }
}

export const replayWebhookDelivery = async (webhookId: number, deliveryId: number): Promise<Result<WebhookDelivery>> => {
  return await http.post(`/_api/admin/webhook/replay/${webhookId}/${deliveryId}`)
}
