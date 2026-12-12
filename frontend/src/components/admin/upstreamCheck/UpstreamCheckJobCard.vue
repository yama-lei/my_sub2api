<template>
  <div class="card overflow-hidden" :data-testid="`uc-job-${job.id}`">
    <!-- Header -->
    <div class="flex flex-wrap items-start gap-x-3 gap-y-2 p-4">
      <span class="mt-0.5 inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium" :class="statusClass(job.status)">
        <Icon v-if="job.status === 'running'" name="refresh" size="xs" class="animate-spin" />
        {{ t(`admin.upstreamCheck.status.${job.status}`) }}
      </span>
      <div class="min-w-0 flex-1">
        <div class="flex flex-wrap items-center gap-2">
          <span class="truncate font-semibold text-gray-900 dark:text-white">{{ job.name || hostOf(job.base_url) }}</span>
          <router-link
            v-if="job.account_id"
            to="/admin/accounts"
            class="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 text-xs text-emerald-700 hover:underline dark:bg-emerald-900/20 dark:text-emerald-300"
            :title="t('admin.upstreamCheck.job.openAccounts')"
          >
            <Icon name="check" size="xs" />
            {{ t('admin.upstreamCheck.job.savedAs', { name: job.account_name || `#${job.account_id}`, id: job.account_id }) }}
          </router-link>
        </div>
        <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-gray-500 dark:text-gray-400">
          <span class="font-mono" :title="job.base_url">{{ job.base_url }}</span>
          <span class="font-mono">{{ job.key_hint }}</span>
          <span>
            · <span class="font-mono text-gray-700 dark:text-gray-300">{{ job.model }}</span>
            <span v-if="job.auto_model" class="ml-1 rounded bg-gray-100 px-1 dark:bg-dark-700">{{ t('admin.upstreamCheck.job.autoModel') }}</span>
          </span>
          <span v-if="job.expected_model && job.expected_model !== job.model">
            · {{ t('admin.upstreamCheck.job.expected', { model: job.expected_model }) }}
          </span>
          <span v-if="proxyName">· {{ t('admin.upstreamCheck.job.viaProxy', { name: proxyName }) }}</span>
        </div>
      </div>
      <div class="shrink-0 text-right text-xs text-gray-400">
        <div :title="formatDateTime(job.created_at)">{{ formatRelativeTime(job.created_at) }}</div>
        <div v-if="totalDuration">{{ totalDuration }}</div>
      </div>
    </div>

    <p v-if="job.error" class="mx-4 mb-3 break-words rounded bg-red-50 px-3 py-2 text-xs text-red-700 dark:bg-red-900/20 dark:text-red-300">
      {{ job.error }}
    </p>

    <!-- Steps -->
    <div class="divide-y divide-gray-100 border-t border-gray-100 dark:divide-dark-700 dark:border-dark-700">
      <div v-for="step in job.steps" :key="step.module">
        <button
          type="button"
          class="flex w-full items-center gap-3 px-4 py-2.5 text-left hover:bg-gray-50 dark:hover:bg-dark-800/60"
          :disabled="!hasDetail(step)"
          :class="{ 'cursor-default hover:bg-transparent dark:hover:bg-transparent': !hasDetail(step) }"
          @click="toggle(step.module)"
        >
          <Icon
            name="chevronRight"
            size="xs"
            class="shrink-0 text-gray-400 transition-transform"
            :class="{ 'rotate-90': open[step.module], invisible: !hasDetail(step) }"
          />
          <span class="w-24 shrink-0 text-sm font-medium text-gray-800 dark:text-gray-200">{{ t(`admin.upstreamCheck.moduleNames.${step.module}`) }}</span>

          <!-- Summary -->
          <span class="flex min-w-0 flex-1 items-center gap-2 text-xs">
            <template v-if="step.status === 'pending'">
              <span class="text-gray-400">{{ t('admin.upstreamCheck.status.pending') }}</span>
            </template>
            <template v-else-if="step.status === 'running'">
              <span class="h-1.5 w-28 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
                <span class="block h-full rounded-full bg-blue-500 transition-all" :style="{ width: `${progressPct(step)}%` }" />
              </span>
              <span class="text-gray-500 dark:text-gray-400">
                {{ step.total > 1 ? `${step.done}/${step.total}` : t('admin.upstreamCheck.status.running') }}
              </span>
            </template>
            <template v-else-if="step.module === 'modeltrace' && step.events?.length">
              <span class="rounded px-1.5 py-0.5 font-medium" :class="traceClass(step.events[0].verdict)">
                {{ t(`admin.accounts.quality.verdicts.${step.events[0].verdict}`, step.events[0].verdict) }}
              </span>
              <span class="truncate text-gray-700 dark:text-gray-300">{{ traceSummary(step.events[0]) }}</span>
            </template>
            <template v-else-if="step.module === 'inject' && step.events?.length">
              <InjectVerdictBadge :event="step.events[0]" />
            </template>
            <template v-else-if="step.module === 'iq' && step.events?.length">
              <span v-if="iqAverage(step) !== null" class="font-mono font-semibold text-gray-900 dark:text-white">
                {{ t('admin.upstreamCheck.job.iqAverage', { score: iqAverage(step)!.toFixed(1) }) }}
              </span>
              <span class="truncate text-gray-500 dark:text-gray-400">
                {{ t('admin.upstreamCheck.job.iqRuns', { n: step.events.length }) }}
              </span>
            </template>
            <template v-else-if="step.status !== 'done'">
              <span class="rounded px-1.5 py-0.5" :class="statusClass(step.status)">{{ t(`admin.upstreamCheck.status.${step.status}`) }}</span>
            </template>
            <span v-if="step.error && step.status !== 'running'" class="truncate text-amber-700 dark:text-amber-300" :title="step.error">{{ step.error }}</span>
          </span>

          <span class="shrink-0 text-xs text-gray-400">{{ stepDuration(step) }}</span>
        </button>

        <!-- Detail -->
        <div v-if="open[step.module] && hasDetail(step)" class="space-y-3 bg-gray-50/60 px-4 py-3 text-xs dark:bg-dark-800/40">
          <p v-if="step.error" class="break-words text-amber-700 dark:text-amber-300">{{ step.error }}</p>

          <template v-if="step.module === 'modeltrace'">
            <div v-for="(ev, i) in step.events || []" :key="i" class="space-y-1">
              <div class="flex flex-wrap gap-x-4 gap-y-1 text-gray-600 dark:text-gray-300">
                <span>{{ t('admin.upstreamCheck.job.requested') }}: <b class="font-mono">{{ ev.requested_model || '-' }}
                <span v-if="ev.detail?.astra_audio" class="block text-xs">GPT-6.3 Astra Audio · {{ t(`admin.accounts.quality.astraAudio.${ev.detail?.astra_audio}`) }}</span></b></span>
                <span v-if="ev.observed_model">{{ t('admin.upstreamCheck.job.observed') }}: <b class="font-mono">{{ ev.observed_model }}</b></span>
                <span v-if="ev.detail?.prediction">
                  {{ t('admin.accounts.modelCheck.closest') }}: <b class="font-mono">{{ ev.detail.prediction }}</b> {{ pct(ev.detail.prediction_probability) }}
                </span>
              </div>
              <p v-if="ev.detail?.reject_reason_zh || ev.detail?.reject_reason || ev.detail?.error" class="text-gray-500 dark:text-gray-400">
                {{ ev.detail?.reject_reason_zh || ev.detail?.reject_reason || ev.detail?.error }}
              </p>
            </div>
          </template>

          <template v-else-if="step.module === 'inject'">
            <InjectProbeDetailView v-for="(ev, i) in step.events || []" :key="i" :event="ev" />
          </template>

          <template v-else-if="step.module === 'iq'">
            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="(ev, i) in step.events || []"
                :key="i"
                class="rounded border border-gray-200 bg-white px-2 py-1 dark:border-dark-600 dark:bg-dark-800"
                :title="iqTitle(ev)"
              >
                <span class="text-gray-500 dark:text-gray-400">
                  {{ t(`admin.accounts.quality.iq.suites.${ev.detail?.suite}`, ev.detail?.suite || '-') }} · {{ ev.detail?.effort || '-' }}
                </span>
                <span class="ml-1.5 font-mono font-semibold" :class="typeof ev.score === 'number' ? 'text-gray-900 dark:text-white' : 'text-red-600'">
                  {{ typeof ev.score === 'number' ? ev.score.toFixed(1) : '×' }}
                </span>
              </span>
            </div>
          </template>
        </div>
      </div>
    </div>

    <p v-if="job.save_warning" class="border-t border-amber-100 bg-amber-50 px-4 py-2 text-xs text-amber-800 dark:border-amber-900/40 dark:bg-amber-900/20 dark:text-amber-300">
      {{ t('admin.upstreamCheck.job.saveWarning', { error: job.save_warning }) }}
    </p>

    <!-- Actions -->
    <div class="flex flex-wrap items-center justify-end gap-2 border-t border-gray-100 px-4 py-2.5 dark:border-dark-700">
      <template v-if="job.status === 'running'">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="emit('cancel', job)">
          <Icon name="x" size="xs" class="mr-1" />{{ t('admin.upstreamCheck.job.cancel') }}
        </button>
      </template>
      <template v-else>
        <button type="button" class="btn btn-ghost btn-sm text-red-600 dark:text-red-400" :disabled="busy" @click="emit('delete', job)">
          <Icon name="trash" size="xs" class="mr-1" />{{ t('admin.upstreamCheck.job.delete') }}
        </button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="emit('rerun', job)">
          <Icon name="refresh" size="xs" class="mr-1" />{{ t('admin.upstreamCheck.job.rerun') }}
        </button>
        <router-link v-if="job.account_id" to="/admin/accounts" class="btn btn-secondary btn-sm">
          <Icon name="externalLink" size="xs" class="mr-1" />{{ t('admin.upstreamCheck.job.openAccounts') }}
        </router-link>
        <button v-else type="button" class="btn btn-primary btn-sm" :disabled="busy" data-testid="uc-save" @click="emit('save', job)">
          <Icon name="server" size="xs" class="mr-1" />{{ t('admin.upstreamCheck.job.save') }}
        </button>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountQualityEvent } from '@/api/admin/accounts'
