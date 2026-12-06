<template>
  <div class="space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700" data-testid="iq-probe-settings">
    <div class="flex items-center justify-between gap-4">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.quality.iq.enabled') }}</label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.iq.hint') }}</p>
      </div>
      <Toggle v-model="enabled" data-testid="iq-probe-enabled" :aria-label="t('admin.accounts.quality.iq.enabled')" />
    </div>

    <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.iq.model') }}</label>
        <ProbeModelSelect v-model="model" :account-id="account.id" data-testid="iq-probe-model" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.iq.interval') }}</label>
        <input
          v-model.number="intervalHours"
          type="number"
          :min="MIN_INTERVAL"
          :max="MAX_INTERVAL"
          step="1"
          class="input"
          data-testid="iq-probe-interval"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quality.iq.intervalHint', { default: DEFAULT_INTERVAL }) }}
        </p>
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.iq.efforts') }}</label>
        <div class="flex flex-wrap gap-x-3 gap-y-1 text-sm">
          <label v-for="effort in ALL_EFFORTS" :key="effort" class="inline-flex items-center gap-1">
            <input v-model="efforts" type="checkbox" :value="effort" />
            <span>{{ effort }}</span>
          </label>
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.iq.suitesLabel') }}</label>
        <div class="flex flex-wrap gap-x-3 gap-y-1 text-sm">
          <label v-for="suite in ALL_SUITES" :key="suite" class="inline-flex items-center gap-1">
            <input v-model="suites" type="checkbox" :value="suite" />
            <span>{{ t(`admin.accounts.quality.iq.suites.${suite}`) }}</span>
          </label>
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.iq.concurrency') }}</label>
        <input
          v-model.number="concurrency"
          type="number"
          min="1"
          :max="MAX_CONCURRENCY"
          step="1"
          class="input"
          :placeholder="String(defaultConcurrency)"
          data-testid="iq-probe-concurrency"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quality.iq.concurrencyHint', { default: defaultConcurrency, max: MAX_CONCURRENCY }) }}
        </p>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <button
        type="button"
        class="btn btn-secondary btn-sm"
        :disabled="running || efforts.length === 0"
        data-testid="iq-probe-run"
        @click="runNow"
      >
        <Icon name="refresh" size="xs" class="mr-1.5" :class="{ 'animate-spin': running }" />
        {{ running ? t('admin.accounts.quality.iq.running') : t('admin.accounts.quality.iq.runNow') }}
      </button>
      <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.iq.runHint') }}</span>
    </div>

    <div v-if="events.length" class="overflow-x-auto rounded border border-gray-100 dark:border-dark-700" data-testid="iq-probe-history">
      <table class="w-full text-xs">
        <thead class="bg-gray-50 text-gray-500 dark:bg-dark-800 dark:text-gray-400">
          <tr>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.iq.col.time') }}</th>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.iq.col.run') }}</th>
            <th class="px-2 py-1 text-right font-medium">{{ t('admin.accounts.quality.iq.col.score') }}</th>
            <th class="px-2 py-1 text-right font-medium">{{ t('admin.accounts.quality.iq.col.correct') }}</th>
            <th class="px-2 py-1 text-right font-medium">{{ t('admin.accounts.quality.iq.col.tokens') }}</th>
            <th class="px-2 py-1 text-right font-medium">{{ t('admin.accounts.quality.iq.col.duration') }}</th>
          </tr>
        </thead>
        <tbody>
          <template v-for="ev in events" :key="ev.id">
            <tr
              class="cursor-pointer border-t border-gray-100 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-800"
              @click="toggle(ev.id)"
            >
              <td class="whitespace-nowrap px-2 py-1">{{ formatDate(ev.created_at) }}</td>
              <td class="whitespace-nowrap px-2 py-1">
                {{ t(`admin.accounts.quality.iq.suites.${detailOf(ev).suite}`, detailOf(ev).suite || '-') }} · {{ detailOf(ev).effort }}
                <span class="text-gray-400">{{ ev.requested_model }}</span>
              </td>
              <td class="px-2 py-1 text-right font-mono">{{ typeof ev.score === 'number' ? ev.score.toFixed(1) : '×' }}</td>
              <td class="whitespace-nowrap px-2 py-1 text-right font-mono">
                {{ detailOf(ev).correct_turns ?? 0 }}/{{ detailOf(ev).graded_turns ?? 0 }}
                <span v-if="detailOf(ev).errors" class="text-amber-600 dark:text-amber-400">
                  ({{ t('admin.accounts.quality.iq.errorsShort', { n: detailOf(ev).errors }) }})
                </span>
              </td>
              <td class="whitespace-nowrap px-2 py-1 text-right font-mono" :title="t('admin.accounts.quality.iq.tokensTooltip')">
                {{ formatTokens(detailOf(ev).max_input_tokens) }} / {{ formatTokens(detailOf(ev).usage?.reasoning_tokens) }}
              </td>
              <td class="whitespace-nowrap px-2 py-1 text-right font-mono">{{ formatDuration(detailOf(ev).duration_ms) }}</td>
            </tr>
            <tr v-if="expanded === ev.id" class="border-t border-gray-100 dark:border-dark-700">
              <td colspan="6" class="px-2 py-2">
                <div v-if="detailOf(ev).error" class="mb-1 text-amber-600 dark:text-amber-400" data-testid="iq-event-error">
                  {{ detailOf(ev).error }}
                </div>
                <div v-if="detailOf(ev).usage" class="mb-1 text-gray-500 dark:text-gray-400" data-testid="iq-cost">
                  {{ t('admin.accounts.quality.cost') }}:
                  {{ t('admin.accounts.quality.costValue', {
                    input: formatTokens(detailOf(ev).usage?.input_tokens),
                    cached: formatTokens(detailOf(ev).usage?.cached_tokens),
                    output: formatTokens(detailOf(ev).usage?.output_tokens),
                    reasoning: formatTokens(detailOf(ev).usage?.reasoning_tokens)
                  }) }}
                </div>
                <div v-if="detailOf(ev).observed_models?.length" class="mb-1 text-gray-500 dark:text-gray-400">
                  {{ t('admin.accounts.quality.iq.observed') }}: {{ detailOf(ev).observed_models?.join(', ') }}
                </div>
                <div v-for="q in detailOf(ev).questions || []" :key="q.id" class="py-0.5">
                  <span class="font-mono">{{ q.id }}</span>
                  <span class="ml-1 text-gray-400">×{{ q.weight }}</span>
                  <span
                    v-for="(turn, i) in q.turns"
                    :key="i"
                    class="ml-1 inline-block rounded px-1 font-mono"
                    :class="turnClass(turn)"
                    :title="turnTitle(turn)"
                  >
                    {{ turnMark(turn) }}
                  </span>
                </div>
                <p v-if="detailOf(ev).error" class="mt-1 text-amber-700 dark:text-amber-300">{{ detailOf(ev).error }}</p>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AccountQualityEvent } from '@/api/admin/accounts'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account } from '@/types'
