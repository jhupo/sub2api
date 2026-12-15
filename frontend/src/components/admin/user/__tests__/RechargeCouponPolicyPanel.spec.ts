import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/announcementMail'
import RechargeCouponPolicyPanel from '../RechargeCouponPolicyPanel.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), save: vi.fn() }))
vi.mock('@/api/admin/rechargeCouponPolicy', () => ({ couponPolicy: api }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))

const defaults = {
  signup_enabled: false, signup_percent: 10, signup_days: 7, inactive_enabled: false,
  inactive_days: 30, inactive_percent: 15, inactive_valid_days: 7, issue_email: false,
  expiry_email: false, interval_seconds: 10, batch_size: 20, batch_pause_seconds: 120
}
async function open() {
  const wrapper = mount(RechargeCouponPolicyPanel, {
    global: { plugins: [createI18n({
      legacy: false, locale: 'zh', messages: { zh: { announcementMail: zh, common: { loading: '加载中', saving: '保存中' },
        admin: { settings: { tabs: { email: '邮件设置' } } } } }
    })] }
  })
  await flushPromises()
  return wrapper
}

describe('RechargeCouponPolicyPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.get.mockResolvedValue({ ...defaults })
    api.save.mockImplementation(async value => ({ ...value }))
  })
  afterEach(() => { vi.restoreAllMocks() })

  it('confirms existing-user actions and saves distinct rewards, notifications and pacing', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const wrapper = await open()
    const toggles = wrapper.findAll('[role="switch"]')
    expect(toggles).toHaveLength(4)
    for (const toggle of toggles) {
      expect(toggle.attributes('aria-checked')).toBe('false')
      await toggle.trigger('click')
    }
    const inputs = wrapper.findAll('input')
    const values = [12, 3, 45, 17, 9, 8, 15, 90]
    expect(inputs).toHaveLength(values.length)
    for (const [i, value] of values.entries()) await inputs[i].setValue(value)
    const save = wrapper.get('button.btn-primary')
    await save.trigger('click')
    expect(confirm).toHaveBeenCalledWith(zh.policyConfirm)
    expect(api.save).not.toHaveBeenCalled()
    await save.trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledTimes(1)
    expect(api.save).toHaveBeenCalledWith({
      signup_enabled: true, signup_percent: 12, signup_days: 3,
      inactive_enabled: true, inactive_days: 45, inactive_percent: 17, inactive_valid_days: 9,
      issue_email: true, expiry_email: true, interval_seconds: 8, batch_size: 15, batch_pause_seconds: 90
    })
    expect(save.attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('allows signup coupons independently of mail and rejects invalid durations', async () => {
    const wrapper = await open()
    await wrapper.get('[role="switch"]').trigger('click')
    const days = wrapper.findAll('input')[1]
    const save = wrapper.get('button.btn-primary')
    await days.setValue(0)
    expect(save.attributes('disabled')).toBeDefined()
    await days.setValue(1)
    await save.trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledTimes(1)
    expect(api.save).toHaveBeenCalledWith({ ...defaults, signup_enabled: true, signup_days: 1 })
    wrapper.unmount()
  })
})
