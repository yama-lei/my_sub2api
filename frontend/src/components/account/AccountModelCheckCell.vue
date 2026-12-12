<template>
  <div class="flex min-w-[11rem] flex-col gap-1 text-xs leading-4" data-testid="account-model-check">
    <!-- ModelTrace fingerprint -->
    <div class="flex items-center gap-1.5 whitespace-nowrap">
      <span class="w-[4.5rem] shrink-0 font-medium text-gray-600 dark:text-gray-300">Dubias</span>
      <template v-if="probe">
        <span class="rounded px-1.5 py-0.5 font-medium" :class="verdictClass(probe.verdict)" :title="probeTitle">
          {{ t(`admin.accounts.quality.verdicts.${probe.verdict}`, probe.verdict) }}
        </span>
        <span class="truncate text-gray-500 dark:text-gray-400" :title="probeTitle">{{ probeSummary }}</span>
      </template>
      <span v-else class="text-gray-400 dark:text-dark-500">{{ t('admin.accounts.modelCheck.notRun') }}</span>
    </div>

    <div v-if="probeDetail.astra_audio" class="flex items-center gap-1.5 whitespace-nowrap" data-testid="astra-audio">
      <span class="font-medium text-gray-600 dark:text-gray-300">Astra 6.3 Audio</span>
      <span
        class="rounded px-1.5 py-0.5 font-medium"
        :class="probeDetail.astra_audio === 'supported'
          ? 'bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-200'
          : probeDetail.astra_audio === 'unsupported'
            ? 'bg-red-100 text-red-800 dark:bg-red-900 dark:text-red-200'
            : 'bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-200'"
      >{{ t(`admin.accounts.quality.astraAudio.${probeDetail.astra_audio}`) }}</span>
    </div>

    <!-- IQ: one line per suite, efforts spelled out -->
    <template v-if="iqRows.length">
      <div v-for="row in iqRows" :key="row.suite" class="flex items-center gap-1.5 whitespace-nowrap">
        <span class="w-[4.5rem] shrink-0 font-medium text-gray-600 dark:text-gray-300">{{ row.label }}</span>
        <span
          v-for="item in row.items"
          :key="item.effort"
          class="rounded px-1.5 py-0.5"
          :class="iqClass(item)"
          :title="iqTitle(item)"
        >
          {{ item.effort }} <span class="font-mono font-semibold">{{ iqScore(item) }}</span>
        </span>
      </div>
    </template>
    <div v-else class="flex items-center gap-1.5 whitespace-nowrap">
      <span class="w-[4.5rem] shrink-0 font-medium text-gray-600 dark:text-gray-300">{{ t('admin.accounts.modelCheck.iq') }}</span>
      <span class="text-gray-400 dark:text-dark-500">{{ t('admin.accounts.modelCheck.notRun') }}</span>
    </div>

    <!-- Context injection (OpenAI API-key accounts) -->
    <div v-if="injectSupported" class="flex items-center gap-1.5 whitespace-nowrap" data-testid="model-check-inject">
      <span class="w-[4.5rem] shrink-0 font-medium text-gray-600 dark:text-gray-300">{{ t('admin.accounts.modelCheck.inject') }}</span>
      <template v-if="inject">
        <InjectVerdictBadge :event="inject" />
        <span class="truncate text-gray-500 dark:text-gray-400">{{ injectSummary }}</span>
      </template>
      <span v-else class="text-gray-400 dark:text-dark-500">{{ t('admin.accounts.modelCheck.notRun') }}</span>
    </div>

    <!-- Quick runs -->
    <div v-if="account" class="mt-0.5 flex flex-wrap items-center gap-1" data-testid="model-check-actions">
      <button
        v-for="action in actions"
        :key="action.key"
        type="button"
        class="inline-flex items-center gap-0.5 rounded border border-gray-200 px-1.5 py-0.5 text-[11px] text-gray-600 hover:border-primary-300 hover:text-primary-600 disabled:cursor-not-allowed disabled:opacity-50 dark:border-dark-600 dark:text-gray-300 dark:hover:text-primary-400"
        :disabled="running[action.key]"
        :title="action.title"
        :data-testid="`model-check-run-${action.key}`"
        @click.stop="run(action.key)"
      >
        <Icon :name="running[action.key] ? 'refresh' : 'play'" size="xs" :class="{ 'animate-spin': running[action.key] }" />
        {{ action.label }}
      </button>
      <button
        type="button"
        class="inline-flex items-center rounded border border-gray-200 px-1 py-0.5 text-gray-500 hover:text-primary-600 dark:border-dark-600 dark:text-gray-400"
        :title="t('admin.accounts.modelCheck.settings')"
        data-testid="model-check-settings"
        @click.stop="emit('settings')"
      >
        <Icon name="cog" size="xs" />
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AccountIQSummary, AccountQualityMetrics, InjectProbeDetail } from '@/api/admin/accounts'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import Icon from '@/components/icons/Icon.vue'
import InjectVerdictBadge from '@/components/account/InjectVerdictBadge.vue'
import { maxPlainExtra } from '@/components/account/injectProbe'

