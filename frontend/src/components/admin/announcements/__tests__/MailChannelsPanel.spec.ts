import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/announcementMail'
import MailChannelsPanel from '../MailChannelsPanel.vue'

const api = vi.hoisted(() => ({ list: vi.fn(), save: vi.fn(), test: vi.fn(), remove: vi.fn() }))
vi.mock('@/api/admin/mailChannels', () => ({ mailChannels: api }))

const channel = {
  id: 2, revision: 1, name: 'Backup', host: 'smtp.example.org', port: 465, enabled: true,
  username: 'sender', from_email: 'sender@example.org', from_name: '', min_interval: 30,
  configured: true, sent: 0, use_tls: true
}

async function open() {
  api.list.mockResolvedValue([{ ...channel, id: 1, name: 'System' }, channel])
  const wrapper = mount(MailChannelsPanel, {
    props: { persistentKey: false },
    global: {
      plugins: [createI18n({
        legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false,
        messages: { zh: { announcementMail: zh, common: { edit: '编辑', delete: '删除' } } }
      })],
      stubs: { Icon: true }
    }
  })
  await flushPromises()
  const button = (text: string) => wrapper.findAll('button').filter(b => b.text() === text).at(-1)!
  return { wrapper, button }
}

describe('Bulk SMTP channels', () => {
  beforeEach(() => vi.clearAllMocks())

  it('keeps system credentials separate and requires a new secret if a saved host changes', async () => {
    const { wrapper, button } = await open()
    expect(wrapper.text()).toContain(zh.keyNotice)
    await wrapper.setProps({ persistentKey: true })
    expect(wrapper.text()).not.toContain(zh.keyNotice)
    expect(wrapper.findAll('button').filter(b => b.text() === '删除')).toHaveLength(1)
    await button('编辑').trigger('click')
    const secret = wrapper.get<HTMLInputElement>('input[type="password"]')
    expect(secret.element.value).toBe('')
    expect(button(zh.saveChannel).attributes('disabled')).toBeUndefined()
    await wrapper.get('input[placeholder="smtp.example.com"]').setValue('smtp2.example.org')
    expect(button(zh.saveChannel).attributes('disabled')).toBeDefined()
    await secret.setValue('dummy')
    await button(zh.saveChannel).trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith(expect.objectContaining({ id: 2, host: 'smtp2.example.org' }), 'dummy')
    expect(wrapper.find('fieldset').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows SMTP authentication failures separately from a successful connection', async () => {
    const { wrapper, button } = await open()
    api.test.mockResolvedValueOnce({ stage: 'auth', code: 535, reason: 'mail_auth' }).mockResolvedValueOnce({})
    await button(zh.testChannel).trigger('click')
    await flushPromises()
    expect(api.test).toHaveBeenCalledWith(2)
    expect(wrapper.text()).toContain('登录认证 · SMTP 535')
    expect(wrapper.text()).not.toContain(zh.testPassed)
    await button(zh.testChannel).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain(zh.testPassed)
    expect(wrapper.text()).not.toContain('SMTP 535')
    wrapper.unmount()
  })
})
