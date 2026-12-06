<template>
  <span class="rounded px-1.5 py-0.5 font-medium" :class="injectVerdictClass(event.verdict)" :title="title">
    {{ t(`admin.accounts.quality.inject.verdicts.${event.verdict}`, event.verdict) }}
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountQualityEvent, InjectProbeDetail } from '@/api/admin/accounts'
import { codexDefaultLabel, injectVerdictClass } from '@/components/account/injectProbe'

const props = defineProps<{ event: AccountQualityEvent }>()
const { t } = useI18n()

const title = computed(() => {
  const d = (props.event.detail || {}) as InjectProbeDetail
  return [
    t(`admin.accounts.quality.inject.verdictHints.${props.event.verdict}`, ''),
    d.plain_extras?.length ? `${t('admin.accounts.quality.inject.col.plainExtra')}: ${d.plain_extras.join(' / ')}` : '',
    d.codex_ins_extra != null ? `${t('admin.accounts.quality.inject.codexInsExtra')}: ${d.codex_ins_extra}` : '',
    d.codex_default ? `${t('admin.accounts.quality.inject.col.codexDefault')}: ${codexDefaultLabel(t, d)}` : '',
    d.signatures?.length ? `${t('admin.accounts.quality.inject.signatures')}: ${d.signatures.map(s => t(`admin.accounts.quality.inject.signatureNames.${s}`, s)).join(', ')}` : '',
    d.calibration_note || '',
    d.error || '',
    new Date(props.event.created_at).toLocaleString()
  ]
    .filter(Boolean)
    .join('\n')
})
</script>
