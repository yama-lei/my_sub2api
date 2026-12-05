<template>
  <main class="flex min-h-screen items-center justify-center bg-gray-50 px-4 py-10 dark:bg-dark-950">
    <section class="card w-full max-w-md p-6 sm:p-8" aria-labelledby="connect-consent-title" :aria-busy="loading || submitting || redirecting">
      <p v-if="loading || redirecting" role="status" class="py-10 text-center text-sm text-gray-500 dark:text-gray-400">
        {{ redirecting && consent ? t('mcp.connectRedirecting', { name: consent.client_name }) : t('mcp.consentLoading') }}
      </p>
      <div v-else-if="previewError" class="space-y-4">
        <h1 id="connect-consent-title" class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('mcp.connectPageTitle') }}</h1>
        <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ previewError }}</p>
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.consentRetryHint') }}</p>
      </div>
      <form v-else-if="consent" class="space-y-6" @submit.prevent="decide(true)">
        <div>
          <h1 id="connect-consent-title" class="text-xl font-semibold text-gray-900 dark:text-white">
            {{ t('mcp.connectTitle', { name: consent.client_name }) }}
          </h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('mcp.connectDescription') }}</p>
        </div>

        <p v-if="authStore.user?.email" class="rounded-lg bg-gray-50 px-3.5 py-2.5 text-sm text-gray-700 break-all dark:bg-dark-900 dark:text-gray-200">
          {{ t('mcp.signedInAs', { email: authStore.user.email }) }}
        </p>

        <ul class="space-y-2.5 rounded-xl border border-gray-200 bg-gray-50/70 p-4 text-sm text-gray-700 dark:border-dark-700 dark:bg-dark-900/70 dark:text-gray-200">
          <li class="flex items-start gap-2.5">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-primary-500" aria-hidden="true" />
            <span>{{ t('mcp.connectPermProfile') }}</span>
          </li>
          <li class="flex items-start gap-2.5">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-primary-500" aria-hidden="true" />
            <span>{{ t('mcp.connectPermKey') }}</span>
          </li>
        </ul>

        <div class="space-y-1 text-xs text-gray-500 dark:text-gray-400">
          <p>{{ t('mcp.connectReturnTo', { origin: redirectOrigin }) }}</p>
          <p>{{ t('mcp.connectNoAdminNote') }}</p>
        </div>

        <p v-if="submitError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ submitError }}</p>

        <div class="flex justify-end gap-3 border-t border-gray-100 pt-5 dark:border-dark-700">
          <button data-testid="deny" type="button" class="btn btn-secondary" :disabled="submitting" @click="decide(false)">
            {{ t('mcp.connectCancel') }}
          </button>
          <button data-testid="approve" type="submit" class="btn btn-primary" :disabled="submitting">
            {{ submitting ? t('common.processing') : t('mcp.connectApprove') }}
          </button>
        </div>
      </form>
    </section>
  </main>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { mcpAPI, type MCPAuthorization, type MCPConsent } from '@/api/mcp'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const route = useRoute()
const authStore = useAuthStore()
const loading = ref(true)
const redirecting = ref(false)
const submitting = ref(false)
const previewError = ref('')
const submitError = ref('')
const consent = ref<MCPConsent | null>(null)
let authorization: MCPAuthorization | null = null
let generation = 0
const redirectOrigin = computed(() => (consent.value ? new URL(consent.value.redirect_uri).origin : ''))

function errorMessage(error: unknown, fallback: string): string {
  const message = (error as { message?: unknown } | null)?.message
  return typeof message === 'string' && message ? message : fallback
}

function parseAuthorization(): MCPAuthorization {
  const required = ['response_type', 'client_id', 'redirect_uri', 'code_challenge', 'code_challenge_method'] as const
  const known = [...required, 'resource', 'scope', 'state', 'prompt']
  const values: Record<string, string> = {}
  for (const key of known) {
    const value = route.query[key]
    if (value === undefined) continue
    if (typeof value !== 'string' || value.length > 4096) {
      throw new Error(t('mcp.invalidRequest'))
    }
    values[key] = value
  }
  if (
    required.some((key) => !values[key]) ||
    values.response_type !== 'code' ||
    values.code_challenge_method !== 'S256' ||
    !/^[A-Za-z0-9_-]{43}$/.test(values.code_challenge)
  ) {
    throw new Error(t('mcp.invalidRequest'))
  }
  values.scope = 'connect'
  return values as unknown as MCPAuthorization
}

function matchesRedirect(expectedURI: string, actualURL: string): boolean {
  try {
    const expected = new URL(expectedURI)
    const actual = new URL(actualURL)
    return expected.origin === actual.origin && expected.pathname === actual.pathname
  } catch {
    return false
  }
}

async function loadConsent(): Promise<void> {
  const current = ++generation
  loading.value = true
  redirecting.value = false
  submitting.value = false
  previewError.value = ''
  submitError.value = ''
  consent.value = null
  authorization = null
  try {
    const request = parseAuthorization()
    const result = await mcpAPI.previewAuthorization({ ...request })
    if (current !== generation) return
    if (result.client_id !== request.client_id || result.redirect_uri !== request.redirect_uri || result.scope !== 'connect') {
      throw new Error(t('mcp.invalidRequest'))
    }
    authorization = Object.freeze({ ...request })
    consent.value = result
    if (result.auto_redirect_url && matchesRedirect(request.redirect_uri, result.auto_redirect_url)) {
      redirecting.value = true
      window.location.replace(result.auto_redirect_url)
      return
    }
  } catch (error) {
    if (current === generation) previewError.value = errorMessage(error, t('mcp.consentLoadFailed'))
  } finally {
    if (current === generation) loading.value = false
  }
}

async function decide(approved: boolean): Promise<void> {
  if (loading.value || submitting.value || !authorization || !consent.value) return
  const current = generation
  submitting.value = true
  submitError.value = ''
  try {
    const result = await mcpAPI.authorize({
      authorization,
      approved,
      scope: 'connect',
      read_only: false
    })
    if (current !== generation) return
    if (!result.redirect_url || !matchesRedirect(authorization.redirect_uri, result.redirect_url)) {
      throw new Error(t('mcp.invalidRedirect'))
    }
    redirecting.value = true
    window.location.replace(result.redirect_url)
  } catch (error) {
    if (current === generation) {
      submitError.value = errorMessage(error, t('mcp.consentSubmitFailed'))
      submitting.value = false
    }
  }
}

watch(() => route.fullPath, () => void loadConsent(), { immediate: true })
onBeforeUnmount(() => {
  generation++
})
</script>
