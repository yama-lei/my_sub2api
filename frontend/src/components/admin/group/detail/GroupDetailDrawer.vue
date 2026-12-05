<template>
  <Teleport to="body">
    <div v-if="group" class="fixed inset-0 z-40" data-testid="group-detail-drawer">
      <div class="absolute inset-0 bg-black/40" @click="emit('close')" />
      <aside
        class="absolute inset-y-0 right-0 flex w-full max-w-4xl flex-col bg-gray-50 shadow-2xl dark:bg-dark-900"
        role="dialog"
        aria-modal="true"
        :aria-label="group.name"
      >
        <header class="space-y-3 border-b border-gray-200 bg-white px-5 pt-4 dark:border-dark-700 dark:bg-dark-800">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <h2 class="truncate text-lg font-semibold text-gray-900 dark:text-white">{{ group.name }}</h2>
                <span :class="['badge', group.status === 'active' ? 'badge-success' : 'badge-danger']">
                  {{ t('admin.accounts.status.' + group.status) }}
                </span>
              </div>
              <div class="text-xs text-gray-500 dark:text-gray-400">#{{ group.id }} · {{ group.platform }} · {{ group.rate_multiplier }}x</div>
            </div>
            <div class="flex items-center gap-2">
              <button class="btn btn-secondary btn-sm" :title="t('common.refresh')" @click="refreshKey++">
                <Icon name="refresh" size="sm" />
              </button>
              <button class="btn btn-secondary btn-sm" :title="t('common.close')" data-testid="group-detail-close" @click="emit('close')">
                <Icon name="x" size="sm" />
              </button>
            </div>
          </div>

          <dl class="flex flex-wrap gap-x-6 gap-y-1 text-xs">
            <div v-for="item in facts" :key="item.label" class="flex gap-1.5">
              <dt class="text-gray-400">{{ item.label }}</dt>
              <dd class="font-medium text-gray-800 dark:text-gray-200">{{ item.value }}</dd>
            </div>
          </dl>

          <div class="flex flex-wrap items-end justify-between gap-2">
            <nav class="flex gap-4">
              <button
                v-for="name in TABS"
                :key="name"
                class="border-b-2 pb-2 text-sm font-medium"
                :class="tab === name ? 'border-primary-500 text-primary-600 dark:text-primary-400' : 'border-transparent text-gray-500'"
                :data-testid="'group-tab-' + name"
                @click="tab = name"
              >
                {{ t('admin.groupDetail.tabs.' + name) }}
              </button>
            </nav>
            <div v-if="tab !== 'accounts'" class="mb-1.5 flex gap-1">
              <button
                v-for="value in GROUP_DETAIL_RANGES"
                :key="value"
                class="rounded px-2 py-0.5 text-xs"
                :class="range === value ? 'bg-primary-500 text-white' : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'"
                @click="range = value"
              >
                {{ value }}
              </button>
            </div>
          </div>
        </header>

        <div class="flex-1 overflow-y-auto p-4">
          <GroupHealthTab
            v-if="tab === 'health'"
            :group-id="group.id"
            :range="range"
            :available="available"
            :total="group.account_count || 0"
            :refresh-key="refreshKey"
            @open-error="openError"
          />
          <GroupAccountsTab v-else-if="tab === 'accounts'" :group-id="group.id" :refresh-key="refreshKey" @changed="emit('changed')" />
          <GroupUsageTab v-else :group-id="group.id" :range="range" :refresh-key="refreshKey" />
        </div>
      </aside>
    </div>
  </Teleport>
  <OpsErrorDetailModal v-model:show="showError" :error-id="errorId" error-type="request" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { AdminGroup } from '@/types'
import OpsErrorDetailModal from '@/views/admin/ops/components/OpsErrorDetailModal.vue'
import GroupAccountsTab from './GroupAccountsTab.vue'
import GroupHealthTab from './GroupHealthTab.vue'
import GroupUsageTab from './GroupUsageTab.vue'
import { GROUP_DETAIL_RANGES, type GroupDetailRange } from './format'

const TABS = ['health', 'accounts', 'usage'] as const

const props = defineProps<{
  group: AdminGroup | null
  available: number
  avgScore: number | null
  capacity?: { concurrencyUsed: number; concurrencyMax: number; rpmUsed: number; rpmMax: number }
  usage?: { today_cost: number; yesterday_cost: number; total_cost: number }
}>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'changed'): void }>()
const { t } = useI18n()

const tab = ref<(typeof TABS)[number]>('health')
const range = ref<GroupDetailRange>('24h')
const refreshKey = ref(0)
const showError = ref(false)
const errorId = ref<number | null>(null)

watch(
  () => props.group?.id,
  () => {
    tab.value = 'health'
    showError.value = false
  }
)

const openError = (id: number) => {
  errorId.value = id
  showError.value = true
}

const facts = computed(() => {
  const list = [
    { label: t('admin.groupDetail.facts.available'), value: `${props.available}/${props.group?.account_count || 0}` },
    { label: t('admin.groupDetail.facts.avgScore'), value: props.avgScore === null ? '-' : props.avgScore.toFixed(0) }
  ]
  const c = props.capacity
  if (c) {
    list.push({ label: t('admin.groupDetail.facts.concurrency'), value: `${c.concurrencyUsed}/${c.concurrencyMax}` })
    if (c.rpmMax > 0) list.push({ label: 'RPM', value: `${c.rpmUsed}/${c.rpmMax}` })
  }
  const u = props.usage
  if (u) {
    list.push(
      { label: t('admin.groups.usageToday'), value: `$${u.today_cost.toFixed(2)}` },
      { label: t('admin.groups.usageYesterday'), value: `$${u.yesterday_cost.toFixed(2)}` },
      { label: t('admin.groups.usageTotal'), value: `$${u.total_cost.toFixed(2)}` }
    )
  }
  return list
})

// Dialogs opened from the drawer handle Escape themselves.
const onKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && props.group && !document.body.classList.contains('modal-open')) emit('close')
}
onMounted(() => document.addEventListener('keydown', onKeydown, true))
onBeforeUnmount(() => document.removeEventListener('keydown', onKeydown, true))
</script>
