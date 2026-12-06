/**
 * Pulls upstream base URLs, API keys and models out of pasted configuration:
 * shell exports (ANTHROPIC_BASE_URL="..."), JSON (settings.json, "baseURL": "..."),
 * TOML (base_url = "..."), or plain text containing a URL and a key.
 *
 * Each key is paired with the nearest URL before it (or the first URL after it),
 * so one paste can hold several configurations. Nothing here is sent anywhere.
 */

/** Where a key came from: Claude Code settings, OpenAI/Codex config, or neither. */
export type UpstreamConfigSource = 'anthropic' | 'openai' | 'generic'

export interface UpstreamConfigCandidate {
  base_url: string
  api_key: string
  model: string
  source: UpstreamConfigSource
}

interface Hit {
  index: number
  value: string
  source?: UpstreamConfigSource
}

const URL_KEYS = new Set([
  'anthropic_base_url',
  'openai_base_url',
  'base_url',
  'baseurl',
  'api_base',
  'api_base_url',
  'openai_api_base'
])

const KEY_KEYS = new Set([
  'anthropic_auth_token',
  'anthropic_api_key',
  'openai_api_key',
  'experimental_bearer_token',
  'api_key',
  'apikey',
  'auth_token',
  'bearer_token'
])

const MODEL_KEYS = new Set(['model', 'anthropic_model', 'openai_model'])

const sourceOf = (name: string): UpstreamConfigSource => {
  if (name.startsWith('anthropic_')) return 'anthropic'
  if (name.startsWith('openai_') || name === 'experimental_bearer_token') return 'openai'
  return 'generic'
}

// key: value / key = value / "key": "value" / export KEY="value", with optional quotes.
const ASSIGNMENT = /["']?([A-Za-z_][A-Za-z0-9_-]*)["']?\s*[:=]\s*(?:"([^"\n]*)"|'([^'\n]*)'|([^\s"',}\]]+))/g
const BARE_KEY = /\bsk-[A-Za-z0-9_-]{16,}/g
const BARE_URL = /https?:\/\/[^\s"'`<>,)\]}]+/g

const cleanUrl = (raw: string) => raw.trim().replace(/\/+$/, '')

const isHttpUrl = (raw: string) => {
  try {
    const u = new URL(raw)
    return (u.protocol === 'http:' || u.protocol === 'https:') && !!u.host
  } catch {
    return false
  }
}

// Values such as "${ANTHROPIC_API_KEY}" or "<your-key>" are placeholders, not keys.
const isPlausibleKey = (raw: string) => raw.length >= 8 && !/[\s${}<>]/.test(raw)

const nearestBefore = (hits: Hit[], index: number): Hit | undefined => {
  let found: Hit | undefined
  for (const h of hits) {
    if (h.index <= index) found = h
    else break
  }
  return found
}

const nearestAfter = (hits: Hit[], index: number): Hit | undefined => hits.find(h => h.index > index)

const nearest = (hits: Hit[], index: number): Hit | undefined => nearestBefore(hits, index) ?? nearestAfter(hits, index)

export function parseUpstreamConfig(text: string): UpstreamConfigCandidate[] {
  const urls: Hit[] = []
  const keys: Hit[] = []
  const models: Hit[] = []

  for (const m of text.matchAll(ASSIGNMENT)) {
    const name = m[1].toLowerCase()
    const value = (m[2] ?? m[3] ?? m[4] ?? '').trim()
    const index = m.index ?? 0
    if (!value) continue
    if (URL_KEYS.has(name) && isHttpUrl(value)) {
      urls.push({ index, value: cleanUrl(value) })
    } else if (KEY_KEYS.has(name) && isPlausibleKey(value)) {
      keys.push({ index, value, source: sourceOf(name) })
    } else if (MODEL_KEYS.has(name) && /^[A-Za-z0-9._:/-]+$/.test(value)) {
      models.push({ index, value })
    }
  }

  // Nothing named like a key or URL: fall back to values that look like one.
  if (keys.length === 0) {
    for (const m of text.matchAll(BARE_KEY)) keys.push({ index: m.index ?? 0, value: m[0] })
  }
  if (urls.length === 0) {
    for (const m of text.matchAll(BARE_URL)) {
      if (isHttpUrl(m[0])) urls.push({ index: m.index ?? 0, value: cleanUrl(m[0]) })
    }
  }

  const out: UpstreamConfigCandidate[] = []
  const seen = new Set<string>()
  const add = (base_url: string, api_key: string, model: string, source: UpstreamConfigSource) => {
    // "https://x" and "https://x/v1" reach the same API: the gateway adds /v1.
    const id = `${base_url.replace(/\/v1$/, '')}\u0000${api_key}`
    if (seen.has(id)) return
    seen.add(id)
    out.push({ base_url, api_key, model, source })
  }

  for (const key of keys) {
    const url = nearest(urls, key.index)
    const model = nearest(models, key.index)
    add(url?.value ?? '', key.value, model?.value ?? '', key.source ?? 'generic')
  }

  // A URL with no key anywhere is still useful: the user can add the key.
  if (keys.length === 0 && urls.length > 0) {
    const model = models[0]?.value ?? ''
    add(urls[0].value, '', model, 'generic')
  }

  return out
}

/** First three and last four characters, for display. Never the whole key. */
export function maskUpstreamKey(key: string): string {
  const k = key.trim()
  if (k.length <= 8) return k ? '****' : ''
  return `${k.slice(0, 3)}…${k.slice(-4)}`
}