import type { UpstreamCheckJob, UpstreamCheckStep } from '@/api/admin/upstreamChecks'
import Icon from '@/components/icons/Icon.vue'
import InjectVerdictBadge from '@/components/account/InjectVerdictBadge.vue'
import InjectProbeDetailView from '@/components/account/InjectProbeDetailView.vue'
import { formatProbeDuration } from '@/components/account/injectProbe'
import { formatDateTime, formatRelativeTime } from '@/utils/format'

const props = defineProps<{ job: UpstreamCheckJob; proxyName?: string; busy?: boolean }>()
const emit = defineEmits<{
  (e: 'save', job: UpstreamCheckJob): void
  (e: 'rerun', job: UpstreamCheckJob): void
  (e: 'cancel', job: UpstreamCheckJob): void
  (e: 'delete', job: UpstreamCheckJob): void
}>()

const { t } = useI18n()
const open = reactive<Record<string, boolean>>({})

const hostOf = (raw: string) => {
  try {
    return new URL(raw).host
  } catch {
    return raw
  }
}

const hasDetail = (step: UpstreamCheckStep) => !!step.events?.length || (!!step.error && step.status !== 'running')
const toggle = (module: string) => {
  open[module] = !open[module]
}

const span = (from?: string, to?: string) => {
  if (!from || !to) return ''
  const ms = new Date(to).getTime() - new Date(from).getTime()
  return ms >= 0 ? formatProbeDuration(ms) : ''
}
const stepDuration = (step: UpstreamCheckStep) => span(step.started_at, step.finished_at)
const totalDuration = computed(() => span(props.job.created_at, props.job.finished_at))

