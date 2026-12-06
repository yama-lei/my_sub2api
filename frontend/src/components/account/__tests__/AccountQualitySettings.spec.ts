import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import AccountQualitySettings from '../AccountQualitySettings.vue'
import ProbeModelSelect from '../ProbeModelSelect.vue'
import type { Account } from '@/types'

const { getProbeModelChoices, getModelProbeModels, getQualityMetrics, runModelProbe, listQualityEvents, getIQProbeStatus, getInjectProbeStatus } = vi.hoisted(() => ({
  getInjectProbeStatus: vi.fn(),
  getProbeModelChoices: vi.fn(),
  getModelProbeModels: vi.fn(),
  getQualityMetrics: vi.fn(),
  runModelProbe: vi.fn(),
  listQualityEvents: vi.fn(),
  getIQProbeStatus: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: { accounts: { getProbeModelChoices, getModelProbeModels, getQualityMetrics, runModelProbe, listQualityEvents, getIQProbeStatus, getInjectProbeStatus } }
}))

function pickProbeModel(wrapper: ReturnType<typeof mount>, testId: string, value: string) {
  const select = wrapper
    .findAllComponents(ProbeModelSelect)
    .find(c => c.attributes('data-testid') === testId)
  expect(select, testId).toBeDefined()
  select!.vm.$emit('update:modelValue', value)
}

vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key })
  }
})

const account = (extra: Record<string, unknown> = {}): Account =>
  ({
    id: 24,
    name: 'pool',
    platform: 'openai',
    type: 'apikey',
    extra,
    status: 'active'
  }) as unknown as Account

type Exposed = {
  applyToExtra: (target: Record<string, unknown>) => void
  isDirty: () => boolean
}

const mountSettings = (extra: Record<string, unknown> = {}, poolMode = true) =>
  mount(AccountQualitySettings, {
    props: { account: account(extra), poolMode },
    global: { stubs: { Select: true, Icon: true } }
  })

