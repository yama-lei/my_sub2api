export type GroupDetailRange = '1h' | '6h' | '24h' | '7d'

export const GROUP_DETAIL_RANGES: GroupDetailRange[] = ['1h', '6h', '24h', '7d']

const RANGE_HOURS: Record<GroupDetailRange, number> = { '1h': 1, '6h': 6, '24h': 24, '7d': 168 }

const localDate = (d: Date) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

/** Calendar dates covering the range, for the date-based dashboard endpoints. */
export function rangeDates(range: GroupDetailRange, now = new Date()) {
  const start = new Date(now.getTime() - RANGE_HOURS[range] * 3600_000)
  return { start_date: localDate(start), end_date: localDate(now) }
}

export const formatMs = (v: number | null | undefined) =>
  typeof v !== 'number' ? '-' : v >= 1000 ? `${(v / 1000).toFixed(2)}s` : `${Math.round(v)}ms`

export const formatTps = (v: number | null | undefined) => (typeof v === 'number' ? v.toFixed(1) : '-')

export const formatPercent = (ratio: number | null | undefined) =>
  typeof ratio === 'number' ? `${(ratio * 100).toFixed(ratio > 0 && ratio < 0.1 ? 2 : 1)}%` : '-'

export type GroupVerdict = 'idle' | 'healthy' | 'warning' | 'critical'

/** Overall verdict from the error rates (0-1) and whether any account can serve. */
export function groupVerdict(input: {
  requests: number
  errorRate: number
  upstreamErrorRate: number
  available: number
  total: number
}): GroupVerdict {
  if (input.total > 0 && input.available === 0) return 'critical'
  if (input.requests === 0) return 'idle'
  const worst = Math.max(input.errorRate, input.upstreamErrorRate)
  if (worst >= 0.05) return 'critical'
  if (worst >= 0.01) return 'warning'
  return 'healthy'
}

export const CHART_PALETTE = ['#3b82f6', '#10b981', '#f59e0b', '#8b5cf6', '#ef4444', '#06b6d4', '#ec4899', '#84cc16', '#9ca3af']
