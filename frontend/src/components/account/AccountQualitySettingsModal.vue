<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accounts.modelCheck.settingsTitle')"
    width="wide"
    @close="handleClose"
  >
    <div v-if="account" class="space-y-3" data-testid="quality-settings-modal">
      <p class="text-sm text-gray-500 dark:text-gray-400">{{ account.name }}</p>
      <AccountQualitySettings
        :key="account.id"
        ref="settingsRef"
        :account="account"
        :pool-mode="account.credentials?.pool_mode === true"
      />
    </div>

    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="handleClose">
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          class="btn btn-primary"
          :disabled="saving"
          data-testid="quality-settings-save"
          @click="handleSave"
        >
          {{ saving ? t('common.saving') : t('common.save') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { Account } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AccountQualitySettings from '@/components/account/AccountQualitySettings.vue'

// Only the model-check settings (ModelTrace, IQ, injection, dynamic load, guard),
// without the rest of the account edit form.
const props = defineProps<{ show: boolean; account: Account | null }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'updated', account: Account): void
}>()

const { t } = useI18n()
const appStore = useAppStore()
const settingsRef = ref<InstanceType<typeof AccountQualitySettings> | null>(null)
const saving = ref(false)

function handleClose() {
  if (!saving.value) emit('close')
}

async function handleSave() {
  const account = props.account
  const settings = settingsRef.value
  if (!account || !settings) return
  if (!settings.isDirty()) {
    emit('close')
    return
  }
  saving.value = true
  try {
    const extra: Record<string, unknown> = { ...((account.extra as Record<string, unknown>) || {}) }
    settings.applyToExtra(extra)
    const updated = await adminAPI.accounts.update(account.id, { extra })
    appStore.showSuccess(t('common.saved'))
    emit('updated', updated)
    emit('close')
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    saving.value = false
  }
}
</script>
