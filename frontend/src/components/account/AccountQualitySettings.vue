<template>
  <section class="space-y-4 border-t border-gray-200 pt-4 dark:border-dark-600" data-testid="account-quality-settings">
    <div>
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
        {{ t('admin.accounts.quality.title') }}
      </h3>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.quality.hint') }}
      </p>
    </div>

    <div
      v-if="metrics"
      class="grid grid-cols-2 gap-x-3 gap-y-1.5 rounded border border-gray-100 p-3 text-xs dark:border-dark-700 sm:grid-cols-4"
      data-testid="account-quality-metrics"
    >
      <div>
        <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.adulterationRate') }}</div>
        <div class="font-medium text-gray-900 dark:text-white">{{ formatRate(metrics.adulteration_rate) }}</div>
      </div>
      <div>
        <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.ttft') }}</div>
        <div class="font-medium text-gray-900 dark:text-white">
          {{ formatMs(metrics.p50_ttft_ms) }} / {{ formatMs(metrics.p90_ttft_ms) }}
        </div>
      </div>
      <div>
        <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.tps') }}</div>
        <div class="font-medium text-gray-900 dark:text-white">{{ formatNumber(metrics.tps) }}</div>
      </div>
      <div>
        <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.requests') }}</div>
        <div class="font-medium text-gray-900 dark:text-white">
          {{ metrics.requests }}
          <span class="text-gray-500 dark:text-gray-400">
            ({{ t('admin.accounts.quality.mismatchesShort', { mismatches: metrics.mismatches, downgrades: metrics.downgrades }) }})
          </span>
        </div>
      </div>
      <div data-testid="account-quality-probe-rate">
        <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.probeFailRate') }}</div>
        <div class="font-medium text-gray-900 dark:text-white">
          {{ formatRate(metrics.probe_fail_rate) }}
          <span class="text-gray-500 dark:text-gray-400">({{ metrics.probe_fails }}/{{ metrics.probes }})</span>
        </div>
      </div>
      <p class="col-span-2 text-gray-400 sm:col-span-4">
        {{ t('admin.accounts.quality.windowHint', { hours: metrics.window_hours }) }}
      </p>
      <p class="col-span-2 text-gray-400 sm:col-span-4" data-testid="account-quality-source-hint">
        {{ t('admin.accounts.quality.sourceHint') }}
      </p>
    </div>

    <!-- ModelTrace fingerprint probe -->
    <div class="space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700">
      <div class="flex items-center justify-between gap-4">
        <div>
          <label class="input-label mb-0">{{ t('admin.accounts.quality.probeEnabled') }}</label>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quality.probeEnabledHint') }}
          </p>
        </div>
        <Toggle
          v-model="probeEnabled"
          data-testid="model-probe-enabled"
          :aria-label="t('admin.accounts.quality.probeEnabled')"
        />
      </div>

      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label class="input-label">{{ t('admin.accounts.quality.probeModel') }}</label>
          <ProbeModelSelect v-model="probeModel" :account-id="account.id" data-testid="model-probe-model" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.probeModelHint') }}</p>
        </div>
        <div class="sm:col-span-2" data-testid="model-probe-scope">
          <label class="inline-flex items-center gap-2 text-sm">
            <input v-model="probeAll" type="checkbox" data-testid="model-probe-all" />
            <span>{{ t('admin.accounts.quality.probeAll') }}</span>
          </label>
          <div v-if="!probeAll && scopeOptions.length" class="mt-2">
            <label class="input-label">{{ t('admin.accounts.quality.probeModels') }}</label>
            <div class="flex flex-wrap gap-x-4 gap-y-1">
              <label v-for="m in scopeOptions" :key="m" class="inline-flex items-center gap-1 text-xs">
                <input v-model="probeModels" type="checkbox" :value="m" data-testid="model-probe-models-option" />
                <span class="font-mono">{{ m }}</span>
              </label>
            </div>
          </div>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quality.probeScopeHint', { n: scopeCount, samples: probeSamples }) }}
          </p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.quality.probeExpectedModel') }}</label>
          <Select
            v-model="probeExpectedModel"
            data-testid="model-probe-expected-model"
            :options="expectedModelOptions"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.probeExpectedModelHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.quality.probeInterval') }}</label>
          <input
            v-model.number="probeIntervalMinutes"
            type="number"
            :min="MIN_INTERVAL"
            :max="MAX_INTERVAL"
            step="30"
            class="input"
            data-testid="model-probe-interval"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quality.probeIntervalHint', { min: MIN_INTERVAL, default: DEFAULT_INTERVAL }) }}
          </p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.quality.probeSamples') }}</label>
          <input
            v-model.number="probeSamples"
            type="number"
            min="1"
            :max="MAX_SAMPLES"
            step="1"
            class="input"
            data-testid="model-probe-samples"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quality.probeSamplesHint', { default: DEFAULT_SAMPLES, max: MAX_SAMPLES }) }}
          </p>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          :disabled="probing"
          data-testid="model-probe-run"
          @click="runProbe"
        >
          <Icon name="refresh" size="xs" class="mr-1.5" :class="{ 'animate-spin': probing }" />
          {{ probing ? t('admin.accounts.quality.probeRunning') : t('admin.accounts.quality.probeRunNow') }}
        </button>
        <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.probeRunHint') }}</span>
      </div>

      <div
        v-if="latestProbe"
        class="rounded border border-gray-100 p-3 text-xs dark:border-dark-700"
        data-testid="model-probe-latest"
      >
        <div class="mb-2 flex items-center justify-between gap-2">
          <span class="font-medium text-gray-900 dark:text-white">{{ t('admin.accounts.quality.latestProbe') }}</span>
          <span class="rounded px-2 py-0.5 font-medium" :class="verdictClass(latestProbe.verdict)">
            {{ verdictLabel(latestProbe.verdict) }}
          </span>
        </div>
        <div class="grid grid-cols-[minmax(5rem,auto)_minmax(0,1fr)] gap-x-3 gap-y-1">
          <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.probeAt') }}</span>
          <span class="text-gray-900 dark:text-white">{{ formatDate(latestProbe.created_at) }}</span>
          <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.probeModel') }}</span>
          <span class="break-words text-gray-900 dark:text-white">
            {{ latestProbe.requested_model || '-' }}
                <span v-if="probeDetail.astra_audio" class="block text-xs">GPT-6.3 Astra Audio · {{ t(`admin.accounts.quality.astraAudio.${probeDetail.astra_audio}`) }}</span>
            <template v-if="latestProbe.observed_model && latestProbe.observed_model !== latestProbe.requested_model">
              ↳ {{ latestProbe.observed_model }}
            </template>
          </span>
          <template v-if="probeDetail.expected_model">
            <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.probeExpectedModel') }}</span>
            <span class="text-gray-900 dark:text-white">
              {{ probeDetail.expected_model }} ({{ formatRate(probeDetail.expected_probability) }})
            </span>
          </template>
          <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.prediction') }}</span>
          <span class="break-words text-gray-900 dark:text-white">{{ topSummary }}</span>
          <template v-if="probeDetail.accepted !== undefined">
            <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.decision') }}</span>
            <span class="break-words text-gray-900 dark:text-white" data-testid="model-probe-decision">{{ decisionSummary }}</span>
          </template>
          <template v-if="probeDetail.samples?.length">
            <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.samples') }}</span>
            <span class="text-gray-900 dark:text-white">
              {{ t('admin.accounts.quality.samplesSummary', { used: probeDetail.used_outputs ?? 0, total: probeDetail.samples.length }) }}
            </span>
          </template>
        </div>
        <p v-if="probeErrorText" class="mt-2 break-words text-amber-700 dark:text-amber-300">{{ probeErrorText }}</p>
      </div>
      <ModelTraceHistory :account-id="account.id" :refresh-key="latestProbe?.id" />
    </div>

    <!-- IQ probe: OpenAI Responses accounts only -->
    <AccountIQProbeSettings v-if="iqSupported" ref="iqSettingsRef" :account="account" />

    <!-- Context injection probe: OpenAI API-key accounts only -->
    <AccountInjectProbeSettings v-if="injectSupported" ref="injectSettingsRef" :account="account" />

    <!-- Dynamic load factor: OpenAI-compatible scheduling only -->
    <div v-if="dynamicLoadSupported" class="space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700" data-testid="dynamic-load-settings">
      <div class="flex items-center justify-between gap-4">
        <div>
          <label class="input-label mb-0">{{ t('admin.accounts.quality.dynamicLoad.enabled') }}</label>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quality.dynamicLoad.hint') }}
          </p>
        </div>
        <Toggle
          v-model="dlEnabled"
          data-testid="dynamic-load-enabled"
          :aria-label="t('admin.accounts.quality.dynamicLoad.enabled')"
        />
      </div>

      <div v-if="dlEnabled" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div v-for="field in dlFields" :key="field.key">
          <label class="input-label">{{ t(`admin.accounts.quality.dynamicLoad.${field.label}`) }}</label>
          <input
            v-model.number="dlValues[field.key]"
            type="number"
            :min="field.min"
            :max="field.max"
            :step="field.step"
            class="input"
            :placeholder="String(field.def)"
            :data-testid="`dynamic-load-${field.label}`"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t(`admin.accounts.quality.dynamicLoad.${field.label}Hint`) }}
          </p>
        </div>
      </div>

      <div
        v-if="dynamicLoad"
        class="grid grid-cols-2 gap-x-3 gap-y-1.5 rounded border border-gray-100 p-3 text-xs dark:border-dark-700 sm:grid-cols-4"
        data-testid="dynamic-load-live"
      >
        <p class="col-span-2 text-gray-500 dark:text-gray-400 sm:col-span-4">
          {{ t('admin.accounts.quality.dynamicLoad.live') }}
        </p>
        <div v-if="dynamicLoad.score" class="col-span-2 sm:col-span-4" data-testid="dynamic-load-score">
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.dynamicLoad.score') }}</div>
          <AccountScoreCell :score="dynamicLoad.score" />
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.dynamicLoad.health') }}</div>
          <div class="font-medium text-gray-900 dark:text-white">{{ formatRate(dynamicLoad.health) }}</div>
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.dynamicLoad.effective') }}</div>
          <div class="font-medium text-gray-900 dark:text-white">
            {{ dynamicLoad.effective_load_factor }} / {{ dynamicLoad.base_load_factor }}
          </div>
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.dynamicLoad.ewmaTTFT') }}</div>
          <div class="font-medium text-gray-900 dark:text-white">{{ formatMs(dynamicLoad.ttft_ms) }}</div>
        </div>
        <div>
          <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.dynamicLoad.errorRate') }}</div>
          <div class="font-medium text-gray-900 dark:text-white">{{ formatRate(dynamicLoad.error_rate) }}</div>
        </div>
        <p v-if="!dynamicLoad.active" class="col-span-2 text-amber-700 dark:text-amber-300 sm:col-span-4">
          {{ t('admin.accounts.quality.dynamicLoad.warmingUp', { samples: dynamicLoad.samples }) }}
        </p>
      </div>
    </div>

    <!-- Model downgrade guard: OpenAI API key upstreams only -->
    <div v-if="guardSupported" class="space-y-3">
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.guardMode') }}</label>
        <Select v-model="guardMode" data-testid="model-downgrade-guard-mode" :options="guardModeOptions" />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quality.guardModeHint') }}
        </p>
      </div>
      <div v-if="effectiveGuardMode === 'reroll'">
        <label class="input-label">{{ t('admin.accounts.quality.rerollMax') }}</label>
        <input
          v-model.number="rerollMax"
          type="number"
          min="1"
          :max="MAX_REROLL"
          step="1"
          class="input"
          data-testid="model-downgrade-reroll-max"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quality.rerollMaxHint', { default: DEFAULT_REROLL, max: MAX_REROLL }) }}
        </p>
      </div>
    </div>

  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AccountScoreCell from '@/components/account/AccountScoreCell.vue'
