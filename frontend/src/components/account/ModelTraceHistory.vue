<template>
  <div class="space-y-2" data-testid="model-probe-history">
    <div class="flex items-center justify-between gap-2 text-xs">
      <span class="font-medium text-gray-900 dark:text-white">{{ t('admin.accounts.quality.history.title') }}</span>
      <span v-if="events.length" class="text-gray-500 dark:text-gray-400" data-testid="model-probe-history-summary">
        {{ t('admin.accounts.quality.history.summary', { pass: counts.pass, fail: counts.fail, other: counts.other }) }}
      </span>
    </div>

    <!-- Verdict strip, oldest to newest -->
    <div v-if="events.length" class="flex items-center gap-0.5" data-testid="model-probe-history-strip">
      <span
        v-for="ev in strip"
        :key="ev.id"
        class="h-3 w-3 rounded-sm"
        :class="stripClass(ev.verdict)"
        :title="`${formatDate(ev.created_at)} · ${verdictLabel(ev.verdict)}`"
      />
    </div>

    <p v-if="!loading && !events.length" class="text-xs text-gray-400 dark:text-dark-500">
      {{ t('admin.accounts.quality.history.empty') }}
    </p>

    <div v-if="events.length" class="overflow-x-auto rounded border border-gray-100 dark:border-dark-700">
      <table class="w-full text-xs">
        <thead class="bg-gray-50 text-gray-500 dark:bg-dark-800 dark:text-gray-400">
          <tr>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.history.col.time') }}</th>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.history.col.verdict') }}</th>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.history.col.model') }}</th>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.history.col.prediction') }}</th>
            <th class="px-2 py-1 text-right font-medium">{{ t('admin.accounts.quality.history.col.samples') }}</th>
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
                <span class="rounded px-1.5 py-0.5 font-medium" :class="verdictClass(ev.verdict)">{{ verdictLabel(ev.verdict) }}</span>
              </td>
              <td class="px-2 py-1">{{ ev.requested_model || '-' }}
                <span v-if="detailOf(ev).astra_audio" class="block text-xs">GPT-6.3 Astra Audio · {{ t(`admin.accounts.quality.astraAudio.${detailOf(ev).astra_audio}`) }}</span></td>
              <td class="px-2 py-1">{{ predictionText(ev) }}</td>
              <td class="whitespace-nowrap px-2 py-1 text-right font-mono">{{ samplesText(ev) }}</td>
            </tr>
            <tr v-if="expanded === ev.id" class="border-t border-gray-100 dark:border-dark-700">
              <td colspan="5" class="space-y-1 px-2 py-2">
                <div v-for="item in detailOf(ev).top || []" :key="item.model" class="flex items-center gap-2">
                  <span class="w-40 shrink-0 truncate" :title="item.model">{{ item.model }}</span>
                  <span class="h-2 flex-1 rounded bg-gray-100 dark:bg-dark-700">
                    <span class="block h-2 rounded bg-primary-500" :style="{ width: barWidth(item.probability) }" />
                  </span>
                  <span class="w-12 shrink-0 text-right font-mono">{{ formatRate(item.probability) }}</span>
                </div>
                <div v-if="detailOf(ev).expected_model" class="text-gray-500 dark:text-gray-400">
                  {{ t('admin.accounts.quality.probeExpectedModel') }}: {{ detailOf(ev).expected_model }}
                  ({{ formatRate(detailOf(ev).expected_probability) }})
                </div>
                <div v-if="decisionOf(ev)" class="text-gray-500 dark:text-gray-400">
                  {{ t('admin.accounts.quality.decision') }}: {{ decisionOf(ev) }}
                </div>
                <div v-if="costOf(ev)" class="text-gray-500 dark:text-gray-400" data-testid="trace-cost">
                  {{ t('admin.accounts.quality.cost') }}: {{ costOf(ev) }}
                </div>
                <p v-if="errorOf(ev)" class="break-words text-amber-700 dark:text-amber-300">{{ errorOf(ev) }}</p>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AccountQualityEvent } from '@/api/admin/accounts'

