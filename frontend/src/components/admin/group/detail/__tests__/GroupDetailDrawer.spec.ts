import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import type { AdminGroup } from '@/types'
import { groupVerdict, rangeDates } from '../format'
import GroupDetailDrawer from '../GroupDetailDrawer.vue'

const { ops, accounts } = vi.hoisted(() => ({
  ops: {
    getDashboardOverview: vi.fn(),
    getThroughputTrend: vi.fn(),
    getErrorTrend: vi.fn(),
    listRequestErrors: vi.fn(),
  },
  accounts: { list: vi.fn(), setSchedulable: vi.fn(), getById: vi.fn() },
}))

vi.mock('@/api/admin/ops', () => ({ opsAPI: ops }))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('vue-chartjs', () => ({ Line: { template: '<i />' }, Bar: { template: '<i />' }, Doughnut: { template: '<i />' } }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key }),
}))

const group = { id: 7, name: 'Core', platform: 'openai', status: 'active', rate_multiplier: 1, account_count: 2 } as AdminGroup

const mountDrawer = async () => {
  const wrapper = mount(GroupDetailDrawer, {
    props: { group, available: 1, avgScore: 80 },
    global: { stubs: { teleport: true, Icon: true, AccountScoreCell: true, AccountTestModal: true, OpsErrorDetailModal: true } },
  })
  await flushPromises()
  return wrapper
}

describe('GroupDetailDrawer', () => {
  beforeEach(() => {
    ops.getDashboardOverview.mockReset().mockResolvedValue({
      request_count_total: 100, error_count_total: 8, error_rate: 0.08, upstream_error_rate: 0.02, sla: 0.92,
      upstream_429_count: 1, upstream_529_count: 0, qps: { current: 0, peak: 1, avg: 0.5 }, tps: { current: 0, peak: 9, avg: 3 },
      ttft: { p50_ms: 800 }, duration: { p50_ms: 4000 },
    })
    ops.getThroughputTrend.mockReset().mockResolvedValue({ points: [] })
    ops.getErrorTrend.mockReset().mockResolvedValue({ points: [] })
    ops.listRequestErrors.mockReset().mockResolvedValue({
      items: [{ id: 3, created_at: '2026-12-05T00:00:00Z', status_code: 502, account_name: 'a1', model: 'm', message: 'bad gateway' }],
      total: 1,
    })
    accounts.list.mockReset().mockResolvedValue({
      items: [{ id: 11, name: 'a1', platform: 'openai', type: 'oauth', schedulable: true, concurrency: 3, runtime_state: 'available' }],
      total: 1,
    })
    accounts.setSchedulable.mockReset().mockResolvedValue({})
  })

  it('opens on recent health of the group with its errors', async () => {
    const wrapper = await mountDrawer()

    expect(ops.getDashboardOverview).toHaveBeenCalledWith({ group_id: 7, time_range: '24h' })
    expect(wrapper.get('[data-testid="group-verdict"]').text()).toBe('admin.groupDetail.verdict.critical')
    expect(wrapper.get('[data-testid="group-error-row"]').text()).toContain('bad gateway')
    expect(accounts.list).not.toHaveBeenCalled()
  })

  it('pauses an account from the accounts tab', async () => {
    const wrapper = await mountDrawer()
    await wrapper.get('[data-testid="group-tab-accounts"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="group-account-schedulable"]').trigger('click')
    await flushPromises()

    expect(accounts.setSchedulable).toHaveBeenCalledWith(11, false)
    expect(wrapper.emitted('changed')).toHaveLength(1)
  })

  it('judges health and covers the range with dates', () => {
    const base = { requests: 100, errorRate: 0, upstreamErrorRate: 0, available: 1, total: 1 }
    expect(groupVerdict(base)).toBe('healthy')
    expect(groupVerdict({ ...base, upstreamErrorRate: 0.02 })).toBe('warning')
    expect(groupVerdict({ ...base, available: 0 })).toBe('critical')
    expect(groupVerdict({ ...base, requests: 0 })).toBe('idle')
    expect(rangeDates('7d', new Date(2026, 11, 5, 12))).toEqual({ start_date: '2026-11-28', end_date: '2026-12-05' })
  })
})