import AccountIQProbeSettings from '@/components/account/AccountIQProbeSettings.vue'
import AccountInjectProbeSettings from '@/components/account/AccountInjectProbeSettings.vue'
import { adminAPI } from '@/api/admin'
import type { AccountDynamicLoadState, AccountQualityEvent, AccountQualityMetrics } from '@/api/admin/accounts'
import { useAppStore } from '@/stores/app'
import { platformUsesGateway } from '@/constants/platformCatalog'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account } from '@/types'
import Select from '@/components/common/Select.vue'
import ModelTraceHistory from '@/components/account/ModelTraceHistory.vue'
import ProbeModelSelect from '@/components/account/ProbeModelSelect.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'

// Keep in sync with backend/internal/service/openai_model_downgrade_guard.go and account_quality.go.
const DEFAULT_REROLL = 2
const MAX_REROLL = 5
const DEFAULT_INTERVAL = 360
const MIN_INTERVAL = 30
const MAX_INTERVAL = 7 * 24 * 60
const DEFAULT_SAMPLES = 3
const MAX_SAMPLES = 3

type GuardMode = 'default' | 'off' | 'reroll' | 'failover'

interface ProbeDetail {
  astra_audio?: string
  expected_model?: string
  expected_probability?: number
  prediction?: string
  prediction_probability?: number
  used_outputs?: number
  top?: Array<{ model: string; probability: number }>
  samples?: Array<{ error?: string; accepted?: boolean }>
  error?: string
  // ModelTrace v6 selective decision (absent on probes recorded before v6).
  accepted?: boolean
  accepted_model?: string
  reject_reason?: string
  reject_reason_zh?: string
  unknown_probability?: number
}

