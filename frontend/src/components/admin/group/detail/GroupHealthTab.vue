<template>
  <div class="space-y-4">
    <div v-if="loading" class="py-10 text-center text-sm text-gray-400">{{ t('common.loading') }}</div>
    <div v-else-if="error" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-900/20 dark:text-red-300">
      {{ error }}
    </div>
    <template v-else-if="overview">
      <div class="rounded-lg px-4 py-3 text-sm font-medium" :class="VERDICT_CLASS[verdict]" data-testid="group-verdict">
        {{ t('admin.groupDetail.verdict.' + verdict) }}
      </div>

      <div class="grid grid-cols-2 gap-3 md:grid-cols-4">
        <div v-for="card in cards" :key="card.label" class="card p-3">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ card.label }}</div>
          <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white">{{ card.value }}</div>
          <div class="text-xs text-gray-400">{{ card.hint }}</div>
        </div>
      </div>

      <div class="grid gap-3 lg:grid-cols-2">
        <div class="card p-3">
          <div class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('admin.groupDetail.health.throughput') }}</div>
          <div class="h-48">
            <Line v-if="throughput.length" :data="throughputData" :options="throughputOptions" />
            <div v-else class="flex h-full items-center justify-center text-xs text-gray-400">{{ t('admin.groupDetail.noData') }}</div>
          </div>
        </div>
        <div class="card p-3">
          <div class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('admin.groupDetail.health.errorTrend') }}</div>
          <div class="h-48">
            <Bar v-if="errorTrend.length" :data="errorData" :options="errorOptions" />
            <div v-else class="flex h-full items-center justify-center text-xs text-gray-400">{{ t('admin.groupDetail.noData') }}</div>
          </div>
        </div>
      </div>

      <div class="card overflow-x-auto p-3">
        <div class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-200">
          {{ t('admin.groupDetail.health.recentErrors', { total: errorTotal }) }}
        </div>
        <table v-if="errors.length" class="w-full text-left text-xs">
          <thead class="text-gray-400">
            <tr>
              <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.time') }}</th>
              <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.statusCode') }}</th>
              <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.account') }}</th>
              <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.model') }}</th>
              <th class="py-1 font-medium">{{ t('admin.groupDetail.columns.message') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="row in errors"
              :key="row.id"
              class="cursor-pointer border-t border-gray-100 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-700/40"
              data-testid="group-error-row"
              @click="emit('openError', row.id)"
            >
              <td class="whitespace-nowrap py-1.5 pr-3 text-gray-500">{{ formatDateTime(row.created_at) }}</td>
              <td class="py-1.5 pr-3 font-mono text-red-600 dark:text-red-400">{{ row.status_code }}</td>
              <td class="whitespace-nowrap py-1.5 pr-3 text-gray-700 dark:text-gray-300">{{ row.account_name || '-' }}</td>
              <td class="whitespace-nowrap py-1.5 pr-3 text-gray-700 dark:text-gray-300">{{ row.requested_model || row.model || '-' }}</td>
              <td class="max-w-[22rem] truncate py-1.5 text-gray-500" :title="row.message">{{ row.message }}</td>
            </tr>
          </tbody>
        </table>
        <div v-else class="py-4 text-center text-xs text-gray-400">{{ t('admin.groupDetail.health.noErrors') }}</div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { BarElement, CategoryScale, Chart as ChartJS, Legend, LineElement, LinearScale, PointElement, Tooltip } from 'chart.js'
import { Bar, Line } from 'vue-chartjs'
import { opsAPI, type OpsDashboardOverview, type OpsErrorLog, type OpsErrorTrendPoint, type OpsThroughputTrendPoint } from '@/api/admin/ops'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatCompactNumber, formatDateTime } from '@/utils/format'
import { formatMs, formatPercent, formatTps, groupVerdict, type GroupDetailRange, type GroupVerdict } from './format'

ChartJS.register(BarElement, CategoryScale, Legend, LineElement, LinearScale, PointElement, Tooltip)

const props = defineProps<{ groupId: number; range: GroupDetailRange; available: number; total: number; refreshKey: number }>()
const emit = defineEmits<{ (e: 'openError', id: number): void }>()
const { t } = useI18n()

const VERDICT_CLASS: Record<GroupVerdict, string> = {
  idle: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300',
  healthy: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/20 dark:text-emerald-300',
  warning: 'bg-amber-50 text-amber-700 dark:bg-amber-900/20 dark:text-amber-300',
  critical: 'bg-red-50 text-red-700 dark:bg-red-900/20 dark:text-red-300'
}

const loading = ref(true)
const error = ref('')
const overview = ref<OpsDashboardOverview | null>(null)
const throughput = ref<OpsThroughputTrendPoint[]>([])
const errorTrend = ref<OpsErrorTrendPoint[]>([])
const errors = ref<OpsErrorLog[]>([])
const errorTotal = ref(0)
let sequence = 0

const load = async () => {
  const current = ++sequence
  loading.value = true
  error.value = ''
  // The ops endpoints accept 7d although the shared client type does not list it.
  const params = { group_id: props.groupId, time_range: props.range as '24h' }
  try {
    const [ov, tp, et, list] = await Promise.all([
      opsAPI.getDashboardOverview(params),
      opsAPI.getThroughputTrend(params),
      opsAPI.getErrorTrend(params),
      opsAPI.listRequestErrors({ ...params, page: 1, page_size: 20, sort_by: 'created_at', sort_order: 'desc' })
    ])
    if (current !== sequence) return
    overview.value = ov
    throughput.value = tp.points ?? []
    errorTrend.value = et.points ?? []
    errors.value = list.items ?? []
    errorTotal.value = list.total ?? 0
  } catch (e) {
    if (current !== sequence) return
    error.value = extractApiErrorMessage(e, t('admin.groupDetail.health.loadFailed'))
  } finally {
    if (current === sequence) loading.value = false
  }
}

watch(() => [props.groupId, props.range, props.refreshKey], load, { immediate: true })

const verdict = computed(() =>
  groupVerdict({
    requests: overview.value?.request_count_total ?? 0,
    errorRate: overview.value?.error_rate ?? 0,
    upstreamErrorRate: overview.value?.upstream_error_rate ?? 0,
    available: props.available,
    total: props.total
  })
)

const cards = computed(() => {
  const o = overview.value
  if (!o) return []
  const hasTraffic = o.request_count_total > 0
  return [
    {
      label: t('admin.groupDetail.health.requests'),
      value: formatCompactNumber(o.request_count_total),
      hint: t('admin.groupDetail.health.failed', { count: o.error_count_total })
    },
    {
      label: t('admin.groupDetail.health.errorRate'),
      value: hasTraffic ? formatPercent(o.error_rate) : '-',
      hint: t('admin.groupDetail.health.upstreamRate', { rate: hasTraffic ? formatPercent(o.upstream_error_rate) : '-' })
    },
    { label: 'SLA', value: hasTraffic ? formatPercent(o.sla) : '-', hint: `429: ${o.upstream_429_count} · 529: ${o.upstream_529_count}` },
    {
      label: t('admin.groupDetail.health.ttft'),
      value: formatMs(o.ttft?.p50_ms),
      hint: `P95 ${formatMs(o.ttft?.p95_ms)}`
    },
    {
      label: t('admin.groupDetail.health.duration'),
      value: formatMs(o.duration?.p50_ms),
      hint: `P95 ${formatMs(o.duration?.p95_ms)}`
    },
    {
      label: t('admin.groupDetail.health.outputTps'),
      value: formatTps(o.output_tps?.p50),
      hint: `P10 ${formatTps(o.output_tps?.p10)}`
    },
    {
      label: t('admin.groupDetail.health.tokenTps'),
      value: formatTps(o.tps?.avg),
      hint: t('admin.groupDetail.health.peak', { value: formatTps(o.tps?.peak) })
    },
    {
      label: 'QPS',
      value: (o.qps?.avg ?? 0).toFixed(2),
      hint: t('admin.groupDetail.health.peak', { value: (o.qps?.peak ?? 0).toFixed(2) })
    }
  ]
})

const bucketLabel = (iso: string) => {
  const d = new Date(iso)
  const time = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  return props.range === '7d' ? `${d.getMonth() + 1}/${d.getDate()} ${time}` : time
}

const throughputData = computed(() => ({
  labels: throughput.value.map((p) => bucketLabel(p.bucket_start)),
  datasets: [
    { label: 'TPS', data: throughput.value.map((p) => p.tps), borderColor: '#10b981', pointRadius: 0, tension: 0.3, yAxisID: 'y' },
    { label: 'QPS', data: throughput.value.map((p) => p.qps), borderColor: '#3b82f6', pointRadius: 0, tension: 0.3, yAxisID: 'y1' }
  ]
}))

const errorData = computed(() => ({
  labels: errorTrend.value.map((p) => bucketLabel(p.bucket_start)),
  datasets: [
    { label: t('admin.groupDetail.health.slaErrors'), data: errorTrend.value.map((p) => p.error_count_sla), backgroundColor: '#ef4444' },
    {
      label: '429 / 529',
      data: errorTrend.value.map((p) => p.upstream_429_count + p.upstream_529_count),
      backgroundColor: '#f59e0b'
    },
    { label: t('admin.groupDetail.health.businessLimited'), data: errorTrend.value.map((p) => p.business_limited_count), backgroundColor: '#9ca3af' }
  ]
}))

const baseOptions = { responsive: true, maintainAspectRatio: false, interaction: { mode: 'index' as const, intersect: false } }
const throughputOptions = {
  ...baseOptions,
  scales: {
    x: { ticks: { maxTicksLimit: 6 } },
    y: { beginAtZero: true },
    y1: { beginAtZero: true, position: 'right' as const, grid: { display: false } }
  }
}
const errorOptions = {
  ...baseOptions,
  scales: { x: { stacked: true, ticks: { maxTicksLimit: 6 } }, y: { stacked: true, beginAtZero: true, ticks: { precision: 0 } } }
}
</script>