type CheckKey = 'modeltrace' | 'iq' | 'inject'

const props = defineProps<{
  metrics: AccountQualityMetrics | null
  /** When set, quick-run buttons are shown for this account. */
  account?: { id: number; platform: string; type: string } | null
}>()
const emit = defineEmits<{ (e: 'refresh'): void; (e: 'settings'): void }>()
const { t } = useI18n()
const appStore = useAppStore()

const isOpenAI = computed(() => props.account?.platform === 'openai')
const injectSupported = computed(() =>
  props.account ? isOpenAI.value && props.account.type === 'apikey' : !!props.metrics?.latest_inject
)
const inject = computed(() => props.metrics?.latest_inject ?? null)
const injectSummary = computed(() => {
  const ev = inject.value
  if (!ev) return ''
  const d = (ev.detail || {}) as InjectProbeDetail
  const extra = maxPlainExtra(d)
  if (ev.verdict === 'codex_injected' && d.codex_ins_extra != null) return `Codex +${d.codex_ins_extra}`
  if (extra != null && extra > (d.threshold || 50)) return `+${extra} tokens`
  return ''
})

const actions = computed(() => {
  const list: { key: CheckKey; label: string; title: string }[] = [
    { key: 'modeltrace', label: 'Dubias', title: t('admin.accounts.modelCheck.runModelTrace') }
  ]
  if (isOpenAI.value) list.push({ key: 'iq', label: t('admin.accounts.modelCheck.iq'), title: t('admin.accounts.modelCheck.runIQ') })
  if (injectSupported.value) list.push({ key: 'inject', label: t('admin.accounts.modelCheck.inject'), title: t('admin.accounts.modelCheck.runInject') })
  return list
})

const running = reactive<Record<CheckKey, boolean>>({ modeltrace: false, iq: false, inject: false })
let iqPoll: ReturnType<typeof setTimeout> | null = null

const pollIQ = (id: number) => {
  if (iqPoll) clearTimeout(iqPoll)
  iqPoll = setTimeout(async () => {
    try {
      running.iq = (await adminAPI.accounts.getIQProbeStatus(id)).running
    } catch {
      running.iq = false
    }
    if (running.iq) pollIQ(id)
    else emit('refresh')
  }, 15000)
}

