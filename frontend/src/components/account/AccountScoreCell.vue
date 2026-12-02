<template>
  <div v-if="score" class="flex min-w-[5.5rem] flex-col gap-1" :title="tooltip" data-testid="account-score-cell">
    <div class="flex items-baseline gap-1">
      <span class="font-mono text-sm font-semibold" :class="toneText">{{ score.score.toFixed(0) }}</span>
      <span
        v-if="score.capped"
        class="rounded bg-red-100 px-1 text-[10px] font-medium text-red-700 dark:bg-red-900/30 dark:text-red-300"
      >
        {{ t('admin.accounts.score.capped') }}
      </span>
    </div>
    <div class="h-1 w-20 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
      <div class="h-full rounded-full" :class="toneBar" :style="{ width: `${Math.max(2, Math.min(100, score.score))}%` }" />
    </div>
    <div v-if="showParts" class="whitespace-nowrap font-mono text-[10px] leading-4 text-gray-500 dark:text-dark-400">
      {{ formatPart(score.short) }}<span class="text-gray-300 dark:text-gray-600"> / </span>{{ formatPart(score.long) }}<span class="text-gray-300 dark:text-gray-600"> / </span>{{ formatPart(score.relative) }}
    </div>
  </div>
  <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountScore } from '@/types'

const props = withDefaults(defineProps<{ score: AccountScore | null | undefined; showParts?: boolean }>(), {
  showParts: true
})
const { t } = useI18n()

const formatPart = (value?: number | null) =>
  typeof value === 'number' && Number.isFinite(value) ? Math.round(value * 100).toString() : '-'


const tone = computed(() => scoreTone(props.score?.score ?? 0))

const toneText = computed(() => ({
  good: 'text-emerald-600 dark:text-emerald-400',
  ok: 'text-gray-800 dark:text-gray-100',
  warn: 'text-amber-600 dark:text-amber-400',
  bad: 'text-red-600 dark:text-red-400'
})[tone.value])

const toneBar = computed(() => ({
  good: 'bg-emerald-500',
  ok: 'bg-primary-500',
  warn: 'bg-amber-500',
  bad: 'bg-red-500'
})[tone.value])

const tooltip = computed(() => {
  const s = props.score
  if (!s) return ''
  return t('admin.accounts.score.tooltip', {
    score: s.score.toFixed(1),
    short: formatPart(s.short),
    long: formatPart(s.long),
    relative: formatPart(s.relative),
    samples: s.samples.toFixed(0)
  })
})
</script>

<script lang="ts">
/** Score bands shared by the admin and relay views. */
export function scoreTone(score: number): 'good' | 'ok' | 'warn' | 'bad' {
  if (score >= 92) return 'good'
  if (score >= 75) return 'ok'
  if (score >= 50) return 'warn'
  return 'bad'
}
</script>