import Toggle from '@/components/common/Toggle.vue'
import ProbeModelSelect from '@/components/account/ProbeModelSelect.vue'
import Icon from '@/components/icons/Icon.vue'

// Keep in sync with backend/internal/service/account_quality_iq.go.
const DEFAULT_INTERVAL = 24
const MIN_INTERVAL = 1
const MAX_INTERVAL = 30 * 24
const MAX_CONCURRENCY = 4
const ALL_EFFORTS = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max']
const DEFAULT_EFFORTS = ['low', 'high', 'max']
const ALL_SUITES = ['single', 'multi_turn', 'reasoning']
const DEFAULT_SUITES = ['single', 'reasoning']
const POLL_MS = 15000

interface IQTurn {
  graded: boolean
  correct: boolean
  /** Score in [0, 1]; fractional for partial-credit (reasoning) tasks. */
  credit?: number
  expected?: string
  extracted?: string
  reply_tail?: string
  latency_ms: number
  usage?: { input_tokens: number; cached_tokens: number; output_tokens: number; reasoning_tokens: number }
  error?: string
}
interface IQDetail {
  effort?: string
  suite?: string
  questions?: Array<{ id: string; weight: number; turns: IQTurn[] }>
  correct_turns?: number
  graded_turns?: number
  errors?: number
  usage?: { input_tokens?: number; cached_tokens?: number; output_tokens?: number; reasoning_tokens?: number }
  max_input_tokens?: number
  duration_ms?: number
  observed_models?: string[]
  error?: string
}