const props = defineProps<{ account: Account; poolMode: boolean }>()
const { t, locale } = useI18n()
const appStore = useAppStore()

const extra = (props.account.extra || {}) as Record<string, unknown>
const readNumber = (key: string, fallback: number) => {
  const raw = Number(extra[key])
  return Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : fallback
}
const readGuardMode = (): GuardMode => {
  const raw = String(extra.model_downgrade_guard || '').trim().toLowerCase()
  return raw === 'off' || raw === 'reroll' || raw === 'failover' ? raw : 'default'
}

const guardMode = ref<GuardMode>(readGuardMode())
const rerollMax = ref<number>(readNumber('model_downgrade_reroll_max', DEFAULT_REROLL))
const probeEnabled = ref(extra.model_probe_enabled === true)
const probeModel = ref(String(extra.model_probe_model || ''))
const probeExpectedModel = ref(String(extra.model_probe_expected_model || ''))
const probeAll = ref(extra.model_probe_all === true)
const probeModels = ref<string[]>(Array.isArray(extra.model_probe_models) ? (extra.model_probe_models as unknown[]).map(String) : [])
const detectableModels = ref<string[]>([])
const latestModels = ref<string[]>([])
// Detectable models plus any saved ones the live list no longer shows.
const scopeOptions = computed(() => [...new Set([...detectableModels.value, ...probeModels.value])])
const scopeCount = computed(() => {
  if (probeAll.value) return latestModels.value.length || 1
  return probeModels.value.length || 1
})
const probeIntervalMinutes = ref<number>(readNumber('model_probe_interval_minutes', DEFAULT_INTERVAL))
const probeSamples = ref<number>(Math.min(MAX_SAMPLES, readNumber('model_probe_samples', DEFAULT_SAMPLES)))

