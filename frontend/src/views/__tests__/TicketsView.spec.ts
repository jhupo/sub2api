import { describe, expect, it, beforeEach, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TicketsView from '../TicketsView.vue'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/format', () => ({ formatDateTimeToMinute: (value: string) => value }))
vi.mock('@/api/client', () => ({ apiClient: { get, post } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: { new: '1' } }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { props: ['show'], template: '<section v-if="show"><slot /><slot name="footer" /></section>' }
}))

const item = {
  id: 5, user_id: 42, title: 'Check my request', request_id: 'req-123',
  email: 'example@example.org', category: 'api', status: 'pending', updated_at: '2026-01-01T12:00:00Z'
}

describe('Support tickets', () => {
  beforeEach(() => {
    get.mockReset().mockImplementation(async (path: string) => ({
      data: path.endsWith('/5') ? { ...item, messages: [] } : { pages: 1, items: [item] }
    }))
    post.mockReset().mockResolvedValue({ data: { id: 5 } })
  })

  it('opens the form from the guide and sends only a valid user ticket', async () => {
    const view = mount(TicketsView, { props: { staff: false } })
    await flushPromises()
    expect(view.text()).not.toContain(item.email)
    const form = view.get('#new-ticket')
    await form.trigger('submit')
    expect(post).not.toHaveBeenCalled()
    await form.get('input').setValue(item.title)
    await form.get('textarea').setValue('Error detail')
    await form.trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/tickets', { title: item.title, request_id: '', category: 'api', body: 'Error detail' })
    expect(get).toHaveBeenCalledWith('/tickets/5')
    expect(view.find('#new-ticket').exists()).toBe(false)
    view.unmount()
  })

  it('uses staff-only routes to read and reply without showing a create form', async () => {
    const view = mount(TicketsView, { props: { staff: true } })
    await flushPromises()
    expect(view.find('#new-ticket').exists()).toBe(false)
    expect(view.text()).toContain(item.email)
    await view.findAll('button').find(button => button.text().includes(item.title))!.trigger('click')
    await flushPromises()
    expect(get).toHaveBeenCalledWith('/admin/tickets/5')
    await view.get('textarea').setValue('Please try again.')
    await view.findAll('button').find(button => button.text() === 'tickets.send')!.trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/admin/tickets/5/reply', { body: 'Please try again.' })
    view.unmount()
  })
})
