<template>
  <form class="card divide-y divide-gray-100 dark:divide-dark-700" autocomplete="off" @submit.prevent="submit">
    <!-- Header -->
    <div class="p-5">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.upstreamCheck.form.section') }}</h2>
      <p class="mt-1 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.description') }}</p>
    </div>

    <!-- Paste -->
    <div class="space-y-2 p-5" data-testid="uc-paste">
      <div class="flex items-center justify-between">
        <label class="input-label mb-0 flex items-center gap-1.5">
          <Icon name="clipboard" size="sm" class="text-gray-400" />
          {{ t('admin.upstreamCheck.paste.label') }}
        </label>
        <button
          v-if="pasteText.trim()"
          type="button"
          class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
          @click="applyPaste(pasteText)"
        >
          {{ t('admin.upstreamCheck.paste.parse') }}
        </button>
      </div>
      <textarea
        v-model="pasteText"
        rows="2"
        class="input resize-y font-mono text-xs"
        spellcheck="false"
        :placeholder="t('admin.upstreamCheck.paste.placeholder')"
        data-testid="uc-paste-input"
        @paste="onPaste"
      />
      <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.paste.hint') }}</p>

      <div v-if="candidates.length > 1" class="space-y-2 pt-1" data-testid="uc-candidates">
        <div class="flex items-center justify-between text-xs">
          <span class="text-gray-600 dark:text-gray-300">{{ t('admin.upstreamCheck.paste.found', { n: candidates.length }) }}</span>
          <button type="button" class="text-gray-400 hover:text-gray-600 dark:hover:text-gray-200" @click="candidates = []">
            {{ t('admin.upstreamCheck.paste.clear') }}
          </button>
        </div>
        <div
          v-for="(c, i) in candidates"
          :key="i"
          class="rounded-lg border p-2.5 text-xs transition-colors"
          :class="
            isApplied(c)
              ? 'border-primary-300 bg-primary-50/60 dark:border-primary-700 dark:bg-primary-900/10'
              : 'border-gray-200 dark:border-dark-600'
          "
        >
          <div class="flex items-center gap-2">
            <input
              v-model.trim="c.name"
              type="text"
              class="input h-7 flex-1 px-2 py-0 text-xs"
              :placeholder="t('admin.upstreamCheck.form.namePlaceholder')"
              :aria-label="t('admin.upstreamCheck.form.name')"
            />
            <button type="button" class="btn btn-secondary btn-sm shrink-0" @click="applyCandidate(c)">
              {{ t('admin.upstreamCheck.paste.fill') }}
            </button>
          </div>
          <div class="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-gray-500 dark:text-gray-400">
            <span class="rounded px-1.5 py-0.5" :class="sourceClass(c.source)">{{ t(`admin.upstreamCheck.paste.sources.${c.source}`) }}</span>
            <span class="font-mono text-gray-700 dark:text-gray-300">{{ hostOf(c.base_url) || '-' }}</span>
            <span class="font-mono">{{ maskUpstreamKey(c.api_key) || t('admin.upstreamCheck.paste.noKey') }}</span>
            <span v-if="c.model">· {{ c.model }}</span>
          </div>
        </div>
        <p v-if="candidates.some(c => c.source === 'anthropic')" class="text-xs text-amber-700 dark:text-amber-300">
          {{ t('admin.upstreamCheck.paste.anthropicHint') }}
        </p>
        <button
          type="button"
          class="btn btn-secondary btn-sm w-full"
          :disabled="startingAll || !modulesValid || !candidates.some(c => c.base_url && c.api_key)"
          data-testid="uc-start-all"
          @click="startAll"
        >
          <Icon name="play" size="xs" class="mr-1" />
          {{ t('admin.upstreamCheck.paste.startAll', { n: candidates.filter(c => c.base_url && c.api_key).length }) }}
        </button>
      </div>
    </div>

    <!-- Upstream -->
    <div class="space-y-4 p-5">
      <div>
        <label class="input-label">{{ t('admin.upstreamCheck.form.name') }}</label>
        <input
          v-model.trim="form.name"
          type="text"
          class="input"
          maxlength="100"
          :placeholder="hostOf(form.base_url) || t('admin.upstreamCheck.form.namePlaceholder')"
          data-testid="uc-name"
        />
      </div>
      <div>
        <label class="input-label">{{ t('admin.upstreamCheck.form.baseUrl') }}</label>
        <input
          v-model.trim="form.base_url"
          type="text"
          inputmode="url"
          class="input font-mono text-sm"
          :class="{ 'border-red-400 dark:border-red-500': form.base_url && !urlValid }"
          placeholder="https://api.example.com/v1"
          data-testid="uc-base-url"
        />
        <p v-if="form.base_url && !urlValid" class="mt-1 text-xs text-red-600 dark:text-red-400">{{ t('admin.upstreamCheck.form.invalidUrl') }}</p>
        <p v-else class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.form.baseUrlHint') }}</p>
      </div>
      <div>
        <label class="input-label">{{ t('admin.upstreamCheck.form.apiKey') }}</label>
        <div class="relative">
          <input
            v-model.trim="form.api_key"
            :type="showKey ? 'text' : 'password'"
            class="input pr-10 font-mono text-sm"
            autocomplete="new-password"
            spellcheck="false"
            data-testid="uc-api-key"
          />
          <button
            type="button"
            class="absolute inset-y-0 right-0 flex items-center px-3 text-gray-400 hover:text-gray-600 dark:hover:text-gray-200"
            :aria-label="showKey ? t('admin.upstreamCheck.form.hideKey') : t('admin.upstreamCheck.form.showKey')"
            @click="showKey = !showKey"
          >
            <Icon :name="showKey ? 'eyeOff' : 'eye'" size="sm" />
          </button>
        </div>
        <!-- Connection / model list -->
        <div class="mt-1.5 min-h-[1rem] text-xs" data-testid="uc-lookup">
          <span v-if="lookup.state === 'loading'" class="inline-flex items-center gap-1 text-gray-500 dark:text-gray-400">
            <Icon name="refresh" size="xs" class="animate-spin" />{{ t('admin.upstreamCheck.lookup.loading') }}
          </span>
          <span v-else-if="lookup.state === 'ok'" class="text-emerald-700 dark:text-emerald-400">
            <Icon name="check" size="xs" class="mr-0.5 inline" />{{ t('admin.upstreamCheck.lookup.ok', { n: lookup.models.length }) }}
            <span v-if="!lookup.auto" class="text-amber-700 dark:text-amber-300"> · {{ t('admin.upstreamCheck.lookup.noAuto') }}</span>
          </span>
          <span v-else-if="lookup.state === 'error'" class="break-words text-amber-700 dark:text-amber-300">
            {{ t('admin.upstreamCheck.lookup.failed', { error: lookup.error }) }}
            <button type="button" class="ml-1 underline" @click="runLookup">{{ t('admin.upstreamCheck.lookup.retry') }}</button>
          </span>
          <span v-else class="text-gray-400">{{ t('admin.upstreamCheck.lookup.idle') }}</span>
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('admin.upstreamCheck.form.model') }}</label>
        <input
          v-model.trim="form.model"
          type="text"
          class="input font-mono text-sm"
          list="uc-models"
          :placeholder="lookup.auto ? t('admin.upstreamCheck.form.modelAutoWith', { model: lookup.auto }) : t('admin.upstreamCheck.form.modelAuto')"
          data-testid="uc-model"
        />
        <datalist id="uc-models">
          <option v-for="m in modelOptions" :key="m" :value="m" />
        </datalist>
      </div>

      <details class="group text-sm">
        <summary class="flex cursor-pointer select-none items-center gap-1 text-xs font-medium text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200">
          <Icon name="chevronRight" size="xs" class="transition-transform group-open:rotate-90" />
          {{ t('admin.upstreamCheck.form.advanced') }}
          <span v-if="form.proxy_id || form.expected_model" class="ml-1 h-1.5 w-1.5 rounded-full bg-primary-500" />
        </summary>
        <div class="mt-3 space-y-4">
          <div>
            <label class="input-label">{{ t('admin.upstreamCheck.form.proxy') }}</label>
            <select v-model="form.proxy_id" class="input">
              <option :value="null">{{ t('admin.upstreamCheck.form.noProxy') }}</option>
              <option v-for="p in proxies" :key="p.id" :value="p.id">{{ p.name }} ({{ p.host }}:{{ p.port }})</option>
            </select>
          </div>
          <div>
            <label class="input-label">{{ t('admin.upstreamCheck.form.expectedModel') }}</label>
            <input
              v-model.trim="form.expected_model"
              type="text"
              class="input font-mono text-sm"
              list="uc-models"
              :placeholder="form.model || lookup.auto || '-'"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.form.expectedModelHint') }}</p>
          </div>
        </div>
      </details>
    </div>

    <!-- Modules -->
    <div class="space-y-2 p-5">
      <label class="input-label">{{ t('admin.upstreamCheck.form.modules') }}</label>
      <label
        v-for="m in MODULES"
        :key="m"
        class="flex cursor-pointer gap-3 rounded-lg border p-3 transition-colors"
        :class="
          form.modules.includes(m)
            ? 'border-primary-300 bg-primary-50/60 dark:border-primary-700 dark:bg-primary-900/10'
            : 'border-gray-200 hover:border-gray-300 dark:border-dark-600 dark:hover:border-dark-500'
        "
      >
        <input v-model="form.modules" type="checkbox" :value="m" class="mt-0.5" :data-testid="`uc-module-${m}`" />
        <span class="min-w-0 flex-1">
          <span class="flex items-baseline justify-between gap-2">
            <span class="text-sm font-medium text-gray-900 dark:text-white">{{ t(`admin.upstreamCheck.moduleNames.${m}`) }}</span>
            <span class="shrink-0 text-xs text-gray-400">{{ t(`admin.upstreamCheck.moduleDurations.${m}`) }}</span>
          </span>
          <span class="mt-0.5 block text-xs text-gray-500 dark:text-gray-400">{{ t(`admin.upstreamCheck.moduleHints.${m}`) }}</span>
          <span v-if="m === 'iq' && form.modules.includes('iq')" class="mt-2 flex flex-wrap items-center gap-1.5" @click.prevent>
            <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.form.iqEfforts') }}</span>
            <button
              v-for="e in IQ_EFFORTS"
              :key="e"
              type="button"
              class="rounded-full border px-2 py-0.5 text-xs transition-colors"
              :class="
                form.iq_efforts.includes(e)
                  ? 'border-primary-500 bg-primary-500 text-white'
                  : 'border-gray-300 text-gray-600 hover:border-gray-400 dark:border-dark-500 dark:text-gray-300'
              "
              @click="toggleEffort(e)"
            >
              {{ e }}
            </button>
          </span>
        </span>
      </label>
    </div>

    <!-- Submit -->
    <div class="space-y-2 p-5">
      <button type="submit" class="btn btn-primary w-full" :disabled="submitting || !canSubmit" data-testid="uc-submit">
        <Icon :name="submitting ? 'refresh' : 'play'" size="sm" class="mr-1.5" :class="{ 'animate-spin': submitting }" />
        {{ submitting ? t('admin.upstreamCheck.form.starting') : t('admin.upstreamCheck.form.start') }}
      </button>
      <p class="text-center text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.form.keyNote') }}</p>
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { UpstreamCheckInput, UpstreamCheckJob, UpstreamCheckModule } from '@/api/admin/upstreamChecks'
import type { Proxy } from '@/types'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import Icon from '@/components/icons/Icon.vue'
import {
  maskUpstreamKey,
  parseUpstreamConfig,
  type UpstreamConfigCandidate,
  type UpstreamConfigSource
} from './upstreamConfigParser'