const knownModels = ref<string[]>([])
const metrics = ref<AccountQualityMetrics | null>(null)

// Dynamic load factor. Keep keys and defaults in sync with
// backend/internal/service/account_dynamic_load_factor.go. Percent fields are
// shown as 0-100 and stored as 0-1 ratios.
interface DynamicLoadField {
  key: string
  label: string
  def: number
  min: number
  max: number
  step: number
  percent?: boolean
  allowZero?: boolean
}
const DL_ENABLED_KEY = 'dynamic_load_factor_enabled'
const dlFields: DynamicLoadField[] = [
  // step must divide (def - min) for the default to pass native validation.
  { key: 'dynamic_load_factor_ttft_good_ms', label: 'ttftGood', def: 4000, min: 100, max: 600000, step: 100 },
  { key: 'dynamic_load_factor_ttft_bad_ms', label: 'ttftBad', def: 15000, min: 100, max: 600000, step: 100 },
  { key: 'dynamic_load_factor_error_rate_bad', label: 'errorRateBad', def: 30, min: 1, max: 100, step: 1, percent: true },
  { key: 'dynamic_load_factor_min_ratio', label: 'minRatio', def: 20, min: 1, max: 100, step: 1, percent: true },
  { key: 'dynamic_load_factor_sticky_escape_health', label: 'stickyEscape', def: 30, min: 0, max: 100, step: 5, percent: true, allowZero: true }
]
const readDynamicLoadValue = (field: DynamicLoadField): number => {
  if (!(field.key in extra)) return field.def
  const raw = Number(extra[field.key])
  if (!Number.isFinite(raw) || raw < 0 || (raw === 0 && !field.allowZero)) return field.def
  return field.percent ? Math.round(raw * 1000) / 10 : raw
}
const dlEnabled = ref(extra[DL_ENABLED_KEY] === true)
const dlValues = ref<Record<string, number>>(
  Object.fromEntries(dlFields.map(field => [field.key, readDynamicLoadValue(field)]))
)
const dynamicLoad = computed<AccountDynamicLoadState | null>(() => {
  const state = metrics.value?.dynamic_load
  return state && state.enabled ? state : null
})
// The health signal is fed by the OpenAI-compatible gateway only.
const dynamicLoadSupported = computed(() => platformUsesGateway(props.account.platform, 'openai'))

