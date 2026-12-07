import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import UserRechargeBonusDialog from '../UserRechargeBonusDialog.vue'

const issue = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { issueRechargeBonus: issue } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function open(selectedIds: number[]) {
  return mount(UserRechargeBonusDialog, {
    props: { selectedIds },
    global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' } } },
  })
}

describe('recharge bonus issuance', () => {
  beforeEach(() => { issue.mockReset().mockResolvedValue({ data: { recipients: 2 } }) })

  it('submits the selected users and the local deadline as an instant', async () => {
    const wrapper = open([4, 7])
    const deadline = '2099-01-01T12:30'
    await wrapper.get('input[type=datetime-local]').setValue(deadline)
    await wrapper.findAll('input[type=number]')[0].setValue('3')
    await wrapper.findAll('input[type=number]')[1].setValue('15')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(issue).toHaveBeenCalledWith({
      user_ids: [4, 7], all_users: false, percent: 15, uses: 3,
      expires_at: new Date(deadline).toISOString(),
    }, expect.any(String))
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('requires choosing site-wide issuance when no users were selected', async () => {
    const wrapper = open([])
    await wrapper.get('input[type=datetime-local]').setValue('2099-01-01T12:30')
    await wrapper.get('form').trigger('submit')
    expect(issue).not.toHaveBeenCalled()
    await wrapper.get('input[value=all]').setValue(true)
    await wrapper.get('form').trigger('submit')
    expect(issue).toHaveBeenCalledWith(expect.objectContaining({ all_users: true, user_ids: [] }), expect.any(String))
  })
})