const props = defineProps<{ proxies: Proxy[]; knownModels: string[] }>()
const emit = defineEmits<{ (e: 'started', jobs: UpstreamCheckJob[]): void }>()

const MODULES: UpstreamCheckModule[] = ['modeltrace', 'inject', 'iq']
const IQ_EFFORTS = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max']
const LOOKUP_DEBOUNCE_MS = 700

const { t } = useI18n()
const appStore = useAppStore()

interface CandidateRow extends UpstreamConfigCandidate {
  name: string
}

const form = reactive({
  name: '',
  base_url: '',
  api_key: '',
  model: '',
  expected_model: '',
  proxy_id: null as number | null,
  // ModelTrace and injection by default; IQ is long and ticked on purpose.
  modules: ['modeltrace', 'inject'] as UpstreamCheckModule[],
  iq_efforts: ['low', 'high'] as string[]
})

const pasteText = ref('')
const candidates = ref<CandidateRow[]>([])
const showKey = ref(false)
const submitting = ref(false)
const startingAll = ref(false)

const lookup = reactive({
  state: 'idle' as 'idle' | 'loading' | 'ok' | 'error',
  models: [] as string[],
  auto: '',
  error: ''
})
let lookupTimer: ReturnType<typeof setTimeout> | null = null
let lookupSeq = 0