const applyDynamicLoadToExtra = (target: Record<string, unknown>) => {
  if (!dynamicLoadSupported.value) return
  if (!dlEnabled.value) {
    // Keep thresholds so re-enabling restores them; only the switch is removed.
    delete target[DL_ENABLED_KEY]
    return
  }
  target[DL_ENABLED_KEY] = true
  for (const field of dlFields) {
    const raw = Number(dlValues.value[field.key])
    const valid = Number.isFinite(raw) && (raw > 0 || (raw === 0 && !!field.allowZero))
    const value = valid ? Math.min(field.max, raw) : field.def
    if (value === field.def) {
      delete target[field.key]
    } else {
      target[field.key] = field.percent ? value / 100 : Math.round(value)
    }
  }
}

const latestProbe = ref<AccountQualityEvent | null>(null)
const iqSettingsRef = ref<InstanceType<typeof AccountIQProbeSettings> | null>(null)
const iqSupported = computed(() => props.account.platform === 'openai')
const injectSettingsRef = ref<InstanceType<typeof AccountInjectProbeSettings> | null>(null)
const injectSupported = computed(() => props.account.platform === 'openai' && props.account.type === 'apikey')
const probing = ref(false)

const guardSupported = computed(() => props.account.platform === 'openai' && props.account.type === 'apikey')
const effectiveGuardMode = computed(() => {
  if (guardMode.value !== 'default') return guardMode.value
  return props.poolMode ? 'reroll' : 'off'
})
const guardModeOptions = computed(() => [
  {
    value: 'default',
    label: t('admin.accounts.quality.guardModes.default', {
      mode: t(`admin.accounts.quality.guardModes.${props.poolMode ? 'reroll' : 'off'}`)
    })
  },
  { value: 'off', label: t('admin.accounts.quality.guardModes.off') },
  { value: 'reroll', label: t('admin.accounts.quality.guardModes.reroll') },
  { value: 'failover', label: t('admin.accounts.quality.guardModes.failover') }
])
const expectedModelOptions = computed(() => [
  { value: '', label: t('admin.accounts.quality.expectedAuto') },
  ...knownModels.value.map(model => ({ value: model, label: model }))
])

const probeDetail = computed<ProbeDetail>(() => (latestProbe.value?.detail || {}) as ProbeDetail)
const topSummary = computed(() => {
  const top = probeDetail.value.top
  if (!top?.length) return probeDetail.value.prediction || '-'
  return top.map(item => `${item.model} ${formatRate(item.probability)}`).join(', ')
})
const decisionSummary = computed(() => {
  const d = probeDetail.value
  const unknown = d.unknown_probability == null ? '' : ` · ${t('admin.accounts.quality.unknownProbability', { rate: formatRate(d.unknown_probability) })}`
  if (d.accepted) return `${t('admin.accounts.quality.acceptedAs', { model: d.accepted_model || d.prediction || '-' })}${unknown}`
  // The backend's Chinese reason carries the measured ratios, so prefer it there.
  const reason = locale.value.startsWith('zh') && d.reject_reason_zh
    ? d.reject_reason_zh
    : d.reject_reason
      ? d.unknown_probability == null ? d.reject_reason : t(`admin.accounts.quality.rejectReasons.${d.reject_reason}`, d.reject_reason)
      : '-'
  return `${t('admin.accounts.quality.rejected')}: ${reason}${unknown}`
})
const probeErrorText = computed(() => {
  if (probeDetail.value.error) return probeDetail.value.error
  return probeDetail.value.samples?.find(sample => sample.error)?.error || ''
})

const formatRate = (value?: number | null) =>
  typeof value === 'number' && Number.isFinite(value) ? `${(value * 100).toFixed(value < 0.1 ? 2 : 1)}%` : '-'
const formatMs = (value?: number | null) =>
  typeof value === 'number' && Number.isFinite(value) ? `${Math.round(value)}ms` : '-'
const formatNumber = (value?: number | null) =>
  typeof value === 'number' && Number.isFinite(value) ? value.toFixed(1) : '-'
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

const clamp = (value: number, min: number, max: number, fallback: number) => {
  if (!Number.isFinite(value) || value <= 0) return fallback
  return Math.min(max, Math.max(min, Math.floor(value)))
}

