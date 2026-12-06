/**
 * Upstream check: run ModelTrace / context injection / IQ probes against a
 * base URL + API key. A finished check can be saved as an account (its
 * results go into the account's history), run again, or deleted. The key is
 * kept in server memory with the check and never returned.
 */
import { apiClient } from '../client'
import type { AccountQualityEvent } from './accounts'

export type UpstreamCheckModule = 'modeltrace' | 'inject' | 'iq'
export type UpstreamCheckStatus = 'running' | 'done' | 'failed' | 'canceled'
export type UpstreamCheckStepStatus = 'pending' | 'running' | 'done' | 'failed' | 'canceled'

export interface UpstreamCheckInput {
  name?: string
  base_url: string
  api_key: string
  /** Empty: the server picks the best model the upstream lists. */
  model?: string
  expected_model?: string
  proxy_id?: number | null
  modules: UpstreamCheckModule[]
  iq_efforts?: string[]
}

export interface UpstreamCheckModelsInput {
  base_url: string
  api_key: string
  proxy_id?: number | null
}

export interface UpstreamCheckModels {
  models: string[]
  /** The model an empty model field resolves to; empty if none can be probed. */
  auto: string
}

export interface UpstreamCheckSaveInput {
  account_name?: string
  group_ids?: number[]
  new_group_name?: string
  concurrency?: number
  schedulable?: boolean
  enable_schedule?: boolean
}

export interface UpstreamCheckStep {
  module: UpstreamCheckModule
  status: UpstreamCheckStepStatus
  error?: string
  done: number
  total: number
  events?: AccountQualityEvent[] | null
  started_at?: string
  finished_at?: string
}

export interface UpstreamCheckJob {
  id: string
  name?: string
  status: UpstreamCheckStatus
  base_url: string
  key_hint: string
  model: string
  expected_model: string
  auto_model?: boolean
  proxy_id?: number | null
  iq_efforts?: string[] | null
  account_id?: number | null
  account_name?: string
  group_ids?: number[] | null
  saved_at?: string
  save_warning?: string
  steps: UpstreamCheckStep[]
  error?: string
  created_at: string
  finished_at?: string
}

const base = '/admin/upstream-checks'

export async function start(input: UpstreamCheckInput): Promise<UpstreamCheckJob> {
  const { data } = await apiClient.post<UpstreamCheckJob>(base, input)
  return data
}

export async function list(): Promise<UpstreamCheckJob[]> {
  const { data } = await apiClient.get<UpstreamCheckJob[]>(base)
  return data || []
}

export async function get(id: string): Promise<UpstreamCheckJob> {
  const { data } = await apiClient.get<UpstreamCheckJob>(`${base}/${id}`)
  return data
}

export async function listModels(input: UpstreamCheckModelsInput): Promise<UpstreamCheckModels> {
  const { data } = await apiClient.post<UpstreamCheckModels>(`${base}/models`, input)
  return { models: data?.models || [], auto: data?.auto || '' }
}

export async function save(id: string, input: UpstreamCheckSaveInput): Promise<UpstreamCheckJob> {
  const { data } = await apiClient.post<UpstreamCheckJob>(`${base}/${id}/save`, input)
  return data
}

export async function rerun(id: string): Promise<UpstreamCheckJob> {
  const { data } = await apiClient.post<UpstreamCheckJob>(`${base}/${id}/rerun`)
  return data
}

export async function cancel(id: string): Promise<UpstreamCheckJob> {
  const { data } = await apiClient.post<UpstreamCheckJob>(`${base}/${id}/cancel`)
  return data
}

export async function remove(id: string): Promise<void> {
  await apiClient.delete(`${base}/${id}`)
}

export const upstreamChecksAPI = { start, list, get, listModels, save, rerun, cancel, remove }

export default upstreamChecksAPI
