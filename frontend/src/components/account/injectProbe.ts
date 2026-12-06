import type { InjectProbeDetail } from '@/api/admin/accounts'

type Translate = (key: string, ...args: any[]) => string

/** Badge colours by injection verdict. */
export const injectVerdictClass = (verdict: string) => {
  switch (verdict) {
    case 'clean':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'injected':
    case 'intermittent':
      return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
    case 'codex_injected':
      return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-300'
    case 'inconclusive':
    case 'error':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  }
}

/** What the upstream adds when a Codex request has no instructions. */
export const codexDefaultLabel = (t: Translate, d: InjectProbeDetail) => {
  if (!d.codex_default) return '-'
  const label = t(`admin.accounts.quality.inject.codexDefaults.${d.codex_default}`, d.codex_default)
  return d.codex_default_tokens ? `${label} (+${d.codex_default_tokens})` : label
}

/** Largest extra on any plain request, the number shown in compact views. */
export const maxPlainExtra = (d: InjectProbeDetail) => {
  const list = d.plain_extras ?? []
  return list.length ? Math.max(...list) : null
}

export const formatProbeDuration = (ms?: number) => {
  if (typeof ms !== 'number' || !Number.isFinite(ms)) return '-'
  if (ms < 1000) return `${ms}ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`
  return `${Math.floor(ms / 60000)}m${Math.round((ms % 60000) / 1000)}s`
}