const hostOf = (raw: string) => {
  try {
    return new URL(raw).host
  } catch {
    return ''
  }
}

const isHttpUrl = (raw: string) => {
  try {
    const u = new URL(raw)
    return (u.protocol === 'http:' || u.protocol === 'https:') && !!u.host
  } catch {
    return false
  }
}

const urlValid = computed(() => isHttpUrl(form.base_url))
const modulesValid = computed(() => form.modules.length > 0 && (!form.modules.includes('iq') || form.iq_efforts.length > 0))
const canSubmit = computed(() => urlValid.value && !!form.api_key && modulesValid.value)
const modelOptions = computed(() => (lookup.state === 'ok' && lookup.models.length ? lookup.models : props.knownModels))

const sourceClass = (source: UpstreamConfigSource) =>
  source === 'anthropic'
    ? 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-300'
    : source === 'openai'
      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
      : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'

const toggleEffort = (e: string) => {
  form.iq_efforts = form.iq_efforts.includes(e) ? form.iq_efforts.filter(x => x !== e) : [...form.iq_efforts, e]
}

// ---- Connection test / model list -------------------------------------------

const resetLookup = () => {
  lookupSeq++
  lookup.state = 'idle'
  lookup.models = []
  lookup.auto = ''
  lookup.error = ''
}

