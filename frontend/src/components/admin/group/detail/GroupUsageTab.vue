<template>
  <div class="space-y-4">
    <div v-if="loading" class="py-10 text-center text-sm text-gray-400">{{ t('common.loading') }}</div>
    <div v-else-if="error" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-900/20 dark:text-red-300">{{ error }}</div>
    <template v-else>
      <div class="card p-3">
        <div class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('admin.groupDetail.usage.accounts') }}</div>
        <div class="flex flex-col items-center gap-4 lg:flex-row lg:items-start">
          <ShareDoughnut :labels="accountStats.map(accountLabel)" :values="accountStats.map((a) => a.requests)" />
          <div class="w-full overflow-x-auto">
            <table class="w-full text-right text-xs">
              <thead class="text-gray-400">
                <tr>
                  <th class="py-1 pr-3 text-left font-medium">{{ t('admin.groupDetail.columns.account') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.requests') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.share') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.tokens') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.cost') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.errorRate') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.ttft') }}</th>
                  <th class="py-1 font-medium">{{ t('admin.groupDetail.columns.tps') }}</th>
                </tr>
              </thead>
              <tbody class="text-gray-700 dark:text-gray-300">
                <tr v-for="(a, i) in accountStats" :key="a.account_id" class="border-t border-gray-100 dark:border-dark-700">
                  <td class="whitespace-nowrap py-1.5 pr-3 text-left">
                    <span class="mr-1.5 inline-block h-2 w-2 rounded-full" :style="{ background: CHART_PALETTE[i % CHART_PALETTE.length] }" />
                    {{ accountLabel(a) }}
                  </td>
                  <td class="py-1.5 pr-3">{{ a.requests.toLocaleString() }}</td>
                  <td class="py-1.5 pr-3">{{ formatPercent(totalRequests ? a.requests / totalRequests : 0) }}</td>
                  <td class="py-1.5 pr-3">{{ formatCompactNumber(a.total_tokens) }}</td>
                  <td class="py-1.5 pr-3">${{ a.actual_cost.toFixed(2) }}</td>
                  <td class="whitespace-nowrap py-1.5 pr-3" :class="a.errors ? 'text-red-600 dark:text-red-400' : ''">
                    {{ formatPercent(a.errors / (a.requests + a.errors || 1)) }} ({{ a.errors }})
                  </td>
                  <td class="py-1.5 pr-3">{{ formatMs(a.p50_ttft_ms) }}</td>
                  <td class="py-1.5">{{ formatTps(a.output_tps) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <div class="text-xs text-gray-400">{{ t('admin.groupDetail.usage.byDay', { start: dates.start_date, end: dates.end_date }) }}</div>

      <div class="card p-3">
        <div class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('admin.groupDetail.usage.models') }}</div>
        <div class="flex flex-col items-center gap-4 lg:flex-row lg:items-start">
          <ShareDoughnut :labels="models.map((m) => m.model)" :values="models.map((m) => m.requests)" />
          <div class="w-full overflow-x-auto">
            <table class="w-full text-right text-xs">
              <thead class="text-gray-400">
                <tr>
                  <th class="py-1 pr-3 text-left font-medium">{{ t('admin.groupDetail.columns.model') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.requests') }}</th>
                  <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.tokens') }}</th>
                  <th class="py-1 font-medium">{{ t('admin.groupDetail.columns.cost') }}</th>
                </tr>
              </thead>
              <tbody class="text-gray-700 dark:text-gray-300">
                <tr v-for="(m, i) in models" :key="m.model" class="border-t border-gray-100 dark:border-dark-700">
                  <td class="py-1.5 pr-3 text-left">
                    <span class="mr-1.5 inline-block h-2 w-2 rounded-full" :style="{ background: CHART_PALETTE[i % CHART_PALETTE.length] }" />
                    {{ m.model }}
                  </td>
                  <td class="py-1.5 pr-3">{{ m.requests.toLocaleString() }}</td>
                  <td class="py-1.5 pr-3">{{ formatCompactNumber(m.total_tokens) }}</td>
                  <td class="py-1.5">${{ m.actual_cost.toFixed(2) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <TokenUsageTrend :trend-data="trend" />

      <div class="card overflow-x-auto p-3">
        <div class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('admin.groupDetail.usage.users') }}</div>
        <table v-if="users.length" class="w-full text-right text-xs">
          <thead class="text-gray-400">
            <tr>
              <th class="py-1 pr-3 text-left font-medium">{{ t('admin.groupDetail.columns.user') }}</th>
              <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.requests') }}</th>
              <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.tokens') }}</th>
              <th class="py-1 font-medium">{{ t('admin.groupDetail.columns.cost') }}</th>
            </tr>
          </thead>
          <tbody class="text-gray-700 dark:text-gray-300">
            <tr v-for="u in users" :key="u.user_id" class="border-t border-gray-100 dark:border-dark-700">
              <td class="py-1.5 pr-3 text-left">
                <div>{{ u.email || `#${u.user_id}` }}</div>
                <div v-if="u.username" class="text-gray-400">{{ u.username }}</div>
              </td>
              <td class="py-1.5 pr-3">{{ u.requests.toLocaleString() }}</td>
              <td class="py-1.5 pr-3">{{ formatCompactNumber(u.total_tokens) }}</td>
              <td class="py-1.5">${{ u.actual_cost.toFixed(2) }}</td>
            </tr>
          </tbody>
        </table>
        <div v-else class="py-4 text-center text-xs text-gray-400">{{ t('admin.groupDetail.noData') }}</div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getModelStats, getUsageTrend, getUserBreakdown } from '@/api/admin/dashboard'
import { getAccountStats, type GroupAccountStat } from '@/api/admin/groups'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import type { ModelStat, TrendDataPoint, UserBreakdownItem } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatCompactNumber } from '@/utils/format'
import ShareDoughnut from './ShareDoughnut.vue'
import { CHART_PALETTE, formatMs, formatPercent, formatTps, rangeDates, type GroupDetailRange } from './format'

