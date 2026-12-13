import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { Announcement } from '@/types'
import zh from '@/i18n/locales/zh/announcementMail'
import AnnouncementMailDialog from '../AnnouncementMailDialog.vue'

const { api, list, showError } = vi.hoisted(() => ({
  api: { preview: vi.fn(), review: vi.fn(), submit: vi.fn(), test: vi.fn() },
  list: vi.fn(), showError: vi.fn()
}))

vi.mock('@/api/admin/announcementMail', () => ({
  announcementMail: api, mailAudiences: ['all', 'selected']
}))
vi.mock('@/api/admin', () => ({ adminAPI: { users: { list } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))

const source = {
  id: 10, title: 'Test', content: '**Hello**', status: 'active'
} as Announcement
const review = { subject: 'Test', html: '<p>Hello</p>', total: 2, smtp_ready: true, fingerprint: 'f', request_id: 'r' }
function open(announcement: Announcement | null = source) {
  return mount(AnnouncementMailDialog, {
    props: { source: announcement, defaultUnread: !!announcement },
    global: {
      plugins: [createI18n({
        locale: 'zh', legacy: false, messages: { zh: { announcementMail: zh, admin: { settings: { tabs: { email: '邮件设置' } } }, common: { cancel: '取消', loading: '加载中' } } }
      })],
      stubs: { BaseDialog: { template: '<section><slot/><footer><slot name="footer"/></footer></section>' }, Icon: true }
    }
  })
}

describe('AnnouncementMailDialog', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    api.preview.mockResolvedValue(review)
    api.review.mockResolvedValue(review)
    api.submit.mockResolvedValue({ id: 42 })
  })
  afterEach(() => vi.useRealTimers())

  it('preserves announcement targeting and only submits after a separate confirmation', async () => {
    const wrapper = open()
    expect(wrapper.get('input[type=checkbox]').element).toHaveProperty('checked', true)
    await wrapper.get('#mail-editor').trigger('submit')
    await flushPromises()
    expect(api.review).toHaveBeenCalledWith(expect.objectContaining({ announcement_id: 10, unread_only: true }))
    expect(api.submit).not.toHaveBeenCalled()
    expect(wrapper.get('footer .btn-primary').text()).toContain('2 人')
    await wrapper.get('footer .btn-primary').trigger('click')
    await flushPromises()
    expect(api.submit).toHaveBeenCalledWith(api.review.mock.calls[0][0], review)
    expect(wrapper.emitted('created')).toHaveLength(1)
    wrapper.unmount()
  })

  it('never falls back to a broadcast when a selected user is removed or SMTP is missing', async () => {
    list.mockResolvedValue({ items: [{ id: 7, email: 'user@example.org' }] })
    api.review.mockResolvedValueOnce({ ...review, total: 1, smtp_ready: false })
    const wrapper = open()
    await wrapper.get('#mail-to').setValue('selected')
    const next = () => wrapper.get('footer .btn-primary')
    expect(next().attributes('disabled')).toBeDefined()
    await wrapper.get('input[type=search]').setValue('user')
    await vi.advanceTimersByTimeAsync(300)
    await wrapper.get('button.text-left').trigger('click')
    expect(next().attributes('disabled')).toBeUndefined()
    await wrapper.get('button.max-w-full').trigger('click')
    expect(next().attributes('disabled')).toBeDefined()
    await wrapper.get('button.text-left').trigger('click')
    await wrapper.get('#mail-editor').trigger('submit')
    await flushPromises()
    expect(api.review).toHaveBeenCalledWith(expect.objectContaining({ audience: 'selected', user_ids: [7] }))
    expect(next().attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain(zh.missing)
    expect(wrapper.get('a').attributes('href')).toBe('/admin/settings#email')
    expect(api.submit).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('renders the migration template and isolates the test recipient from the audience', async () => {
    const wrapper = open(null)
    await wrapper.get('button.chip').trigger('click')
    const urls = wrapper.findAll('[type=url]')
    await urls[0].setValue('https://new.example.org')
    await urls[1].setValue('https://api.example.org/v1')
    await vi.advanceTimersByTimeAsync(400)
    await wrapper.get('#mail-test').setValue('test@example.org')
    await wrapper.get('aside form').trigger('submit')
    await flushPromises()
    expect(api.test).toHaveBeenCalledWith(expect.objectContaining({
      subject: expect.stringContaining('{{site_name}}'), body: expect.stringContaining('{{username}}'),
      new_url: 'https://new.example.org', api_url: 'https://api.example.org/v1'
    }), 'test@example.org')
    expect(api.submit).not.toHaveBeenCalled()
    expect(api.review).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
