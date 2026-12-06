<template>
  <AppLayout>
    <div class="grid grid-cols-1 items-start gap-6 xl:grid-cols-[28rem_1fr]" data-testid="upstream-check-view">
      <UpstreamCheckForm class="xl:sticky xl:top-4" :proxies="proxies" :known-models="knownModels" @started="onStarted" />

      <section class="min-w-0 space-y-3">
        <div class="flex flex-wrap items-center gap-2">
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.upstreamCheck.list.title') }}</h2>
          <span v-if="jobs.length" class="text-xs text-gray-400">{{ jobs.length }}</span>
          <span v-if="runningCount" class="inline-flex items-center gap-1 rounded-full bg-blue-50 px-2 py-0.5 text-xs text-blue-700 dark:bg-blue-900/20 dark:text-blue-300">
            <Icon name="refresh" size="xs" class="animate-spin" />
            {{ t('admin.upstreamCheck.list.running', { n: runningCount }) }}
          </span>
          <div class="ml-auto flex items-center gap-2">
            <div v-if="jobs.length" class="flex rounded-lg border border-gray-200 p-0.5 text-xs dark:border-dark-600">
              <button
                v-for="f in FILTERS"
                :key="f"
                type="button"
                class="rounded-md px-2 py-1 transition-colors"
                :class="filter === f ? 'bg-gray-100 font-medium text-gray-900 dark:bg-dark-700 dark:text-white' : 'text-gray-500 hover:text-gray-700 dark:text-gray-400'"
                @click="filter = f"
              >
                {{ t(`admin.upstreamCheck.list.filters.${f}`) }}
              </button>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadJobs">
              <Icon name="refresh" size="xs" class="mr-1" :class="{ 'animate-spin': loading }" />{{ t('common.refresh') }}
            </button>
          </div>
        </div>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.list.hint') }}</p>

        <div v-if="!loaded" class="card p-8 text-center text-sm text-gray-400">
          <Icon name="refresh" size="sm" class="mr-1 inline animate-spin" />{{ t('common.loading') }}
        </div>
        <div v-else-if="!jobs.length" class="card flex flex-col items-center gap-2 p-10 text-center">
          <Icon name="sparkles" size="lg" class="text-gray-300 dark:text-gray-600" />
          <p class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.upstreamCheck.list.empty') }}</p>
          <p class="max-w-sm text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.list.emptyHint') }}</p>
        </div>
        <div v-else-if="!visibleJobs.length" class="card p-6 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.upstreamCheck.list.noneInFilter') }}
        </div>

        <UpstreamCheckJobCard
          v-for="job in visibleJobs"
          :key="job.id"
          :job="job"
          :proxy-name="proxyName(job.proxy_id)"
          :busy="busyIds.has(job.id)"
          @save="saveTarget = $event"
          @rerun="rerun"
          @cancel="cancel"
          @delete="deleteTarget = $event"
        />
      </section>
    </div>

    <UpstreamCheckSaveDialog :show="!!saveTarget" :job="saveTarget" :groups="groups" @close="saveTarget = null" @saved="onSaved" />

    <ConfirmDialog
      :show="!!deleteTarget"
      :title="t('admin.upstreamCheck.deleteDialog.title')"
      :message="deleteTarget?.account_id ? t('admin.upstreamCheck.deleteDialog.messageSaved') : t('admin.upstreamCheck.deleteDialog.message')"
      :confirm-text="t('admin.upstreamCheck.job.delete')"
      danger
      @confirm="confirmDelete"
      @cancel="deleteTarget = null"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { UpstreamCheckJob } from '@/api/admin/upstreamChecks'
import type { AdminGroup, Proxy } from '@/types'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import UpstreamCheckForm from '@/components/admin/upstreamCheck/UpstreamCheckForm.vue'
import UpstreamCheckJobCard from '@/components/admin/upstreamCheck/UpstreamCheckJobCard.vue'
import UpstreamCheckSaveDialog from '@/components/admin/upstreamCheck/UpstreamCheckSaveDialog.vue'

const POLL_MS = 3000
const FILTERS = ['all', 'unsaved', 'saved'] as const
type Filter = (typeof FILTERS)[number]

const { t } = useI18n()
const appStore = useAppStore()