const props = defineProps<{ groupId: number; range: GroupDetailRange; refreshKey: number }>()
const { t } = useI18n()

const loading = ref(true)
const error = ref('')
const accountStats = ref<GroupAccountStat[]>([])
const models = ref<ModelStat[]>([])
const trend = ref<TrendDataPoint[]>([])
const users = ref<UserBreakdownItem[]>([])
const dates = ref(rangeDates(props.range))
let sequence = 0

const totalRequests = computed(() => accountStats.value.reduce((sum, a) => sum + a.requests, 0))
const accountLabel = (a: GroupAccountStat) => a.account_name || `#${a.account_id}`

const load = async () => {
  const current = ++sequence
  loading.value = true
  error.value = ''
  const range = rangeDates(props.range)
  const params = { ...range, group_id: props.groupId }
  try {
    const [stats, modelRes, trendRes, userRes] = await Promise.all([
      getAccountStats(props.groupId, props.range),
      getModelStats(params),
      getUsageTrend({ ...params, granularity: props.range === '7d' ? 'day' : 'hour' }),
      getUserBreakdown({ ...params, limit: 10 })
    ])
    if (current !== sequence) return
    dates.value = range
    accountStats.value = stats
    models.value = [...(modelRes.models ?? [])].sort((a, b) => b.requests - a.requests)
    trend.value = trendRes.trend ?? []
    users.value = userRes.users ?? []
  } catch (e) {
    if (current !== sequence) return
    error.value = extractApiErrorMessage(e, t('admin.groupDetail.usage.loadFailed'))
  } finally {
    if (current === sequence) loading.value = false
  }
}

watch(() => [props.groupId, props.range, props.refreshKey], load, { immediate: true })
</script>
