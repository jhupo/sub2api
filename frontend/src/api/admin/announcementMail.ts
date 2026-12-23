import { apiClient } from '../client'
import type { BasePaginationResponse } from '@/types'

export const mailAudiences = ['all', 'balance', 'subscribed', 'active7', 'active30', 'active90', 'selected'] as const
export type MailAudience = typeof mailAudiences[number]
export type MailAction = 'pause' | 'resume' | 'cancel' | 'retry' | 'retry_uncertain' | 'recover' | 'continue_pending'

export interface MailContent {
  subject: string
  body: string
  new_url: string
  api_url: string
}

export interface MailPacing {
  interval_seconds: number
  batch_size: number
  batch_pause_seconds: number
}

export interface MailRecipient {
  channel?: string
  reason?: string
  stage?: string
  code?: number
  user_id: number
  email: string
  status: string
  attempts: number
}

export interface MailRequest extends MailContent, MailPacing {
  audience: MailAudience
  user_ids?: number[]
  announcement_id?: number
  unread_only: boolean
  per_minute: number
  scheduled_at?: string
}

export interface MailPreview {
  subject: string
  html: string
}

export interface MailReview extends MailPreview {
  total: number
  request_id: string
  fingerprint: string
  smtp_ready: boolean
}

export interface MailJob extends MailPacing {
  next_send_at: string
  coupon_event?: string
  id: number
  subject: string
  audience: MailAudience
  unread_only: boolean
  announcement_id: number
  scheduled_at: string
  per_minute: number
  status: 'running' | 'paused' | 'scheduled' | 'completed' | 'cancelled'
  total: number
  sent: number
  failed: number
  skipped: number
  uncertain: number
  last_error: string
  last_channel?: string
  last_code?: number
  last_stage?: string
  channel_wait_until?: string
  in_flight: boolean
}

const path = '/admin/announcements/mail'

export const announcementMail = {
  async preview(message: MailContent, signal: AbortSignal) {
    return (await apiClient.post<MailPreview>(path + '/preview', message, { signal })).data
  },
  async review(request: MailRequest) {
    return (await apiClient.post<MailReview>(path + '/review', request, { timeout: 90000 })).data
  },
  async test(message: MailContent, address: string) {
    await apiClient.post(path + '/test', { ...message, address }, { timeout: 60000 })
  },
  async submit(request: MailRequest, review: MailReview) {
    const { request_id, fingerprint } = review
    return (await apiClient.post<{ id: number }>(path + '/jobs', { ...request, request_id, fingerprint }, { timeout: 90000 })).data
  },
  async jobs(page: number) {
    return (await apiClient.get<BasePaginationResponse<MailJob>>(path + '/jobs', { params: { page, page_size: 8 } })).data
  },
  async recipients(id: number, status: string, page: number) {
    return (await apiClient.get<BasePaginationResponse<MailRecipient>>(`${path}/jobs/${id}/recipients`, {
      params: { status, page, page_size: 10 }
    })).data
  },
  async control(id: number, action: MailAction, pacing?: MailPacing) {
    await apiClient.post(`${path}/jobs/${id}/${action}`, { pacing })
  }
}
