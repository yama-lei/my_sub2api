<template>
  <AppLayout>
    <div class="grid grid-cols-1 gap-6 xl:grid-cols-[26rem_1fr]" data-testid="upstream-check-view">
      <!-- Form -->
      <form class="card space-y-4 p-5" autocomplete="off" @submit.prevent="submit">
        <div>
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.upstreamCheck.title') }}</h2>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.description') }}</p>
        </div>

        <div class="space-y-2 rounded border border-dashed border-gray-300 p-3 dark:border-dark-600" data-testid="uc-paste">
          <label class="input-label mb-0">{{ t('admin.upstreamCheck.paste.label') }}</label>
          <textarea
            v-model="pasteText"
            rows="3"
            class="input font-mono text-xs"
            spellcheck="false"
            :placeholder="t('admin.upstreamCheck.paste.placeholder')"
            data-testid="uc-paste-input"
            @paste="onPaste"
          />
          <div class="flex items-start justify-between gap-2">
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.paste.hint') }}</p>
            <button type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="!pasteText.trim()" @click="applyPaste(pasteText)">
              {{ t('admin.upstreamCheck.paste.parse') }}
            </button>
          </div>
          <div v-if="candidates.length" class="space-y-1.5 border-t border-gray-100 pt-2 dark:border-dark-700" data-testid="uc-candidates">
            <div v-for="(c, i) in candidates" :key="i" class="flex flex-wrap items-center gap-2 text-xs">
              <input v-model.trim="c.name" type="text" class="input w-36 py-1 text-xs" :placeholder="hostOf(c.base_url) || '-'" />
              <span class="min-w-0 truncate font-mono text-gray-700 dark:text-gray-300">{{ c.base_url || '-' }}</span>
              <span class="font-mono text-gray-400">{{ maskUpstreamKey(c.api_key) || '-' }}</span>
              <span v-if="c.model" class="text-gray-500 dark:text-gray-400">· {{ c.model }}</span>
              <button type="button" class="btn btn-secondary btn-sm ml-auto" @click="useCandidate(c)">
                {{ t('admin.upstreamCheck.paste.use') }}
              </button>
            </div>
            <button type="button" class="text-xs text-gray-500 hover:underline dark:text-gray-400" @click="candidates = []">
              {{ t('admin.upstreamCheck.paste.clear') }}
            </button>
          </div>
        </div>

        <div>
          <label class="input-label">{{ t('admin.upstreamCheck.name') }}</label>
          <input v-model.trim="form.name" type="text" class="input" :placeholder="t('admin.upstreamCheck.namePlaceholder')" data-testid="uc-name" />
        </div>

        <div>
          <label class="input-label">{{ t('admin.upstreamCheck.baseUrl') }}</label>
          <input v-model.trim="form.base_url" type="url" class="input" placeholder="https://example.com/v1" required data-testid="uc-base-url" />
        </div>
        <div>
          <label class="input-label">{{ t('admin.upstreamCheck.apiKey') }}</label>
          <input
            v-model.trim="form.api_key"
            type="password"
            class="input"
            autocomplete="new-password"
            required
            data-testid="uc-api-key"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.apiKeyHint') }}</p>
        </div>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="input-label">{{ t('admin.upstreamCheck.model') }}</label>
            <input v-model.trim="form.model" type="text" class="input" list="uc-models" placeholder="gpt-6.2-sol" required data-testid="uc-model" />
            <datalist id="uc-models">
              <option v-for="m in knownModels" :key="m" :value="m" />
            </datalist>
          </div>
          <div>
            <label class="input-label">{{ t('admin.upstreamCheck.expectedModel') }}</label>
            <input v-model.trim="form.expected_model" type="text" class="input" list="uc-models" :placeholder="form.model || '-'" />
          </div>
        </div>
        <div>
          <label class="input-label">{{ t('admin.upstreamCheck.proxy') }}</label>
          <select v-model="form.proxy_id" class="input">
            <option :value="null">{{ t('admin.upstreamCheck.noProxy') }}</option>
            <option v-for="p in proxies" :key="p.id" :value="p.id">{{ p.name }} ({{ p.host }}:{{ p.port }})</option>
          </select>
        </div>

        <div>
          <label class="input-label">{{ t('admin.upstreamCheck.modules') }}</label>
          <div class="space-y-1.5 text-sm">
            <label v-for="m in MODULES" :key="m" class="flex items-start gap-2">
              <input v-model="form.modules" type="checkbox" :value="m" class="mt-1" :data-testid="`uc-module-${m}`" />
              <span>
                <span class="font-medium text-gray-900 dark:text-white">{{ t(`admin.upstreamCheck.moduleNames.${m}`) }}</span>
                <span class="block text-xs text-gray-500 dark:text-gray-400">{{ t(`admin.upstreamCheck.moduleHints.${m}`) }}</span>
              </span>
            </label>
          </div>
          <div v-if="form.modules.includes('iq')" class="mt-2 flex flex-wrap gap-x-3 gap-y-1 pl-6 text-sm">
            <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quality.iq.efforts') }}:</span>
            <label v-for="e in IQ_EFFORTS" :key="e" class="inline-flex items-center gap-1">
              <input v-model="form.iq_efforts" type="checkbox" :value="e" />
              <span>{{ e }}</span>
            </label>
          </div>
        </div>

        <div class="space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700">
          <div class="flex items-center justify-between gap-4">
            <div>
              <label class="input-label mb-0">{{ t('admin.upstreamCheck.save') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.saveHint') }}</p>
            </div>
            <Toggle v-model="form.save" data-testid="uc-save" :aria-label="t('admin.upstreamCheck.save')" />
          </div>
          <template v-if="form.save">
            <div>
              <label class="input-label">{{ t('admin.upstreamCheck.accountName') }}</label>
              <input v-model.trim="form.account_name" type="text" class="input" :placeholder="hostOf(form.base_url) || '-'" />
            </div>
            <div>
              <label class="input-label">{{ t('admin.upstreamCheck.groups') }}</label>
              <div class="max-h-40 space-y-1 overflow-y-auto rounded border border-gray-200 p-2 text-sm dark:border-dark-600">
                <label v-for="g in groups" :key="g.id" class="flex items-center gap-2">
                  <input v-model="form.group_ids" type="checkbox" :value="g.id" />
                  <span>{{ g.name }}</span>
                  <span class="text-xs text-gray-400">#{{ g.id }}</span>
                </label>
                <p v-if="!groups.length" class="text-xs text-gray-400">{{ t('admin.upstreamCheck.noGroups') }}</p>
              </div>
            </div>
            <div>
              <label class="input-label">{{ t('admin.upstreamCheck.newGroup') }}</label>
              <input v-model.trim="form.new_group_name" type="text" class="input" :placeholder="t('admin.upstreamCheck.newGroupPlaceholder')" />
            </div>
            <label class="flex items-start gap-2 text-sm">
              <input v-model="form.enable_schedule" type="checkbox" class="mt-1" />
              <span>
                {{ t('admin.upstreamCheck.enableSchedule') }}
                <span class="block text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.enableScheduleHint') }}</span>
              </span>
            </label>
          </template>
        </div>

        <button type="submit" class="btn btn-primary w-full" :disabled="submitting || !canSubmit" data-testid="uc-submit">
          <Icon name="play" size="sm" class="mr-1.5" />
          {{ submitting ? t('admin.upstreamCheck.starting') : t('admin.upstreamCheck.start') }}
        </button>
      </form>

      <!-- Jobs -->
      <div class="space-y-4">
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.upstreamCheck.recent') }}</h3>
          <button type="button" class="btn btn-secondary btn-sm" @click="loadJobs">
            <Icon name="refresh" size="xs" class="mr-1" />{{ t('common.refresh') }}
          </button>
        </div>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.upstreamCheck.recentHint') }}</p>
        <div v-if="!jobs.length" class="card p-6 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.upstreamCheck.empty') }}
        </div>

        <div v-for="job in jobs" :key="job.id" class="card space-y-3 p-4" :data-testid="`uc-job-${job.id}`">
          <div class="flex flex-wrap items-center gap-2 text-sm">
            <span class="rounded px-1.5 py-0.5 text-xs font-medium" :class="statusClass(job.status)">
              {{ t(`admin.upstreamCheck.status.${job.status}`, job.status) }}
            </span>
            <span v-if="job.name" class="font-medium text-gray-900 dark:text-white">{{ job.name }}</span>
            <span class="font-mono text-gray-900 dark:text-white">{{ job.base_url }}</span>
            <span class="font-mono text-xs text-gray-400">{{ job.key_hint }}</span>
            <span class="text-gray-500 dark:text-gray-400">· {{ job.model }}</span>
            <span class="ml-auto text-xs text-gray-400">{{ formatDate(job.created_at) }}</span>
          </div>
          <p v-if="job.account_id" class="text-xs text-gray-600 dark:text-gray-300">
            {{ t('admin.upstreamCheck.savedAs', { id: job.account_id }) }}
            <router-link to="/admin/accounts" class="text-primary-600 hover:underline dark:text-primary-400">
              {{ t('admin.upstreamCheck.openAccounts') }}
            </router-link>
          </p>
          <p v-else class="text-xs text-gray-400">{{ t('admin.upstreamCheck.notSaved') }}</p>

          <div v-for="step in job.steps" :key="step.module" class="rounded border border-gray-100 p-3 dark:border-dark-700">
            <div class="flex items-center gap-2 text-sm">
              <span class="font-medium text-gray-900 dark:text-white">{{ t(`admin.upstreamCheck.moduleNames.${step.module}`) }}</span>
              <span class="rounded px-1.5 py-0.5 text-xs" :class="statusClass(step.status)">
                <Icon v-if="step.status === 'running'" name="refresh" size="xs" class="mr-0.5 inline animate-spin" />
                {{ t(`admin.upstreamCheck.status.${step.status}`, step.status) }}
              </span>
              <span v-if="step.started_at && step.finished_at" class="text-xs text-gray-400">
                {{ formatProbeDuration(new Date(step.finished_at).getTime() - new Date(step.started_at).getTime()) }}
              </span>
            </div>
            <p v-if="step.error" class="mt-1 break-words text-xs text-amber-700 dark:text-amber-300">{{ step.error }}</p>

            <!-- ModelTrace -->
            <template v-if="step.module === 'modeltrace'">
              <div v-for="(ev, i) in step.events || []" :key="i" class="mt-2 text-xs">
                <span class="rounded px-1.5 py-0.5 font-medium" :class="traceClass(ev.verdict)">
                  {{ t(`admin.accounts.quality.verdicts.${ev.verdict}`, ev.verdict) }}
                </span>
                <span class="ml-2 text-gray-700 dark:text-gray-300">{{ traceSummary(ev) }}</span>
                <p v-if="ev.detail?.reject_reason_zh || ev.detail?.reject_reason || ev.detail?.error" class="mt-1 text-gray-500 dark:text-gray-400">
                  {{ ev.detail?.reject_reason_zh || ev.detail?.reject_reason || ev.detail?.error }}
                </p>
              </div>
            </template>

            <!-- Context injection -->
            <template v-else-if="step.module === 'inject'">
              <div v-for="(ev, i) in step.events || []" :key="i" class="mt-2 text-xs">
                <InjectVerdictBadge :event="ev" />
                <div class="mt-2">
                  <InjectProbeDetailView :event="ev" />
                </div>
              </div>
            </template>

            <!-- IQ -->
            <template v-else-if="step.module === 'iq'">
              <div v-if="step.events?.length" class="mt-2 flex flex-wrap gap-1.5 text-xs">
                <span
                  v-for="(ev, i) in step.events"
                  :key="i"
                  class="rounded bg-gray-100 px-1.5 py-0.5 dark:bg-dark-700"
                  :title="iqTitle(ev)"
                >
                  {{ t(`admin.accounts.quality.iq.suites.${ev.detail?.suite}`, ev.detail?.suite || '-') }} · {{ ev.detail?.effort }}
                  <span class="font-mono font-semibold">{{ typeof ev.score === 'number' ? ev.score.toFixed(1) : '×' }}</span>
                </span>
              </div>
            </template>
          </div>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AccountQualityEvent } from '@/api/admin/accounts'
import type { UpstreamCheckInput, UpstreamCheckJob, UpstreamCheckModule } from '@/api/admin/upstreamChecks'
import {
  maskUpstreamKey,
  parseUpstreamConfig,
  type UpstreamConfigCandidate
} from '@/components/account/upstreamConfigParser'
import type { AdminGroup, Proxy } from '@/types'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import InjectVerdictBadge from '@/components/account/InjectVerdictBadge.vue'
import InjectProbeDetailView from '@/components/account/InjectProbeDetailView.vue'
import { formatProbeDuration } from '@/components/account/injectProbe'

const MODULES: UpstreamCheckModule[] = ['modeltrace', 'inject', 'iq']
const IQ_EFFORTS = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max']
const POLL_MS = 5000

const { t } = useI18n()
const appStore = useAppStore()

interface FormState extends Required<Omit<UpstreamCheckInput, 'proxy_id' | 'expected_model' | 'name'>> {
  name: string
  expected_model: string
  proxy_id: number | null
}

interface CandidateRow extends UpstreamConfigCandidate {
  name: string
}

const form = reactive<FormState>({
  name: '',
  base_url: '',
  api_key: '',
  model: '',
  expected_model: '',
  proxy_id: null,
  // ModelTrace and injection by default; IQ is long and ticked on purpose.
  modules: ['modeltrace', 'inject'],
  iq_efforts: ['low', 'high'],
  save: false,
  account_name: '',
  group_ids: [],
  new_group_name: '',
  enable_schedule: false
})

const knownModels = ref<string[]>([])
const proxies = ref<Proxy[]>([])
const groups = ref<AdminGroup[]>([])
const jobs = ref<UpstreamCheckJob[]>([])
const submitting = ref(false)
const pasteText = ref('')
const candidates = ref<CandidateRow[]>([])
let pollTimer: ReturnType<typeof setTimeout> | null = null

const canSubmit = computed(
  () =>
    !!form.base_url &&
    !!form.api_key &&
    !!form.model &&
    form.modules.length > 0 &&
    (!form.modules.includes('iq') || form.iq_efforts.length > 0) &&
    (!form.save || form.group_ids.length > 0 || !!form.new_group_name)
)

const hostOf = (raw: string) => {
  try {
    return new URL(raw).host
  } catch {
    return ''
  }
}

// Fills the form from one detected configuration; the name is the candidate's label.
const useCandidate = (c: CandidateRow) => {
  form.base_url = c.base_url
  if (c.api_key) form.api_key = c.api_key
  if (c.model) form.model = c.model
  form.name = c.name || hostOf(c.base_url)
}

const applyPaste = (text: string) => {
  const found = parseUpstreamConfig(text)
  pasteText.value = ''
  if (!found.length) {
    candidates.value = []
    appStore.showError(t('admin.upstreamCheck.paste.none'))
    return
  }
  candidates.value = found.map(c => ({ ...c, name: hostOf(c.base_url) }))
  useCandidate(candidates.value[0])
  if (found.length > 1) appStore.showSuccess(t('admin.upstreamCheck.paste.found', { n: found.length }))
}

// Pasting goes straight to detection. If nothing is recognised, the text is
// left to paste normally so the user can see it and fix it by hand.
const onPaste = (event: ClipboardEvent) => {
  const text = event.clipboardData?.getData('text') ?? ''
  if (!parseUpstreamConfig(text).length) return
  event.preventDefault()
  applyPaste(text)
}

const submit = async () => {
  if (!canSubmit.value) return
  submitting.value = true
  try {
    const input: UpstreamCheckInput = {
      name: form.name,
      base_url: form.base_url,
      api_key: form.api_key,
      model: form.model,
      expected_model: form.expected_model || undefined,
      proxy_id: form.proxy_id,
      modules: MODULES.filter(m => form.modules.includes(m)),
      iq_efforts: IQ_EFFORTS.filter(e => form.iq_efforts.includes(e)),
      save: form.save
    }
    if (form.save) {
      Object.assign(input, {
        account_name: form.account_name,
        group_ids: form.group_ids,
        new_group_name: form.new_group_name,
        enable_schedule: form.enable_schedule
      })
    }
    const job = await adminAPI.upstreamChecks.start(input)
    // The key is not kept in the page once the check has started.
    form.api_key = ''
    candidates.value = []
    jobs.value = [job, ...jobs.value.filter(j => j.id !== job.id)]
    appStore.showSuccess(t('admin.upstreamCheck.started'))
    if (form.save && form.new_group_name) void loadGroups()
    schedulePoll()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.upstreamCheck.failed')))
  } finally {
    submitting.value = false
  }
}

const loadJobs = async () => {
  try {
    jobs.value = await adminAPI.upstreamChecks.list()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.upstreamCheck.loadFailed')))
  }
}

const loadGroups = async () => {
  try {
    groups.value = await adminAPI.groups.getAll('openai')
  } catch {
    groups.value = []
  }
}

const schedulePoll = () => {
  if (pollTimer) clearTimeout(pollTimer)
  if (!jobs.value.some(j => j.status === 'running')) return
  pollTimer = setTimeout(async () => {
    await loadJobs()
    schedulePoll()
  }, POLL_MS)
}

const statusClass = (status: string) => {
  switch (status) {
    case 'done':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'failed':
      return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
    case 'running':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}
const traceClass = (verdict: string) => {
  if (verdict === 'pass') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  if (verdict === 'fail') return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
}
const pct = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? `${Math.round(v * 100)}%` : '')
const traceSummary = (ev: AccountQualityEvent) => {
  const d = (ev.detail || {}) as Record<string, any>
  if (d.accepted && d.accepted_model) return `${d.accepted_model} ${pct(d.prediction_probability)}`.trim()
  if (d.prediction) return `${t('admin.accounts.modelCheck.closest')} ${d.prediction} ${pct(d.prediction_probability)}`.trim()
  return ev.requested_model
}
const iqTitle = (ev: AccountQualityEvent) => {
  const d = (ev.detail || {}) as Record<string, any>
  return [
    `${d.correct_turns ?? 0}/${d.graded_turns ?? 0}`,
    d.errors ? t('admin.accounts.quality.iq.errorsShort', { n: d.errors }) : '',
    formatProbeDuration(d.duration_ms),
    d.error || ''
  ]
    .filter(Boolean)
    .join(' · ')
}
const formatDate = (value?: string) => (value ? new Date(value).toLocaleString() : '-')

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
  if (pollTimer) clearTimeout(pollTimer)
})
</script>