// Recent ModelTrace probes of one account. `refreshKey` changes after a manual
// probe so the table picks up the new row.
const props = defineProps<{ accountId: number; refreshKey?: unknown }>()
const { t, locale } = useI18n()

interface Detail {
  astra_audio?: string
  expected_model?: string
  expected_probability?: number
  prediction?: string
  prediction_probability?: number
  used_outputs?: number
  top?: Array<{ model: string; probability: number }>
  samples?: Array<{ error?: string }>
  usage?: { input_tokens: number; cached_tokens: number; output_tokens: number; reasoning_tokens: number }
  error?: string
  accepted?: boolean
  accepted_model?: string
  reject_reason?: string
  reject_reason_zh?: string
}

const LIMIT = 20
const events = ref<AccountQualityEvent[]>([])
const loading = ref(false)
const expanded = ref<number | null>(null)

const strip = computed(() => [...events.value].reverse())
const counts = computed(() => {
  const out = { pass: 0, fail: 0, other: 0 }
  for (const ev of events.value) {
    if (ev.verdict === 'pass') out.pass++
    else if (ev.verdict === 'fail') out.fail++
    else out.other++
  }
  return out
})

const detailOf = (ev: AccountQualityEvent) => (ev.detail || {}) as Detail
const toggle = (id: number) => {
  expanded.value = expanded.value === id ? null : id
}
const formatRate = (value?: number | null) =>
  typeof value === 'number' && Number.isFinite(value) ? `${(value * 100).toFixed(value < 0.1 ? 2 : 1)}%` : '-'
const barWidth = (value: number) => `${Math.max(0, Math.min(1, value || 0)) * 100}%`
const compact = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(n))
const costOf = (ev: AccountQualityEvent) => {
  const u = detailOf(ev).usage
  if (!u) return ''
  return t('admin.accounts.quality.costValue', {
    input: compact(u.input_tokens),
    cached: compact(u.cached_tokens),
    output: compact(u.output_tokens),
    reasoning: compact(u.reasoning_tokens)
  })
}
const formatDate = (value?: string) => {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}
const verdictLabel = (verdict: string) => t(`admin.accounts.quality.verdicts.${verdict}`, verdict)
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
const stripClass = (verdict: string) => {
  switch (verdict) {
    case 'pass':
      return 'bg-emerald-500'
    case 'fail':
      return 'bg-red-500'
    case 'error':
    case 'inconclusive':
      return 'bg-amber-400'
    default:
      return 'bg-gray-300 dark:bg-dark-500'
  }
}
const predictionText = (ev: AccountQualityEvent) => {
  const d = detailOf(ev)
  const top = d.top?.[0]
  if (top) return `${top.model} ${formatRate(top.probability)}`
  return d.prediction || ev.observed_model || '-'
}
const samplesText = (ev: AccountQualityEvent) => {
  const d = detailOf(ev)
  if (!d.samples?.length) return '-'
  return `${d.used_outputs ?? 0}/${d.samples.length}`
}
const decisionOf = (ev: AccountQualityEvent) => {
  const d = detailOf(ev)
  if (d.accepted === undefined) return ''
  if (d.accepted) return t('admin.accounts.quality.acceptedAs', { model: d.accepted_model || '-' })
  if (locale.value.startsWith('zh') && d.reject_reason_zh) return d.reject_reason_zh
  return d.reject_reason ? t(`admin.accounts.quality.rejectReasons.${d.reject_reason}`, d.reject_reason) : '-'
}
const errorOf = (ev: AccountQualityEvent) => {
  const d = detailOf(ev)
  return d.error || d.samples?.find(s => s.error)?.error || ''
}

async function load() {
  loading.value = true
  try {
    events.value = await adminAPI.accounts.listQualityEvents(props.accountId, 'probe', LIMIT)
  } catch {
    events.value = []
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(() => [props.accountId, props.refreshKey], load)
</script>
