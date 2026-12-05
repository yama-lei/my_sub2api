<template>
  <div class="card overflow-x-auto p-3">
    <div v-if="loading" class="py-10 text-center text-sm text-gray-400">{{ t('common.loading') }}</div>
    <div v-else-if="!accounts.length" class="py-10 text-center text-sm text-gray-400">{{ t('admin.groupDetail.accounts.empty') }}</div>
    <template v-else>
      <div class="mb-2 flex flex-wrap gap-2 text-xs">
        <span v-for="item in stateCounts" :key="item.state" class="rounded-full px-2 py-0.5" :class="stateClass(item.state)">
          {{ t('admin.groupDetail.state.' + item.state) }} {{ item.count }}
        </span>
        <span v-if="total > accounts.length" class="text-gray-400">
          {{ t('admin.groupDetail.accounts.truncated', { shown: accounts.length, total }) }}
        </span>
      </div>
      <table class="w-full text-left text-xs">
        <thead class="text-gray-400">
          <tr>
            <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.account') }}</th>
            <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.state') }}</th>
            <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.score') }}</th>
            <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.concurrency') }}</th>
            <th class="py-1 pr-3 font-medium">{{ t('admin.groupDetail.columns.lastUsed') }}</th>
            <th class="py-1 font-medium">{{ t('admin.groupDetail.columns.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="account in accounts" :key="account.id" class="border-t border-gray-100 align-top dark:border-dark-700" data-testid="group-account-row">
            <td class="py-2 pr-3">
              <div class="font-medium text-gray-900 dark:text-white">{{ account.name }}</div>
              <div class="text-gray-400">#{{ account.id }} · {{ account.platform }} · {{ account.type }}</div>
            </td>
            <td class="py-2 pr-3">
              <span class="inline-block whitespace-nowrap rounded-full px-2 py-0.5" :class="stateClass(account.runtime_state)">
                {{ t('admin.groupDetail.state.' + (account.runtime_state || 'available')) }}
              </span>
              <div v-if="account.runtime_state_until" class="mt-0.5 whitespace-nowrap text-gray-400">
                {{ t('admin.groupDetail.accounts.until', { time: formatDateTime(account.runtime_state_until) }) }}
              </div>
              <div v-if="problem(account)" class="mt-0.5 max-w-[16rem] truncate text-red-500" :title="problem(account)">{{ problem(account) }}</div>
            </td>
            <td class="py-2 pr-3"><AccountScoreCell :score="account.quality_score" /></td>
            <td class="py-2 pr-3 font-mono text-gray-700 dark:text-gray-300">{{ account.current_concurrency ?? 0 }}/{{ account.concurrency }}</td>
            <td class="whitespace-nowrap py-2 pr-3 text-gray-500">{{ account.last_used_at ? formatRelativeTime(account.last_used_at) : '-' }}</td>
            <td class="whitespace-nowrap py-2">
              <button
                class="btn btn-secondary btn-sm mr-1"
                :disabled="busy.has(account.id)"
                data-testid="group-account-schedulable"
                @click="toggleSchedulable(account)"
              >
                {{ account.schedulable ? t('admin.groupDetail.accounts.pause') : t('admin.groupDetail.accounts.resume') }}
              </button>
              <button class="btn btn-secondary btn-sm" :disabled="busy.has(account.id)" @click="openTest(account)">
                {{ t('admin.groupDetail.accounts.test') }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </template>
    <AccountTestModal :show="testing !== null" :account="testing" @close="closeTest" />
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import AccountScoreCell from '@/components/account/AccountScoreCell.vue'
import AccountTestModal from '@/components/admin/account/AccountTestModal.vue'
import { useAppStore } from '@/stores/app'
import type { Account, AccountListItem } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime, formatRelativeTime } from '@/utils/format'

const PAGE_SIZE = 200

const props = defineProps<{ groupId: number; refreshKey: number }>()
const emit = defineEmits<{ (e: 'changed'): void }>()
const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(true)
const accounts = ref<AccountListItem[]>([])
const total = ref(0)
const busy = reactive(new Set<number>())
const testing = ref<Account | null>(null)
let sequence = 0

const load = async (silent = false) => {
  const current = ++sequence
  if (!silent) loading.value = true
  try {
    const res = await adminAPI.accounts.list(1, PAGE_SIZE, { group: String(props.groupId), lite: '1', sort_by: 'name', sort_order: 'asc' })
    if (current !== sequence) return
    // Accounts that need attention come first.
    accounts.value = [...res.items].sort((a, b) => Number(isAvailable(a)) - Number(isAvailable(b)))
    total.value = res.total
  } catch (e) {
    if (current === sequence) appStore.showError(extractApiErrorMessage(e, t('admin.groupDetail.accounts.loadFailed')))
  } finally {
    if (current === sequence) loading.value = false
  }
}

const isAvailable = (a: AccountListItem) => !a.runtime_state || a.runtime_state === 'available'

watch(() => [props.groupId, props.refreshKey], () => load(), { immediate: true })

const stateCounts = computed(() => {
  const counts = new Map<string, number>()
  for (const a of accounts.value) {
    const state = a.runtime_state || 'available'
    counts.set(state, (counts.get(state) ?? 0) + 1)
  }
  return [...counts].map(([state, count]) => ({ state, count }))
})

const stateClass = (state?: string) => {
  if (!state || state === 'available') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  if (state === 'error' || state === 'expired') return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  if (state === 'paused' || state === 'disabled') return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
}

const problem = (a: AccountListItem) =>
  a.runtime_state === 'error' ? a.error_message || '' : a.runtime_state === 'cooling' ? a.temp_unschedulable_reason || '' : ''

const toggleSchedulable = async (account: AccountListItem) => {
  busy.add(account.id)
  try {
    await adminAPI.accounts.setSchedulable(account.id, !account.schedulable)
    await load(true)
    emit('changed')
  } catch (e) {
    appStore.showError(extractApiErrorMessage(e, t('admin.groupDetail.accounts.actionFailed')))
  } finally {
    busy.delete(account.id)
  }
}

const openTest = async (account: AccountListItem) => {
  busy.add(account.id)
  try {
    testing.value = await adminAPI.accounts.getById(account.id)
  } catch (e) {
    appStore.showError(extractApiErrorMessage(e, t('admin.groupDetail.accounts.actionFailed')))
  } finally {
    busy.delete(account.id)
  }
}

// A test can recover or fail an account, so reload afterwards.
const closeTest = async () => {
  testing.value = null
  await load(true)
  emit('changed')
}
</script>
