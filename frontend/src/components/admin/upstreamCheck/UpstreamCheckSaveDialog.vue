<template>
  <BaseDialog :show="show" :title="t('admin.upstreamCheck.saveDialog.title')" width="normal" @close="emit('close')">
    <form v-if="job" id="uc-save-form" class="space-y-4" @submit.prevent="submit">
      <div class="rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
        <div class="font-mono">{{ job.base_url }} · {{ job.key_hint }}</div>
        <div class="mt-0.5">{{ t('admin.upstreamCheck.saveDialog.model', { model: job.model }) }}</div>
      </div>

      <div>
        <label class="input-label">{{ t('admin.upstreamCheck.saveDialog.accountName') }}</label>
        <input v-model.trim="form.account_name" type="text" class="input" maxlength="100" :placeholder="defaultName" data-testid="uc-save-name" />
      </div>

      <div>
        <label class="input-label">{{ t('admin.upstreamCheck.saveDialog.groups') }}</label>
        <div v-if="groups.length" class="max-h-40 space-y-1 overflow-y-auto rounded-lg border border-gray-200 p-2 dark:border-dark-600">
          <label v-for="g in groups" :key="g.id" class="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-sm hover:bg-gray-50 dark:hover:bg-dark-700">
            <input v-model="form.group_ids" type="checkbox" :value="g.id" />
            <span class="text-gray-800 dark:text-gray-200">{{ g.name }}</span>
          </label>
        </div>
        <p v-else class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.saveDialog.noGroups') }}</p>
        <input
          v-model.trim="form.new_group_name"
          type="text"
          class="input mt-2"
          maxlength="100"
          :placeholder="t('admin.upstreamCheck.saveDialog.newGroupPlaceholder')"
        />
      </div>

      <div>
        <label class="input-label">{{ t('admin.upstreamCheck.saveDialog.concurrency') }}</label>
        <input v-model.number="form.concurrency" type="number" min="1" max="1000" class="input w-32" />
      </div>

      <div class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
        <div class="flex items-start justify-between gap-3">
          <div>
            <div class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.upstreamCheck.saveDialog.schedulable') }}</div>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.saveDialog.schedulableHint') }}</p>
          </div>
          <Toggle v-model="form.schedulable" />
        </div>
        <div class="flex items-start justify-between gap-3">
          <div>
            <div class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.upstreamCheck.saveDialog.enableSchedule') }}</div>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.upstreamCheck.saveDialog.enableScheduleHint', { modules: moduleList }) }}
            </p>
          </div>
          <Toggle v-model="form.enable_schedule" />
        </div>
      </div>

      <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.saveDialog.historyNote') }}</p>
    </form>

    <template #footer>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="submit" form="uc-save-form" class="btn btn-primary" :disabled="saving || !valid" data-testid="uc-save-confirm">
          <Icon v-if="saving" name="refresh" size="sm" class="mr-1.5 animate-spin" />
          {{ t('admin.upstreamCheck.saveDialog.confirm') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { UpstreamCheckJob } from '@/api/admin/upstreamChecks'
import type { AdminGroup } from '@/types'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'

const DEFAULT_CONCURRENCY = 10

const props = defineProps<{ show: boolean; job: UpstreamCheckJob | null; groups: AdminGroup[] }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'saved', job: UpstreamCheckJob): void
}>()

const { t } = useI18n()
const appStore = useAppStore()
const saving = ref(false)

const form = reactive({
  account_name: '',
  group_ids: [] as number[],
  new_group_name: '',
  concurrency: DEFAULT_CONCURRENCY,
  schedulable: false,
  enable_schedule: true
})

const defaultName = computed(() => {
  if (!props.job) return ''
  if (props.job.name) return props.job.name
  try {
    return new URL(props.job.base_url).host
  } catch {
    return props.job.base_url
  }
})

const moduleList = computed(() =>
  (props.job?.steps || []).map(s => t(`admin.upstreamCheck.moduleNames.${s.module}`)).join(' / ')
)

const valid = computed(() => Number.isInteger(form.concurrency) && form.concurrency >= 1)

// Each opening starts from the defaults; nothing carries over between checks.
watch(
  () => [props.show, props.job?.id],
  () => {
    if (!props.show) return
    form.account_name = ''
    form.group_ids = []
    form.new_group_name = ''
    form.concurrency = DEFAULT_CONCURRENCY
    form.schedulable = false
    form.enable_schedule = true
  },
  { immediate: true }
)

const submit = async () => {
  if (!props.job || saving.value || !valid.value) return
  saving.value = true
  try {
    const job = await adminAPI.upstreamChecks.save(props.job.id, {
      account_name: form.account_name || undefined,
      group_ids: form.group_ids,
      new_group_name: form.new_group_name || undefined,
      concurrency: form.concurrency,
      schedulable: form.schedulable,
      enable_schedule: form.enable_schedule
    })
    emit('saved', job)
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.upstreamCheck.toast.saveFailed')))
  } finally {
    saving.value = false
  }
}
</script>