const run = async (key: CheckKey) => {
  const id = props.account?.id
  if (!id || running[key]) return
  running[key] = true
  let keepRunning = false
  try {
    if (key === 'modeltrace') {
      const ev = await adminAPI.accounts.runModelProbe(id)
      appStore.showSuccess(t('admin.accounts.modelCheck.doneModelTrace', { verdict: t(`admin.accounts.quality.verdicts.${ev.verdict}`, ev.verdict) }))
    } else if (key === 'inject') {
      const ev = await adminAPI.accounts.runInjectProbe(id)
      appStore.showSuccess(t('admin.accounts.quality.inject.done', { verdict: t(`admin.accounts.quality.inject.verdicts.${ev.verdict}`, ev.verdict) }))
    } else {
      await adminAPI.accounts.runIQProbe(id)
      appStore.showSuccess(t('admin.accounts.quality.iq.started'))
      pollIQ(id)
      keepRunning = true // the poll clears it when the run finishes
      return
    }
    emit('refresh')
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.accounts.modelCheck.runFailed')))
  } finally {
    if (!keepRunning) running[key] = false
  }
}

onBeforeUnmount(() => {
  if (iqPoll) clearTimeout(iqPoll)
})

const probe = computed(() => props.metrics?.latest_probe ?? null)
const probeDetail = computed(() => (probe.value?.detail || {}) as Record<string, any>)

const pct = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? `${Math.round(v * 100)}%` : '')

// What ModelTrace concluded, e.g. "gpt-6.2-sol 97%".
const probeSummary = computed(() => {
  const d = probeDetail.value
  if (d.accepted && d.accepted_model) return `${d.accepted_model} ${pct(d.prediction_probability)}`.trim()
  if (d.prediction) return `${t('admin.accounts.modelCheck.closest')} ${d.prediction} ${pct(d.prediction_probability)}`.trim()
  return probe.value?.requested_model || ''
})
const probeTitle = computed(() => {
  const p = probe.value
  if (!p) return ''
  const d = probeDetail.value
  return [
    `${t('admin.accounts.quality.probeModel')}: ${p.requested_model || '-'}`,
    d.expected_model ? `${t('admin.accounts.quality.probeExpectedModel')}: ${d.expected_model} ${pct(d.expected_probability)}` : '',
    d.reject_reason_zh || d.reject_reason || '',
    d.error || '',
    new Date(p.created_at).toLocaleString()
  ]
    .filter(Boolean)
    .join('\n')
})

const verdictClass = (verdict: string) => {
  switch (verdict) {
    case 'pass':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'fail':
      return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
    case 'error':
    case 'inconclusive':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}

const effortOrder = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max']
const iqRows = computed(() => {
  const list = props.metrics?.latest_iq ?? []
  const rows: { suite: string; label: string; items: AccountIQSummary[] }[] = []
  for (const suite of ['single', 'reasoning', 'multi_turn']) {
    const items = list
      .filter(item => item.suite === suite)
      .sort((a, b) => effortOrder.indexOf(a.effort) - effortOrder.indexOf(b.effort))
    if (items.length) rows.push({ suite, label: t(`admin.accounts.modelCheck.suites.${suite}`), items })
  }
  return rows
})

const iqScore = (item: AccountIQSummary) =>
  item.verdict === 'scored' && typeof item.score === 'number' ? Math.round(item.score) : t('admin.accounts.modelCheck.failed')

// Score colours are provisional until calibrated on a healthy account.
const iqClass = (item: AccountIQSummary) => {
  if (item.verdict !== 'scored' || typeof item.score !== 'number') {
    return 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
  }
  const [good, warn] = item.suite === 'multi_turn' ? [99, 60] : [70, 45]
  if (item.score >= good) return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  if (item.score >= warn) return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
}

const iqTitle = (item: AccountIQSummary) =>
  t('admin.accounts.quality.iq.itemTooltip', {
    suite: t(`admin.accounts.quality.iq.suites.${item.suite}`, item.suite),
    effort: item.effort,
    model: item.model,
    score: typeof item.score === 'number' ? item.score.toFixed(1) : '-',
    correct: item.correct_turns,
    graded: item.graded_turns,
    answered: item.answered_questions,
    total: item.total_questions,
    errors: item.errors,
    time: new Date(item.created_at).toLocaleString()
  })
</script>
