<template>
  <div class="space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700" data-testid="inject-probe-settings">
    <div class="flex items-center justify-between gap-4">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.quality.inject.enabled') }}</label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.hint') }}</p>
      </div>
      <Toggle v-model="enabled" data-testid="inject-probe-enabled" :aria-label="t('admin.accounts.quality.inject.enabled')" />
    </div>

    <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.inject.model') }}</label>
        <input
          v-model.trim="model"
          type="text"
          class="input"
          :placeholder="fallbackModel || 'gpt-6.2-sol'"
          data-testid="inject-probe-model"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.modelHint') }}</p>
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.quality.inject.interval') }}</label>
        <input
          v-model.number="intervalHours"
          type="number"
          :min="MIN_INTERVAL"
          :max="MAX_INTERVAL"
          step="1"
          class="input"
          data-testid="inject-probe-interval"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quality.inject.intervalHint', { default: DEFAULT_INTERVAL }) }}
        </p>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <button
        type="button"
        class="btn btn-secondary btn-sm"
        :disabled="running || !(model || fallbackModel)"
        data-testid="inject-probe-run"
        @click="runNow"
      >
        <Icon name="refresh" size="xs" class="mr-1.5" :class="{ 'animate-spin': running }" />
        {{ running ? t('admin.accounts.quality.inject.running') : t('admin.accounts.quality.inject.runNow') }}
      </button>
      <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.runHint') }}</span>
    </div>

    <div v-if="events.length" class="overflow-x-auto rounded border border-gray-100 dark:border-dark-700" data-testid="inject-probe-history">
      <table class="w-full text-xs">
        <thead class="bg-gray-50 text-gray-500 dark:bg-dark-800 dark:text-gray-400">
          <tr>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.inject.col.time') }}</th>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.inject.col.verdict') }}</th>
            <th class="px-2 py-1 text-right font-medium">{{ t('admin.accounts.quality.inject.col.plainExtra') }}</th>
            <th class="px-2 py-1 text-left font-medium">{{ t('admin.accounts.quality.inject.col.codexDefault') }}</th>
            <th class="px-2 py-1 text-right font-medium">{{ t('admin.accounts.quality.inject.col.duration') }}</th>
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
                <InjectVerdictBadge :event="ev" />
              </td>
              <td class="whitespace-nowrap px-2 py-1 text-right font-mono">{{ plainExtrasText(ev) }}</td>
              <td class="whitespace-nowrap px-2 py-1">{{ codexDefaultText(detailOf(ev)) }}</td>
              <td class="whitespace-nowrap px-2 py-1 text-right font-mono">{{ formatDuration(detailOf(ev).duration_ms) }}</td>
            </tr>
            <tr v-if="expanded === ev.id" class="border-t border-gray-100 dark:border-dark-700">
              <td colspan="5" class="px-2 py-2">
                <InjectProbeDetailView :event="ev" />
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AccountQualityEvent, InjectProbeDetail } from '@/api/admin/accounts'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account } from '@/types'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import InjectVerdictBadge from '@/components/account/InjectVerdictBadge.vue'
import InjectProbeDetailView from '@/components/account/InjectProbeDetailView.vue'
import { codexDefaultLabel, formatProbeDuration } from '@/components/account/injectProbe'

// Keep in sync with backend/internal/service/account_quality_inject.go.
const DEFAULT_INTERVAL = 24
const MIN_INTERVAL = 1
const MAX_INTERVAL = 30 * 24

const props = defineProps<{ account: Account }>()
const { t } = useI18n()
const appStore = useAppStore()

const extra = (props.account.extra || {}) as Record<string, unknown>
const readNumber = (key: string) => {
  const raw = Number(extra[key])
  return Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : null
}

const enabled = ref(extra.inject_probe_enabled === true)
const model = ref(String(extra.inject_probe_model || ''))
const intervalHours = ref<number>(readNumber('inject_probe_interval_hours') ?? DEFAULT_INTERVAL)
// The backend falls back to the ModelTrace model, then the IQ model.
const fallbackModel = computed(() => String(extra.model_probe_model || extra.iq_probe_model || ''))

const events = ref<AccountQualityEvent[]>([])
const expanded = ref<number | null>(null)
const running = ref(false)

/** Writes the injection settings into an account extra map, keeping defaults out. */
const applyToExtra = (target: Record<string, unknown>) => {
  const setOrDelete = (key: string, value: unknown, keep: boolean) => {
    if (keep) target[key] = value
    else delete target[key]
  }
  setOrDelete('inject_probe_enabled', true, enabled.value)
  setOrDelete('inject_probe_model', model.value, !!model.value)
  const raw = Number(intervalHours.value)
  const interval = Number.isFinite(raw) && raw > 0 ? Math.min(MAX_INTERVAL, Math.max(MIN_INTERVAL, Math.floor(raw))) : DEFAULT_INTERVAL
  setOrDelete('inject_probe_interval_hours', interval, interval !== DEFAULT_INTERVAL)
}

const MANAGED_KEYS = ['inject_probe_enabled', 'inject_probe_model', 'inject_probe_interval_hours']

defineExpose({ applyToExtra, MANAGED_KEYS })

const detailOf = (ev: AccountQualityEvent) => (ev.detail || {}) as InjectProbeDetail
const toggle = (id: number) => {
  expanded.value = expanded.value === id ? null : id
}
const plainExtrasText = (ev: AccountQualityEvent) => {
  const list = detailOf(ev).plain_extras
  return list?.length ? list.join(' / ') : '-'
}
const codexDefaultText = (d: InjectProbeDetail) => codexDefaultLabel(t, d)
const formatDate = (value?: string) => (value ? new Date(value).toLocaleString() : '-')
const formatDuration = formatProbeDuration

const loadEvents = async () => {
  try {
    events.value = await adminAPI.accounts.listQualityEvents(props.account.id, 'inject', 20)
  } catch {
    // Best effort: the settings stay editable.
  }
}

const runNow = async () => {
  running.value = true
  try {
    const ev = await adminAPI.accounts.runInjectProbe(props.account.id, model.value || undefined)
    appStore.showSuccess(t('admin.accounts.quality.inject.done', { verdict: t(`admin.accounts.quality.inject.verdicts.${ev.verdict}`, ev.verdict) }))
    await loadEvents()
    expanded.value = ev.id
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.accounts.quality.inject.failed')))
  } finally {
    running.value = false
  }
}

onMounted(async () => {
  await loadEvents()
  try {
    running.value = (await adminAPI.accounts.getInjectProbeStatus(props.account.id)).running
  } catch {
    // ignore
  }
})
</script>
