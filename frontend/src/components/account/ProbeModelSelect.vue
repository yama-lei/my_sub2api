<template>
  <Select
    :model-value="modelValue"
    :options="options"
    :loading="loading"
    searchable
    @update:model-value="onUpdate"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import Select from '@/components/common/Select.vue'

// Picks a probe model from what the account can serve. The empty value means
// "auto": the server picks the newest model (Sol/Opus first among equals).
const props = defineProps<{ accountId: number; modelValue: string }>()
const emit = defineEmits<{ (e: 'update:modelValue', value: string): void }>()

const { t } = useI18n()
const models = ref<string[]>([])
const auto = ref('')
const loading = ref(false)

const options = computed(() => {
  const list = [...models.value]
  // Keep a saved value selectable even if the account no longer lists it.
  if (props.modelValue && !list.includes(props.modelValue)) list.unshift(props.modelValue)
  return [
    {
      value: '',
      label: auto.value
        ? t('admin.accounts.quality.modelAuto', { model: auto.value })
        : t('admin.accounts.quality.modelAutoNone')
    },
    ...list.map(model => ({ value: model, label: model }))
  ]
})

function onUpdate(value: string | number | boolean | null) {
  emit('update:modelValue', typeof value === 'string' ? value : '')
}

async function load() {
  loading.value = true
  try {
    const res = await adminAPI.accounts.getProbeModelChoices(props.accountId)
    models.value = res?.models || []
    auto.value = res?.auto || ''
  } catch {
    models.value = []
    auto.value = ''
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(() => props.accountId, load)
</script>