const runLookup = async () => {
  if (lookupTimer) clearTimeout(lookupTimer)
  if (!urlValid.value || form.api_key.length < 8) {
    resetLookup()
    return
  }
  const seq = ++lookupSeq
  lookup.state = 'loading'
  try {
    const res = await adminAPI.upstreamChecks.listModels({
      base_url: form.base_url,
      api_key: form.api_key,
      proxy_id: form.proxy_id
    })
    if (seq !== lookupSeq) return
    lookup.models = res.models
    lookup.auto = res.auto
    lookup.error = ''
    lookup.state = 'ok'
  } catch (error) {
    if (seq !== lookupSeq) return
    lookup.models = []
    lookup.auto = ''
    lookup.error = extractApiErrorMessage(error, t('admin.upstreamCheck.lookup.unknownError'))
    lookup.state = 'error'
  }
}

watch(
  () => [form.base_url, form.api_key, form.proxy_id],
  () => {
    if (lookupTimer) clearTimeout(lookupTimer)
    resetLookup()
    if (urlValid.value && form.api_key.length >= 8) lookupTimer = setTimeout(runLookup, LOOKUP_DEBOUNCE_MS)
  }
)

onBeforeUnmount(() => {
  if (lookupTimer) clearTimeout(lookupTimer)
  lookupSeq++
})

// ---- Paste ------------------------------------------------------------------

const isApplied = (c: CandidateRow) => c.base_url === form.base_url && c.api_key === form.api_key

const applyCandidate = (c: CandidateRow) => {
  form.base_url = c.base_url
  form.api_key = c.api_key
  form.model = c.model
  form.name = c.name
}

const applyPaste = (text: string) => {
  const found = parseUpstreamConfig(text)
  pasteText.value = ''
  if (!found.length) {
    candidates.value = []
    appStore.showError(t('admin.upstreamCheck.paste.none'))
    return
  }
  candidates.value = found.map(c => ({ ...c, name: '' }))
  applyCandidate(candidates.value[0])
}

// Pasting goes straight to detection. If nothing is recognised the text is
// pasted as usual, so it can be seen and fixed by hand.
const onPaste = (event: ClipboardEvent) => {
  const text = event.clipboardData?.getData('text') ?? ''
  if (!parseUpstreamConfig(text).length) return
  event.preventDefault()
  applyPaste(text)
}

// ---- Start ------------------------------------------------------------------

const buildInput = (src: { name: string; base_url: string; api_key: string; model: string; expected_model?: string }): UpstreamCheckInput => ({
  name: src.name,
  base_url: src.base_url,
  api_key: src.api_key,
  model: src.model,
  expected_model: src.expected_model || undefined,
  proxy_id: form.proxy_id,
  modules: MODULES.filter(m => form.modules.includes(m)),
  iq_efforts: form.modules.includes('iq') ? IQ_EFFORTS.filter(e => form.iq_efforts.includes(e)) : undefined
})

const clearUpstream = () => {
  form.name = ''
  form.base_url = ''
  form.api_key = ''
  form.model = ''
  form.expected_model = ''
  showKey.value = false
}

const submit = async () => {
  if (!canSubmit.value || submitting.value) return
  submitting.value = true
  try {
    const job = await adminAPI.upstreamChecks.start(buildInput(form))
    // Drop this upstream from the paste list; it has been started.
    candidates.value = candidates.value.filter(c => !isApplied(c))
    clearUpstream()
    emit('started', [job])
    appStore.showSuccess(t('admin.upstreamCheck.toast.started'))
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.upstreamCheck.toast.startFailed')))
  } finally {
    submitting.value = false
  }
}

// Starts every pasted upstream that has a URL and key, one after another,
// stopping at the first error (usually the running-checks limit).
const startAll = async () => {
  if (startingAll.value) return
  startingAll.value = true
  const started: UpstreamCheckJob[] = []
  try {
    for (const c of candidates.value.filter(x => x.base_url && x.api_key)) {
      try {
        started.push(await adminAPI.upstreamChecks.start(buildInput(c)))
        candidates.value = candidates.value.filter(x => x !== c)
      } catch (error) {
        appStore.showError(extractApiErrorMessage(error, t('admin.upstreamCheck.toast.startFailed')))
        break
      }
    }
  } finally {
    startingAll.value = false
  }
  if (started.length) {
    if (!candidates.value.length) clearUpstream()
    emit('started', started)
    appStore.showSuccess(t('admin.upstreamCheck.toast.startedMany', { n: started.length }))
  }
}
</script>
