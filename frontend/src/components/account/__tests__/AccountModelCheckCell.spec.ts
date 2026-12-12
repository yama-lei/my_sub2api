import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import AccountModelCheckCell from '../AccountModelCheckCell.vue'

const { runModelProbe, runIQProbe, getIQProbeStatus, runInjectProbe, showError } = vi.hoisted(() => ({
  runModelProbe: vi.fn(),
  runIQProbe: vi.fn(),
  getIQProbeStatus: vi.fn(),
  runInjectProbe: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: { accounts: { runModelProbe, runIQProbe, getIQProbeStatus, runInjectProbe } }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string, fallback?: unknown) => (typeof fallback === 'string' ? fallback : key) }) }
})

const mountCell = (account: { id: number; platform: string; type: string } | null, metrics: any = null) =>
  mount(AccountModelCheckCell, { props: { metrics, account }, global: { stubs: { Icon: true, InjectVerdictBadge: true } } })

describe('AccountModelCheckCell', () => {
  beforeEach(() => {
    vi.useRealTimers()
    for (const fn of [runModelProbe, runIQProbe, getIQProbeStatus, runInjectProbe, showError]) fn.mockReset()
  })

  it.each(['supported', 'unsupported', 'inconclusive', 'unknown', 'save_failed'])('shows Astra audio %s independently of attribution', status => {
    const w = mountCell(null, { latest_probe: { requested_model: 'gpt-6.3-astra', verdict: 'pass', detail: { astra_audio: status } } })
    expect(w.get('[data-testid="astra-audio"]').text()).toContain('astraAudio.' + status)
  })

  it('offers all three checks on OpenAI API-key accounts', () => {
    const w = mountCell({ id: 7, platform: 'openai', type: 'apikey' })
    for (const k of ['modeltrace', 'iq', 'inject']) expect(w.find(`[data-testid="model-check-run-${k}"]`).exists()).toBe(true)
    expect(w.find('[data-testid="model-check-inject"]').exists()).toBe(true)
  })

  it('hides injection on OAuth and IQ/injection on other platforms', () => {
    const oauth = mountCell({ id: 7, platform: 'openai', type: 'oauth' })
    expect(oauth.find('[data-testid="model-check-run-inject"]').exists()).toBe(false)
    expect(oauth.find('[data-testid="model-check-run-iq"]').exists()).toBe(true)
    const claude = mountCell({ id: 8, platform: 'anthropic', type: 'apikey' })
    expect(claude.find('[data-testid="model-check-run-iq"]').exists()).toBe(false)
    expect(claude.find('[data-testid="model-check-run-inject"]').exists()).toBe(false)
  })

  it('shows no buttons without an account', () => {
    expect(mountCell(null).find('[data-testid="model-check-actions"]').exists()).toBe(false)
  })

  it('runs the injection check and asks for a refresh', async () => {
    let resolve!: (v: unknown) => void
    runInjectProbe.mockReturnValue(new Promise(r => (resolve = r)))
    const w = mountCell({ id: 7, platform: 'openai', type: 'apikey' })
    await w.find('[data-testid="model-check-run-inject"]').trigger('click')
    expect(w.find('[data-testid="model-check-run-inject"]').attributes('disabled')).toBeDefined()
    resolve({ id: 1, verdict: 'clean' })
    await flushPromises()
    expect(runInjectProbe).toHaveBeenCalledWith(7)
    expect(w.emitted('refresh')).toHaveLength(1)
    expect(w.find('[data-testid="model-check-run-inject"]').attributes('disabled')).toBeUndefined()
  })

  it('keeps IQ marked running until the status poll reports it finished', async () => {
    vi.useFakeTimers()
    runIQProbe.mockResolvedValue({ started: true })
    getIQProbeStatus.mockResolvedValueOnce({ running: true }).mockResolvedValueOnce({ running: false })
    const w = mountCell({ id: 7, platform: 'openai', type: 'apikey' })
    await w.find('[data-testid="model-check-run-iq"]').trigger('click')
    await flushPromises()
    const btn = () => w.find('[data-testid="model-check-run-iq"]')
    expect(btn().attributes('disabled')).toBeDefined()
    await vi.advanceTimersByTimeAsync(15000)
    expect(btn().attributes('disabled')).toBeDefined()
    expect(w.emitted('refresh')).toBeUndefined()
    await vi.advanceTimersByTimeAsync(15000)
    expect(btn().attributes('disabled')).toBeUndefined()
    expect(w.emitted('refresh')).toHaveLength(1)
  })

  it('reports errors and emits settings from the gear', async () => {
    runModelProbe.mockRejectedValue(new Error('boom'))
    const w = mountCell({ id: 7, platform: 'openai', type: 'apikey' })
    await w.find('[data-testid="model-check-run-modeltrace"]').trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalled()
    expect(w.emitted('refresh')).toBeUndefined()
    await w.find('[data-testid="model-check-settings"]').trigger('click')
    expect(w.emitted('settings')).toHaveLength(1)
  })
})
