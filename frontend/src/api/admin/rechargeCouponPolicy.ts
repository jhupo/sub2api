import { apiClient } from '../client'
import type { MailPacing } from './announcementMail'

export interface CouponPolicy extends MailPacing {
  signup_enabled: boolean
  signup_percent: number
  signup_days: number
  inactive_enabled: boolean
  inactive_days: number
  inactive_percent: number
  inactive_valid_days: number
  issue_email: boolean
  expiry_email: boolean
}

const path = '/admin/settings/recharge-coupon-policy'
export const couponPolicy = {
  async get() {
    return (await apiClient.get<CouponPolicy>(path)).data
  },
  async save(value: CouponPolicy) {
    return (await apiClient.put<CouponPolicy>(path, value)).data
  }
}
