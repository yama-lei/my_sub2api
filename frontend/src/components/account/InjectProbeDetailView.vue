<template>
  <div class="space-y-2 text-xs" data-testid="inject-probe-detail">
    <div class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
      <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.verdict') }}</span>
      <span class="text-gray-900 dark:text-white">
        {{ t(`admin.accounts.quality.inject.verdictHints.${event.verdict}`, event.verdict) }}
      </span>
      <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.calibration') }}</span>
      <span :class="d.calibration_ok ? 'text-gray-900 dark:text-white' : 'text-amber-700 dark:text-amber-300'">
        {{ d.calibration_ok ? t('admin.accounts.quality.inject.calibrationOk') : d.calibration_note || '-' }}
      </span>
      <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.col.codexDefault') }}</span>
      <span class="text-gray-900 dark:text-white">
        {{ codexDefaultLabel(t, d) }}
        <span v-if="d.codex_builtin_tokens" class="text-gray-400">
          {{ t('admin.accounts.quality.inject.builtinSize', { n: d.codex_builtin_tokens }) }}
        </span>
      </span>
      <template v-if="d.signatures?.length">
        <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.signatures') }}</span>
        <span class="text-gray-900 dark:text-white">
          {{ d.signatures.map(s => t(`admin.accounts.quality.inject.signatureNames.${s}`, s)).join(', ') }}
        </span>
      </template>
      <template v-if="event.observed_model">
        <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.observedModel') }}</span>
        <span class="text-gray-900 dark:text-white">{{ event.observed_model }}</span>
      </template>
    </div>

    <table class="w-full">
      <thead class="text-gray-500 dark:text-gray-400">
        <tr>
          <th class="py-0.5 pr-2 text-left font-medium">{{ t('admin.accounts.quality.inject.sample.kind') }}</th>
          <th class="py-0.5 pr-2 text-right font-medium">{{ t('admin.accounts.quality.inject.sample.expected') }}</th>
          <th class="py-0.5 pr-2 text-right font-medium">{{ t('admin.accounts.quality.inject.sample.input') }}</th>
          <th class="py-0.5 pr-2 text-right font-medium">{{ t('admin.accounts.quality.inject.sample.extra') }}</th>
          <th class="py-0.5 text-right font-medium">{{ t('admin.accounts.quality.inject.sample.latency') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(s, i) in d.samples || []" :key="i" class="border-t border-gray-100 dark:border-dark-700">
          <td class="py-0.5 pr-2" :title="t(`admin.accounts.quality.inject.sampleHints.${s.kind}`, '')">
            {{ t(`admin.accounts.quality.inject.sampleKinds.${s.kind}`, s.kind) }}
          </td>
          <td class="py-0.5 pr-2 text-right font-mono">{{ s.kind === 'identity' ? '-' : s.expected_tokens }}</td>
          <td class="py-0.5 pr-2 text-right font-mono">{{ s.input_tokens || '-' }}</td>
          <td class="py-0.5 pr-2 text-right font-mono" :class="extraClass(s)">
            <template v-if="s.error">{{ s.error }}</template>
            <template v-else-if="s.kind === 'identity'">-</template>
            <template v-else>{{ s.extra_tokens > 0 ? '+' : '' }}{{ s.extra_tokens }}</template>
          </td>
          <td class="py-0.5 text-right font-mono">{{ formatProbeDuration(s.latency_ms) }}</td>
        </tr>
      </tbody>
    </table>

    <div v-if="d.identity_reply">
      <div class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.inject.identityReply') }}</div>
      <pre class="mt-0.5 max-h-48 overflow-auto whitespace-pre-wrap rounded bg-gray-50 p-2 font-mono text-[11px] text-gray-700 dark:bg-dark-800 dark:text-gray-300">{{ d.identity_reply }}</pre>
    </div>
    <p v-if="d.error" class="text-amber-700 dark:text-amber-300">{{ d.error }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountQualityEvent, InjectProbeDetail, InjectSample } from '@/api/admin/accounts'
import { codexDefaultLabel, formatProbeDuration } from '@/components/account/injectProbe'

const props = defineProps<{ event: AccountQualityEvent }>()
const { t } = useI18n()
const d = computed(() => (props.event.detail || {}) as InjectProbeDetail)

const extraClass = (s: InjectSample) => {
  if (s.error) return 'text-amber-700 dark:text-amber-300'
  // The Codex request without instructions may legitimately get a default
  // prompt; only the other requests count as injection.
  if (['plain', 'calib', 'codex_ins'].includes(s.kind) && s.extra_tokens > (d.value.threshold || 50)) return 'font-semibold text-red-600 dark:text-red-400'
  return ''
}
</script>
