/**
 * Upstream check: run ModelTrace / context injection / IQ probes against a
 * base URL + API key, optionally saving it as an (unschedulable) account.
 */
import { apiClient } from '../client'
import type { AccountQualityEvent } from './accounts'

export type UpstreamCheckModule = 'modeltrace' | 'inject' | 'iq'

export interface UpstreamCheckInput {
  name?: string
  base_url: string
  api_key: string
  model: string
  expected_model?: string
  proxy_id?: number | null
  modules: UpstreamCheckModule[]
  iq_efforts?: string[]
  save?: boolean
  account_name?: string
  group_ids?: number[]
  new_group_name?: string
  enable_schedule?: boolean
}

export interface UpstreamCheckStep {
  module: UpstreamCheckModule
  status: 'pending' | 'running' | 'done' | 'failed'
  error?: string
  events?: AccountQualityEvent[] | null
  started_at?: string
  finished_at?: string
}

export interface UpstreamCheckJob {
  id: string
  name?: string
  status: 'running' | 'done' | 'failed'
  base_url: string
  key_hint: string
  model: string
  proxy_id?: number | null
  account_id?: number | null
  group_ids?: number[] | null
  steps: UpstreamCheckStep[]
  error?: string
  created_at: string
  finished_at?: string
}

export async function start(input: UpstreamCheckInput): Promise<UpstreamCheckJob> {
  const { data } = await apiClient.post<UpstreamCheckJob>('/admin/upstream-checks', input)
  return data
}

export async function list(): Promise<UpstreamCheckJob[]> {
  const { data } = await apiClient.get<UpstreamCheckJob[]>('/admin/upstream-checks')
  return data || []
}

export async function get(id: string): Promise<UpstreamCheckJob> {
  const { data } = await apiClient.get<UpstreamCheckJob>(`/admin/upstream-checks/${id}`)
  return data
}

export const upstreamChecksAPI = { start, list, get }

export default upstreamChecksAPI
