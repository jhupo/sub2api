import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/announcementMail'
import AnnouncementMailJobs from '../AnnouncementMailJobs.vue'

const api = vi.hoisted(() => ({ jobs: vi.fn(), control: vi.fn(), recipients: vi.fn() }))
vi.mock('@/api/admin/announcementMail', () => ({ announcementMail: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))

async function open(overrides = {}) {
  const job = {
    id: 2, audience: 'all', status: 'cancelled', scheduled_at: '2026-06-01T08:00:00Z',
    total: 746, sent: 531, failed: 36, skipped: 0, uncertain: 0, per_minute: 30, ...overrides
  }
  api.jobs.mockResolvedValue({ items: [job], pages: 1 })
  const wrapper = mount(AnnouncementMailJobs, {
    global: {
      plugins: [createI18n({
        legacy: false, locale: 'zh', messages: { zh: { announcementMail: zh,
          common: { refresh: '刷新', close: '关闭', loading: '加载中', cancel: '取消', success: '成功' } } }
      })],
      stubs: { BaseDialog: { template: '<section><slot/></section>' }, Icon: true }
    }
  })
  await flushPromises()
  const button = (text: string) => wrapper.findAll('button').find(b => b.text() === text)!
  return { wrapper, button }
}

describe('AnnouncementMailJobs', () => {
  beforeEach(() => { vi.clearAllMocks() })

  it('inspects the failed list and confirms only the chosen recipients with updated pacing', async () => {
    api.recipients.mockResolvedValue({ items: [{ user_id: 24, email: 'demo@example.org', attempts: 1 }], total: 36, pages: 4, page: 1 })
    const { wrapper, button } = await open()
    await button('失败 36').trigger('click')
    await flushPromises()
    expect(api.recipients).toHaveBeenCalledWith(2, 'failed', 1)
    expect(wrapper.text()).toContain('demo@example.org')
    await button(zh.continue_pending).trigger('click')
    expect(wrapper.get('form').text()).toContain('确认发送 179 封')
    await button(zh.recover).trigger('click')
    expect(wrapper.get('form').text()).toContain('确认发送 215 封')
    expect(api.control).not.toHaveBeenCalled()
    const [interval, size, pause] = wrapper.findAll('form input')
    await interval.setValue('')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    await interval.setValue(15)
    await size.setValue(10)
    await pause.setValue(300)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.control).toHaveBeenCalledTimes(1)
    expect(api.control).toHaveBeenCalledWith(2, 'recover', {
      interval_seconds: 15, batch_size: 10, batch_pause_seconds: 300
    })
    expect(wrapper.find('form').exists()).toBe(false)
    wrapper.unmount()
  })

  it('reports an entirely failed task and explains channel cooldowns', async () => {
    const failed = await open({ status: 'completed', total: 1, sent: 0, failed: 1,
      last_error: 'mail_recipient', last_channel: 'Backup', last_stage: 'rcpt', last_code: 550 })
    expect(failed.wrapper.text()).toContain(zh.deliveryFailed)
    expect(failed.wrapper.text()).toContain('Backup · 收件人 · SMTP 550')
    failed.wrapper.unmount()
    const waiting = await open({ status: 'running', channel_wait_until: new Date(Date.now() + 60000).toISOString() })
    expect(waiting.wrapper.text()).toContain(zh.waitingChannel)
    expect(waiting.wrapper.text()).toContain(zh.waitingHint)
    waiting.wrapper.unmount()
  })

  it('keeps uncertain and skipped recipients out of recovery and blocks recovery in flight', async () => {
    const { wrapper, button } = await open({ uncertain: 3, skipped: 7 })
    await button(zh.recover).trigger('click')
    expect(wrapper.get('form').text()).toContain('确认发送 205 封')
    await button(zh.continue_pending).trigger('click')
    expect(wrapper.get('form').text()).toContain('确认发送 169 封')
    await wrapper.get('form [role="switch"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.control).toHaveBeenCalledTimes(1)
    expect(api.control).toHaveBeenCalledWith(2, 'continue_pending', {
      interval_seconds: 10, batch_size: 0, batch_pause_seconds: 0
    })
    wrapper.unmount()
    const busy = await open({ in_flight: true })
    expect(busy.wrapper.text()).not.toContain(zh.recover)
    expect(busy.wrapper.text()).not.toContain(zh.continue_pending)
    busy.wrapper.unmount()
  })
})
