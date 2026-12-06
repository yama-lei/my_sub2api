import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import AccountQualitySettingsModal from '../AccountQualitySettingsModal.vue'
import type { Account } from '@/types'

const { update, showSuccess, showError } = vi.hoisted(() => ({
  update: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { update } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const isDirty = vi.fn()
const applyToExtra = vi.fn()

const AccountQualitySettingsStub = {
  name: 'AccountQualitySettings',
  setup(_: unknown, { expose }: { expose: (v: unknown) => void }) {
    expose({ isDirty, applyToExtra })
    return () => null
  }
}
const BaseDialogStub = {
  props: ['show', 'title'],
  template: '<div v-if="show"><h2>{{ title }}</h2><slot /><slot name="footer" /></div>'
}

const account = { id: 5, name: 'relay-a', platform: 'openai', type: 'apikey', credentials: {}, extra: { keep: 1 } } as unknown as Account

function mountModal() {
  return mount(AccountQualitySettingsModal, {
    props: { show: true, account },
    global: { stubs: { AccountQualitySettings: AccountQualitySettingsStub, BaseDialog: BaseDialogStub } }
  })
}

describe('AccountQualitySettingsModal', () => {
  beforeEach(() => {
    update.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
    isDirty.mockReset().mockReturnValue(true)
    applyToExtra.mockReset().mockImplementation((extra: Record<string, unknown>) => {
      extra.model_probe_enabled = true
    })
  })

  it('shows only the check settings and saves just the extra', async () => {
    const updated = { ...account, extra: { keep: 1, model_probe_enabled: true } }
    update.mockResolvedValue(updated)
    const wrapper = mountModal()

    expect(wrapper.text()).toContain('admin.accounts.modelCheck.settingsTitle')
    await wrapper.get('[data-testid="quality-settings-save"]').trigger('click')
    await flushPromises()

    expect(update).toHaveBeenCalledWith(5, { extra: { keep: 1, model_probe_enabled: true } })
    expect(wrapper.emitted('updated')?.[0]).toEqual([updated])
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('closes without a request when nothing changed', async () => {
    isDirty.mockReturnValue(false)
    const wrapper = mountModal()
    await wrapper.get('[data-testid="quality-settings-save"]').trigger('click')
    await flushPromises()

    expect(update).not.toHaveBeenCalled()
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('stays open and reports the error when saving fails', async () => {
    update.mockRejectedValue(new Error('nope'))
    const wrapper = mountModal()
    await wrapper.get('[data-testid="quality-settings-save"]').trigger('click')
    await flushPromises()

    expect(showError).toHaveBeenCalled()
    expect(wrapper.emitted('close')).toBeUndefined()
  })
})