describe('AccountQualitySettings', () => {
  beforeEach(() => {
    getProbeModelChoices.mockReset().mockResolvedValue({ models: ['gpt-6.2-sol', 'gpt-6.1'], auto: 'gpt-6.2-sol' })
    getModelProbeModels.mockReset().mockResolvedValue(['gpt-5.5', 'gpt-6-sol'])
    getQualityMetrics.mockReset().mockResolvedValue(null)
    runModelProbe.mockReset()
    listQualityEvents.mockReset().mockResolvedValue([])
    getIQProbeStatus.mockReset().mockResolvedValue({ running: false })
    getInjectProbeStatus.mockReset().mockResolvedValue({ running: false })
  })

  it('writes injection probe settings and drops defaults', async () => {
    const wrapper = mountSettings({ inject_probe_enabled: true, inject_probe_interval_hours: 24 })
    await flushPromises()
    expect(wrapper.find('[data-testid="inject-probe-settings"]').exists()).toBe(true)
    pickProbeModel(wrapper, 'inject-probe-model', 'gpt-6.2-sol')
    await flushPromises()
    await wrapper.find('[data-testid="inject-probe-interval"]').setValue('6')
    const target: Record<string, unknown> = { inject_probe_interval_hours: 24 }
    ;(wrapper.vm as unknown as Exposed).applyToExtra(target)
    expect(target).toMatchObject({ inject_probe_enabled: true, inject_probe_model: 'gpt-6.2-sol', inject_probe_interval_hours: 6 })
    expect(listQualityEvents).toHaveBeenCalledWith(24, 'inject', 20)
  })

  it('hides injection settings for OAuth accounts', async () => {
    const wrapper = mount(AccountQualitySettings, {
      props: { account: { ...account(), type: 'oauth' } as Account, poolMode: true },
      global: { stubs: { Select: true, Icon: true } }
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="inject-probe-settings"]').exists()).toBe(false)
  })

  it('writes IQ probe settings without defaults', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    pickProbeModel(wrapper, 'iq-probe-model', 'gpt-6.2-sol')
    await flushPromises()
    await wrapper.get('[data-testid="iq-probe-interval"]').setValue('9999')
    await wrapper.get('[data-testid="iq-probe-concurrency"]').setValue('2')

    const exposed = wrapper.vm as unknown as Exposed
    expect(exposed.isDirty()).toBe(true)
    const target: Record<string, unknown> = {}
    exposed.applyToExtra(target)
    // Default efforts/suites and the API-key default concurrency stay out.
    expect(target).toEqual({ iq_probe_model: 'gpt-6.2-sol', iq_probe_interval_hours: 720 })
  })

  it('checks single and reasoning suites by default and leaves multi-turn off', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    const checked = (suite: string) =>
      (wrapper.get(`[data-testid="iq-probe-settings"] input[type="checkbox"][value="${suite}"]`).element as HTMLInputElement).checked
    expect(checked('single')).toBe(true)
    expect(checked('reasoning')).toBe(true)
    expect(checked('multi_turn')).toBe(false)
  })

  it('saves a multi-model ModelTrace scope and the all-detectable flag', async () => {
    getProbeModelChoices.mockResolvedValue({ models: ['gpt-6.2-sol', 'gpt-6-astra'], auto: 'gpt-6.2-sol', detectable: ['gpt-6.2-sol', 'gpt-6-astra'] })
    const wrapper = mountSettings()
    await flushPromises()
    const options = wrapper.findAll('[data-testid="model-probe-models-option"]')
    expect(options).toHaveLength(2)
    await options[1].setValue(true)

    const exposed = wrapper.vm as unknown as Exposed
    const target: Record<string, unknown> = {}
    exposed.applyToExtra(target)
    expect(target.model_probe_models).toEqual(['gpt-6-astra'])
    expect(target.model_probe_all).toBeUndefined()

    await wrapper.get('[data-testid="model-probe-all"]').setValue(true)
    const all: Record<string, unknown> = {}
    exposed.applyToExtra(all)
    expect(all.model_probe_all).toBe(true)
    expect(all.model_probe_models).toBeUndefined()
  })

  it('leaves an untouched account clean', async () => {
    const wrapper = mountSettings({ pool_mode_note: 'x' })
    await flushPromises()
    const exposed = wrapper.vm as unknown as Exposed
    expect(exposed.isDirty()).toBe(false)
    const target: Record<string, unknown> = { pool_mode_note: 'x' }
    exposed.applyToExtra(target)
    expect(target).toEqual({ pool_mode_note: 'x' })
  })

  it('writes probe settings and clamps numbers', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    pickProbeModel(wrapper, 'model-probe-model', 'gpt-6-sol')
    await flushPromises()
    await wrapper.get('[data-testid="model-probe-interval"]').setValue('5')
    await wrapper.get('[data-testid="model-probe-samples"]').setValue('9')
    await wrapper.get('[data-testid="model-downgrade-reroll-max"]').setValue('4')

    const exposed = wrapper.vm as unknown as Exposed
    expect(exposed.isDirty()).toBe(true)
    const target: Record<string, unknown> = {}
    exposed.applyToExtra(target)
    expect(target).toEqual({
      model_probe_model: 'gpt-6-sol',
      model_probe_interval_minutes: 30,
      model_probe_samples: 5,
      model_downgrade_reroll_max: 4
    })
  })

  it('removes keys reset back to defaults', async () => {
    const wrapper = mountSettings({ model_probe_enabled: true, model_probe_samples: 4, model_downgrade_guard: 'failover' })
    await flushPromises()
    await wrapper.get('[data-testid="model-probe-samples"]').setValue('3')

    const target: Record<string, unknown> = { model_probe_enabled: true, model_probe_samples: 4, model_downgrade_guard: 'failover' }
    ;(wrapper.vm as unknown as Exposed).applyToExtra(target)
    expect(target).toEqual({ model_probe_enabled: true, model_downgrade_guard: 'failover' })
  })

  it('hides the downgrade guard for non API-key OpenAI accounts', async () => {
    const wrapper = mount(AccountQualitySettings, {
      props: { account: { ...account(), type: 'oauth' } as Account, poolMode: false },
      global: { stubs: { Select: true, Icon: true } }
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="model-downgrade-guard-mode"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="model-probe-enabled"]').exists()).toBe(true)
  })

  it('runs a probe with the form models and shows the verdict', async () => {
    runModelProbe.mockResolvedValue({
      id: 1,
      account_id: 24,
      kind: 'probe',
      requested_model: 'gpt-6-sol',
      observed_model: 'gpt-6-sol',
      verdict: 'fail',
      created_at: '2026-10-30T00:00:00Z',
      detail: { expected_model: 'gpt-6-sol', expected_probability: 0.02, top: [{ model: 'gpt-5.6-luna', probability: 0.97 }] }
    })
    const wrapper = mountSettings({ model_probe_model: 'gpt-6-sol' })
    await flushPromises()
    await wrapper.get('[data-testid="model-probe-run"]').trigger('click')
    await flushPromises()

    expect(runModelProbe).toHaveBeenCalledWith(24, 'gpt-6-sol', '')
    const latest = wrapper.get('[data-testid="model-probe-latest"]').text()
    expect(latest).toContain('gpt-5.6-luna 97.0%')
    expect(latest).toContain('admin.accounts.quality.verdicts.fail')
  })
  it('keeps every dynamic load default valid under native number step validation', async () => {
    const wrapper = mountSettings({})
    await flushPromises()
    await wrapper.get('[data-testid="dynamic-load-enabled"]').trigger('click')
    const inputs = wrapper.findAll('input[data-testid^="dynamic-load-"][type="number"]')
    expect(inputs.length).toBe(5)
    for (const input of inputs) {
      const el = input.element as HTMLInputElement
      const min = Number(el.min)
      const step = Number(el.step)
      const value = Number(el.placeholder)
      expect((value - min) % step, `${el.dataset.testid} default ${value} off grid min ${min} step ${step}`).toBe(0)
    }
  })

  it('writes dynamic load factor settings as ratios and omits defaults', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    await wrapper.get('[data-testid="dynamic-load-enabled"]').trigger('click')
    await wrapper.get('[data-testid="dynamic-load-ttftBad"]').setValue('20000')
    await wrapper.get('[data-testid="dynamic-load-stickyEscape"]').setValue('0')
    await wrapper.get('[data-testid="dynamic-load-minRatio"]').setValue('25')

    const exposed = wrapper.vm as unknown as Exposed
    expect(exposed.isDirty()).toBe(true)
    const target: Record<string, unknown> = {}
    exposed.applyToExtra(target)
    expect(target).toEqual({
      dynamic_load_factor_enabled: true,
      dynamic_load_factor_ttft_bad_ms: 20000,
      dynamic_load_factor_sticky_escape_health: 0,
      dynamic_load_factor_min_ratio: 0.25
    })
  })

  it('reads stored dynamic load ratios and disabling keeps thresholds', async () => {
    const stored = { dynamic_load_factor_enabled: true, dynamic_load_factor_min_ratio: 0.5 }
    const wrapper = mountSettings(stored)
    await flushPromises()
    const exposed = wrapper.vm as unknown as Exposed
    expect(exposed.isDirty()).toBe(false)
    expect((wrapper.get('[data-testid="dynamic-load-minRatio"]').element as HTMLInputElement).value).toBe('50')

    await wrapper.get('[data-testid="dynamic-load-enabled"]').trigger('click')
    const target: Record<string, unknown> = { ...stored }
    exposed.applyToExtra(target)
    expect(target).toEqual({ dynamic_load_factor_min_ratio: 0.5 })
  })
})