const props = defineProps<{ account: Account }>()
const { t } = useI18n()
const appStore = useAppStore()

const extra = (props.account.extra || {}) as Record<string, unknown>
const readList = (key: string, allowed: string[], fallback: string[]) => {
  const raw = extra[key]
  if (!Array.isArray(raw)) return [...fallback]
  const list = allowed.filter(v => raw.includes(v))
  return list.length ? list : [...fallback]
}
const readNumber = (key: string) => {
  const raw = Number(extra[key])
  return Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : null
}

const isOAuth = computed(() => props.account.type !== 'apikey')
const defaultConcurrency = computed(() => (isOAuth.value ? 1 : 2))

const enabled = ref(extra.iq_probe_enabled === true)
const model = ref(String(extra.iq_probe_model || ''))
const intervalHours = ref<number>(readNumber('iq_probe_interval_hours') ?? DEFAULT_INTERVAL)
const efforts = ref<string[]>(readList('iq_probe_efforts', ALL_EFFORTS, DEFAULT_EFFORTS))
const suites = ref<string[]>(readList('iq_probe_suites', ALL_SUITES, DEFAULT_SUITES))
const concurrency = ref<number | null>(readNumber('iq_probe_concurrency'))

const events = ref<AccountQualityEvent[]>([])
const expanded = ref<number | null>(null)
const running = ref(false)
let pollTimer: ReturnType<typeof setTimeout> | null = null

const sameList = (a: string[], b: string[]) => a.length === b.length && a.every((v, i) => v === b[i])
const ordered = (list: string[], allowed: string[]) => allowed.filter(v => list.includes(v))

/** Writes the IQ settings into an account extra map, keeping defaults out. */
const applyToExtra = (target: Record<string, unknown>) => {
  const setOrDelete = (key: string, value: unknown, keep: boolean) => {
    if (keep) target[key] = value
    else delete target[key]
  }
  setOrDelete('iq_probe_enabled', true, enabled.value)
  setOrDelete('iq_probe_model', model.value, !!model.value)
  const raw = Number(intervalHours.value)
  const interval = Number.isFinite(raw) && raw > 0 ? Math.min(MAX_INTERVAL, Math.max(MIN_INTERVAL, Math.floor(raw))) : DEFAULT_INTERVAL
  setOrDelete('iq_probe_interval_hours', interval, interval !== DEFAULT_INTERVAL)
  const e = ordered(efforts.value, ALL_EFFORTS)
  setOrDelete('iq_probe_efforts', e, e.length > 0 && !sameList(e, DEFAULT_EFFORTS))
  const s = ordered(suites.value, ALL_SUITES)
  setOrDelete('iq_probe_suites', s, s.length > 0 && !sameList(s, DEFAULT_SUITES))
  const c = Number(concurrency.value)
  const conc = Number.isFinite(c) && c > 0 ? Math.min(MAX_CONCURRENCY, Math.floor(c)) : 0
  setOrDelete('iq_probe_concurrency', conc, conc > 0 && conc !== defaultConcurrency.value)
}