const jobs = ref<UpstreamCheckJob[]>([])
const knownModels = ref<string[]>([])
const proxies = ref<Proxy[]>([])
const groups = ref<AdminGroup[]>([])
const loaded = ref(false)
const loading = ref(false)
const filter = ref<Filter>('all')
const busyIds = ref(new Set<string>())
const saveTarget = ref<UpstreamCheckJob | null>(null)
const deleteTarget = ref<UpstreamCheckJob | null>(null)
let pollTimer: ReturnType<typeof setTimeout> | null = null
let unmounted = false

const runningCount = computed(() => jobs.value.filter(j => j.status === 'running').length)
const visibleJobs = computed(() => {
  if (filter.value === 'saved') return jobs.value.filter(j => j.account_id)
  if (filter.value === 'unsaved') return jobs.value.filter(j => !j.account_id)
  return jobs.value
})

const proxyName = (id?: number | null) => (id ? proxies.value.find(p => p.id === id)?.name || `#${id}` : '')

const upsert = (job: UpstreamCheckJob) => {
  const i = jobs.value.findIndex(j => j.id === job.id)
  if (i >= 0) jobs.value.splice(i, 1, job)
  else jobs.value.unshift(job)
}

const setBusy = (id: string, busy: boolean) => {
  const next = new Set(busyIds.value)
  if (busy) next.add(id)
  else next.delete(id)
  busyIds.value = next
}

const loadJobs = async () => {
  loading.value = true
  try {
    jobs.value = await adminAPI.upstreamChecks.list()
  } catch (error) {
    // Polling errors are quiet; the next poll tries again.
    if (!pollTimer) appStore.showError(extractApiErrorMessage(error, t('admin.upstreamCheck.toast.loadFailed')))
  } finally {
    loading.value = false
    loaded.value = true
  }
}

const schedulePoll = () => {
  if (pollTimer) clearTimeout(pollTimer)
  pollTimer = null
  if (unmounted || !runningCount.value) return
  pollTimer = setTimeout(async () => {
    await loadJobs()
    schedulePoll()
  }, POLL_MS)
}

const loadGroups = async () => {
  try {
    groups.value = await adminAPI.groups.getAll('openai')
  } catch {
    groups.value = []
  }
}

const onStarted = (started: UpstreamCheckJob[]) => {
  started
    .slice()
    .reverse()
    .forEach(upsert)
  filter.value = 'all'
  schedulePoll()
}

const withBusy = async (job: UpstreamCheckJob, fn: () => Promise<void>, failKey: string) => {
  setBusy(job.id, true)
  try {
    await fn()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t(failKey)))
    await loadJobs()
  } finally {
    setBusy(job.id, false)
  }
}

const rerun = (job: UpstreamCheckJob) =>
  withBusy(
    job,
    async () => {
      upsert(await adminAPI.upstreamChecks.rerun(job.id))
      schedulePoll()
    },
    'admin.upstreamCheck.toast.rerunFailed'
  )

const cancel = (job: UpstreamCheckJob) =>
  withBusy(
    job,
    async () => {
      upsert(await adminAPI.upstreamChecks.cancel(job.id))
      // The job turns "canceled" once the probe in flight returns.
      schedulePoll()
    },
    'admin.upstreamCheck.toast.cancelFailed'
  )

const confirmDelete = async () => {
  const job = deleteTarget.value
  deleteTarget.value = null
  if (!job) return
  await withBusy(
    job,
    async () => {
      await adminAPI.upstreamChecks.remove(job.id)
      jobs.value = jobs.value.filter(j => j.id !== job.id)
    },
    'admin.upstreamCheck.toast.deleteFailed'
  )
}

const onSaved = (job: UpstreamCheckJob) => {
  upsert(job)
  saveTarget.value = null
  appStore.showSuccess(t('admin.upstreamCheck.toast.saved', { name: job.account_name || `#${job.account_id}` }))
  // A group made in the dialog should show up next time.
  void loadGroups()
}

onMounted(async () => {
  void adminAPI.accounts
    .getModelProbeModels()
    .then(list => (knownModels.value = list))
    .catch(() => {})
  void adminAPI.proxies
    .getAll()
    .then(list => (proxies.value = list))
    .catch(() => {})
  void loadGroups()
  await loadJobs()
  schedulePoll()
})

onBeforeUnmount(() => {
  unmounted = true
  if (pollTimer) clearTimeout(pollTimer)
})
</script>
