import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ModelTraceHistory from '../ModelTraceHistory.vue'

const { listQualityEvents } = vi.hoisted(() => ({ listQualityEvents: vi.fn() }))

vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { listQualityEvents } } }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    locale: { value: 'en' },
    t: (key: string, params?: unknown) => (typeof params === 'object' && params ? `${key}:${JSON.stringify(params)}` : key)
  })
}))

const ev = (id: number, verdict: string, detail: Record<string, unknown> = {}) => ({
  id,
  account_id: 3,
  kind: 'probe',
  requested_model: 'gpt-6.2-sol',
  observed_model: '',
  verdict,
  created_at: '2026-12-06T10:00:00Z',
  detail
})

describe('ModelTraceHistory', () => {
  beforeEach(() => {
    listQualityEvents.mockReset()
  })

  it('loads the account probes and counts verdicts', async () => {
    listQualityEvents.mockResolvedValue([ev(3, 'pass'), ev(2, 'fail'), ev(1, 'error')])
    const wrapper = mount(ModelTraceHistory, { props: { accountId: 3 } })
    await flushPromises()

    expect(listQualityEvents).toHaveBeenCalledWith(3, 'probe', 20)
    expect(wrapper.get('[data-testid="model-probe-history-summary"]').text()).toContain('"pass":1,"fail":1,"other":1')
    expect(wrapper.findAll('[data-testid="model-probe-history-strip"] span')).toHaveLength(3)
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
  })

  it('shows candidate probabilities when a row is expanded', async () => {
    listQualityEvents.mockResolvedValue([
      ev(1, 'fail', {
        top: [
          { model: 'gpt-5-mini', probability: 0.8 },
          { model: 'gpt-6.2-sol', probability: 0.1 }
        ],
        expected_model: 'gpt-6.2-sol',
        expected_probability: 0.1,
        samples: [{}, {}, {}],
        used_outputs: 3
      })
    ])
    const wrapper = mount(ModelTraceHistory, { props: { accountId: 3 } })
    await flushPromises()

    const row = wrapper.get('tbody tr')
    expect(row.text()).toContain('gpt-5-mini 80.0%')
    expect(row.text()).toContain('3/3')
    await row.trigger('click')
    expect(wrapper.text()).toContain('10.0%')
    expect(wrapper.text()).toContain('admin.accounts.quality.probeExpectedModel')
  })

  it('reloads when the refresh key changes and says so when empty', async () => {
    listQualityEvents.mockResolvedValue([])
    const wrapper = mount(ModelTraceHistory, { props: { accountId: 3, refreshKey: 1 } })
    await flushPromises()
    expect(wrapper.text()).toContain('admin.accounts.quality.history.empty')

    await wrapper.setProps({ refreshKey: 2 })
    await flushPromises()
    expect(listQualityEvents).toHaveBeenCalledTimes(2)
  })

  it('shows the token cost of an expanded probe', async () => {
    listQualityEvents.mockResolvedValue([
      ev(1, 'pass', { usage: { input_tokens: 4500, cached_tokens: 0, output_tokens: 900, reasoning_tokens: 300 } })
    ])
    const wrapper = mount(ModelTraceHistory, { props: { accountId: 3 } })
    await flushPromises()
    await wrapper.get('tbody tr').trigger('click')
    expect(wrapper.get('[data-testid="trace-cost"]').text()).toContain('"input":"4.5k"')
  })
})
