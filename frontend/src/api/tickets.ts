import { apiClient } from './client'
import type { BasePaginationResponse } from '@/types'

export const categories = ['api', 'billing', 'account', 'other'] as const
export const statuses = ['pending', 'replied', 'closed'] as const
export interface TicketForm {
  title: string
  category: typeof categories[number]
  request_id: string
  body: string
}
export interface Ticket extends Omit<TicketForm, 'body'> {
  id: number
  user_id: number
  email?: string
  status: typeof statuses[number]
  created_at: string
  updated_at: string
  messages?: { id: number; from_staff: boolean; body: string; created_at: string }[]
}
export type TicketAction = 'reply' | 'close' | 'reopen'

export function ticketAPI(staff: boolean) {
  const path = staff ? '/admin/tickets' : '/tickets'
  return {
    async list(page: number, status: string, q: string) {
      return (await apiClient.get<BasePaginationResponse<Ticket>>(path, { params: { page, page_size: 15, status, q } })).data
    },
    async detail(id: number) {
      return (await apiClient.get<Ticket>(`${path}/${id}`)).data
    },
    async create(input: TicketForm) {
      return (await apiClient.post<{ id: number }>('/tickets', input)).data
    },
    async update(id: number, action: TicketAction, body = '') {
      await apiClient.post(`${path}/${id}/${action}`, { body })
    }
  }
}