const progressPct = (step: UpstreamCheckStep) => {
  if (!step.total) return 15
  return Math.max(5, Math.min(100, Math.round((step.done / step.total) * 100)))
}

const statusClass = (status: string) => {
  switch (status) {
    case 'done':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'failed':
      return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
    case 'running':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}
const traceClass = (verdict: string) => {
  if (verdict === 'pass') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  if (verdict === 'fail') return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
}
const pct = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? `${Math.round(v * 100)}%` : '')
const traceSummary = (ev: AccountQualityEvent) => {
  const d = (ev.detail || {}) as Record<string, any>
  if (d.accepted && d.accepted_model) return `${d.accepted_model} ${pct(d.prediction_probability)}`.trim()
  if (d.prediction) return `${t('admin.accounts.modelCheck.closest')} ${d.prediction} ${pct(d.prediction_probability)}`.trim()
  return ev.requested_model
}
const iqAverage = (step: UpstreamCheckStep): number | null => {
  const scores = (step.events || []).map(e => e.score).filter((s): s is number => typeof s === 'number')
  return scores.length ? scores.reduce((a, b) => a + b, 0) / scores.length : null
}
const iqTitle = (ev: AccountQualityEvent) => {
  const d = (ev.detail || {}) as Record<string, any>
  return [
    `${d.correct_turns ?? 0}/${d.graded_turns ?? 0}`,
    d.errors ? t('admin.accounts.quality.iq.errorsShort', { n: d.errors }) : '',
    formatProbeDuration(d.duration_ms),
    d.error || ''
  ]
    .filter(Boolean)
    .join(' · ')
}
</script>
