import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ProbeModelSelect from '../ProbeModelSelect.vue'
import Select from '@/components/common/Select.vue'

const { getProbeModelChoices } = vi.hoisted(() => ({ getProbeModelChoices: vi.fn() }))

vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { getProbeModelChoices } } }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, string>) =>
      params?.model ? `${key}:${params.model}` : key
  })
}))

function optionsOf(wrapper: ReturnType<typeof mount>) {
  return wrapper.getComponent(Select).props('options') as Array<{ value: string; label: string }>
}

describe('ProbeModelSelect', () => {
  beforeEach(() => {
    getProbeModelChoices.mockReset()
  })

  it('offers auto first, labelled with the model it would pick, then the account models', async () => {
    getProbeModelChoices.mockResolvedValue({ models: ['gpt-6.2-sol', 'gpt-6.1'], auto: 'gpt-6.2-sol' })
    const wrapper = mount(ProbeModelSelect, { props: { accountId: 7, modelValue: '' } })
    await flushPromises()

    expect(getProbeModelChoices).toHaveBeenCalledWith(7)
    expect(optionsOf(wrapper)).toEqual([
      { value: '', label: 'admin.accounts.quality.modelAuto:gpt-6.2-sol' },
      { value: 'gpt-6.2-sol', label: 'gpt-6.2-sol' },
      { value: 'gpt-6.1', label: 'gpt-6.1' }
    ])
  })

  it('keeps a saved model selectable when the account no longer lists it', async () => {
    getProbeModelChoices.mockResolvedValue({ models: ['gpt-6.2-sol'], auto: 'gpt-6.2-sol' })
    const wrapper = mount(ProbeModelSelect, { props: { accountId: 7, modelValue: 'gpt-5.0' } })
    await flushPromises()

    expect(optionsOf(wrapper).map(o => o.value)).toEqual(['', 'gpt-5.0', 'gpt-6.2-sol'])
  })

  it('says there is nothing to pick when the lookup fails, and still lets the user continue', async () => {
    getProbeModelChoices.mockImplementation(async () => { throw new Error('boom') })
    const wrapper = mount(ProbeModelSelect, { props: { accountId: 7, modelValue: '' } })
    await flushPromises()

    expect(optionsOf(wrapper)).toEqual([{ value: '', label: 'admin.accounts.quality.modelAutoNone' }])
  })

  it('emits the chosen model, and an empty string for auto', async () => {
    getProbeModelChoices.mockResolvedValue({ models: ['gpt-6.2-sol'], auto: 'gpt-6.2-sol' })
    const wrapper = mount(ProbeModelSelect, { props: { accountId: 7, modelValue: '' } })
    await flushPromises()

    wrapper.getComponent(Select).vm.$emit('update:modelValue', 'gpt-6.2-sol')
    wrapper.getComponent(Select).vm.$emit('update:modelValue', null)
    expect(wrapper.emitted('update:modelValue')).toEqual([['gpt-6.2-sol'], ['']])
  })
})