const MANAGED_KEYS = [
  'iq_probe_enabled',
  'iq_probe_model',
  'iq_probe_interval_hours',
  'iq_probe_efforts',
  'iq_probe_suites',
  'iq_probe_concurrency'
]

defineExpose({ applyToExtra, MANAGED_KEYS })

const detailOf = (ev: AccountQualityEvent) => (ev.detail || {}) as IQDetail
const toggle = (id: number) => {
  expanded.value = expanded.value === id ? null : id
}
const turnMark = (turn: IQTurn) => {
  if (turn.error) return '!'
  if (!turn.graded) return '·'
  if (isPartial(turn)) return `${Math.round((turn.credit ?? 0) * 100)}%`
  return turn.correct ? '✓' : '✗'
}
const isPartial = (turn: IQTurn) => !turn.correct && typeof turn.credit === 'number' && turn.credit > 0
const turnClass = (turn: IQTurn) => {
  if (turn.error) return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  if (!turn.graded) return 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
  if (isPartial(turn)) return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  return turn.correct
    ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    : 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
}
// Tour answers carry coordinates; show only the optimal length.
const expectedText = (expected?: string) => {
  if (!expected) return '-'
  const m = /^opt=([\d.]+)\|/.exec(expected)
  return m ? t('admin.accounts.quality.iq.tourOptimal', { length: Number(m[1]).toFixed(1) }) : expected
}
const turnTitle = (turn: IQTurn) => {
  const lines: string[] = []
  if (turn.error) lines.push(turn.error)
  if (turn.graded) lines.push(`${t('admin.accounts.quality.iq.expected')}: ${expectedText(turn.expected)}`, `${t('admin.accounts.quality.iq.extracted')}: ${turn.extracted ?? '-'}`)
  if (turn.usage) lines.push(`in ${turn.usage.input_tokens} (cached ${turn.usage.cached_tokens}) · out ${turn.usage.output_tokens} (reasoning ${turn.usage.reasoning_tokens})`)
  lines.push(formatDuration(turn.latency_ms))
  if (turn.reply_tail) lines.push('', turn.reply_tail)
  return lines.join('\n')
}

const formatDate = (value?: string) => (value ? new Date(value).toLocaleString() : '-')
const formatTokens = (value?: number) => {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  return value >= 1000 ? `${(value / 1000).toFixed(1)}k` : String(value)
}
const formatDuration = (ms?: number) => {
  if (typeof ms !== 'number' || !Number.isFinite(ms)) return '-'
  if (ms < 1000) return `${ms}ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`
  return `${Math.floor(ms / 60000)}m${Math.round((ms % 60000) / 1000)}s`
}

const loadEvents = async () => {
  try {
    events.value = await adminAPI.accounts.listQualityEvents(props.account.id, 'iq', 30)
  } catch {
    // Best effort: the settings stay editable.
  }
}

const schedulePoll = () => {
  if (pollTimer) clearTimeout(pollTimer)
  pollTimer = setTimeout(async () => {
    try {
      const status = await adminAPI.accounts.getIQProbeStatus(props.account.id)
      running.value = status.running
    } catch {
      running.value = false
    }
    await loadEvents()
    if (running.value) schedulePoll()
  }, POLL_MS)
}

const runNow = async () => {
  try {
    await adminAPI.accounts.runIQProbe(props.account.id, model.value, ordered(efforts.value, ALL_EFFORTS))
    running.value = true
    appStore.showSuccess(t('admin.accounts.quality.iq.started'))
    schedulePoll()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.accounts.quality.iq.failed')))
  }
}

onMounted(async () => {
  await loadEvents()
  try {
    running.value = (await adminAPI.accounts.getIQProbeStatus(props.account.id)).running
    if (running.value) schedulePoll()
  } catch {
    // ignore
  }
})
onBeforeUnmount(() => {
  if (pollTimer) clearTimeout(pollTimer)
})
</script>