/**
 * Merges the quality settings into an account extra map. Only keys that differ
 * from their defaults are stored so untouched accounts keep a clean extra.
 */
const applyToExtra = (target: Record<string, unknown>) => {
  if (guardSupported.value) {
    if (guardMode.value === 'default') delete target.model_downgrade_guard
    else target.model_downgrade_guard = guardMode.value
    const reroll = clamp(rerollMax.value, 1, MAX_REROLL, DEFAULT_REROLL)
    if (reroll === DEFAULT_REROLL) delete target.model_downgrade_reroll_max
    else target.model_downgrade_reroll_max = reroll
  }

  if (probeEnabled.value) target.model_probe_enabled = true
  else delete target.model_probe_enabled
  const setOrDelete = (key: string, value: unknown, keep: boolean) => {
    if (keep) target[key] = value
    else delete target[key]
  }
  setOrDelete('model_probe_model', probeModel.value, !!probeModel.value)
  setOrDelete('model_probe_expected_model', probeExpectedModel.value, !!probeExpectedModel.value)
  setOrDelete('model_probe_all', true, probeAll.value)
  const chosen = scopeOptions.value.filter(m => probeModels.value.includes(m))
  setOrDelete('model_probe_models', chosen, !probeAll.value && chosen.length > 0)
  const interval = clamp(probeIntervalMinutes.value, MIN_INTERVAL, MAX_INTERVAL, DEFAULT_INTERVAL)
  setOrDelete('model_probe_interval_minutes', interval, interval !== DEFAULT_INTERVAL)
  const samples = clamp(probeSamples.value, 1, MAX_SAMPLES, DEFAULT_SAMPLES)
  setOrDelete('model_probe_samples', samples, samples !== DEFAULT_SAMPLES)
  applyDynamicLoadToExtra(target)
  iqSettingsRef.value?.applyToExtra(target)
  injectSettingsRef.value?.applyToExtra(target)
}

const MANAGED_KEYS = [
  'model_downgrade_guard',
  'model_downgrade_reroll_max',
  'model_probe_enabled',
  'model_probe_model',
  'model_probe_expected_model',
  'model_probe_all',
  'model_probe_models',
  'model_probe_interval_minutes',
  'model_probe_samples',
  DL_ENABLED_KEY,
  ...dlFields.map(field => field.key)
]

/** Reports whether the form differs from what the account extra currently stores. */
const isDirty = () => {
  const after: Record<string, unknown> = { ...extra }
  applyToExtra(after)
  const keys = [
    ...MANAGED_KEYS,
    ...(iqSettingsRef.value?.MANAGED_KEYS ?? []),
    ...(injectSettingsRef.value?.MANAGED_KEYS ?? [])
  ]
  return keys.some(key => JSON.stringify(extra[key]) !== JSON.stringify(after[key]))
}

defineExpose({ applyToExtra, isDirty })

const load = async () => {
  // Best effort: the settings stay editable when either lookup fails.
  const [modelsResult, metricsResult] = await Promise.allSettled([
    Promise.resolve().then(() => adminAPI.accounts.getModelProbeModels()),
    Promise.resolve().then(() => adminAPI.accounts.getQualityMetrics(props.account.id, 24 * 7))
  ])
  if (modelsResult.status === 'fulfilled') knownModels.value = modelsResult.value
  if (metricsResult.status === 'fulfilled' && metricsResult.value) {
    metrics.value = metricsResult.value
    latestProbe.value = metricsResult.value.latest_probe ?? null
  }
}

const runProbe = async () => {
  probing.value = true
  try {
    // A multi-model scope runs the saved scope; the single select only
    // applies when no scope is chosen.
    const scoped = probeAll.value || probeModels.value.length > 0
    latestProbe.value = await adminAPI.accounts.runModelProbe(props.account.id, scoped ? '' : probeModel.value, probeExpectedModel.value)
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.accounts.quality.probeFailed')))
  } finally {
    probing.value = false
  }
}

const loadDetectable = async () => {
  try {
    const choices = await adminAPI.accounts.getProbeModelChoices(props.account.id)
    detectableModels.value = choices?.detectable ?? []
    latestModels.value = choices?.latest ?? []
  } catch {
    // The scope stays editable with the saved models only.
  }
}

onMounted(() => {
  void load()
  void loadDetectable()
})
</script>
