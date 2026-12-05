<template>
  <div class="h-44 w-44 flex-shrink-0">
    <Doughnut v-if="total > 0" :data="chartData" :options="options" />
    <div v-else class="flex h-full items-center justify-center text-xs text-gray-400">{{ t('admin.groupDetail.noData') }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArcElement, Chart as ChartJS, Tooltip } from 'chart.js'
import { Doughnut } from 'vue-chartjs'
import { CHART_PALETTE } from './format'

ChartJS.register(ArcElement, Tooltip)

const props = defineProps<{ labels: string[]; values: number[] }>()
const { t } = useI18n()

const total = computed(() => props.values.reduce((sum, v) => sum + v, 0))
const chartData = computed(() => ({
  labels: props.labels,
  datasets: [{ data: props.values, backgroundColor: props.labels.map((_, i) => CHART_PALETTE[i % CHART_PALETTE.length]), borderWidth: 0 }]
}))
const options = { responsive: true, maintainAspectRatio: false, cutout: '62%' }
</script>
