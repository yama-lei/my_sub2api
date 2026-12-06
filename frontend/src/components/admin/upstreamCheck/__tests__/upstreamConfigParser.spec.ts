import { describe, expect, it } from 'vitest'
import { maskUpstreamKey, parseUpstreamConfig } from '../upstreamConfigParser'

const KEY_A = 'sk-test-aaaaaaaaaaaaaaaaaaaa'
const KEY_B = 'sk-test-bbbbbbbbbbbbbbbbbbbb'
const KEY_C = 'sk-test-cccccccccccccccccccc'

describe('parseUpstreamConfig', () => {
  it('reads shell exports', () => {
    const text = `export ANTHROPIC_BASE_URL="https://relay.example.com"
export ANTHROPIC_AUTH_TOKEN="${KEY_A}"
export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`
    expect(parseUpstreamConfig(text)).toEqual([
      { base_url: 'https://relay.example.com', api_key: KEY_A, model: '', source: 'anthropic' }
    ])
  })

  it('reads JSON settings with env and camelCase keys', () => {
    const text = `{
  "env": {
    "ANTHROPIC_BASE_URL": "https://relay.example.com/",
    "ANTHROPIC_AUTH_TOKEN": "${KEY_A}"
  }
}
{ "baseURL": "https://other.example.com/v1", "apiKey": "${KEY_B}" }`
    expect(parseUpstreamConfig(text)).toEqual([
      { base_url: 'https://relay.example.com', api_key: KEY_A, model: '', source: 'anthropic' },
      { base_url: 'https://other.example.com/v1', api_key: KEY_B, model: '', source: 'generic' }
    ])
  })

  it('reads TOML, ignores model_catalog_url and review_model, and takes model', () => {
    const text = `model_provider = "OpenAI"
model = "gpt-6.1-sol"
review_model = "gpt-6.1-review"

[model_providers.OpenAI]
base_url = "https://toml.example.com/v1"
model_catalog_url = "https://toml.example.com/v1/models"
experimental_bearer_token = "${KEY_C}"`
    expect(parseUpstreamConfig(text)).toEqual([
      { base_url: 'https://toml.example.com/v1', api_key: KEY_C, model: 'gpt-6.1-sol', source: 'openai' }
    ])
  })

  it('pairs each key with the nearest URL and dedupes repeats', () => {
    const text = `export ANTHROPIC_BASE_URL="https://a.example.com"
export ANTHROPIC_AUTH_TOKEN="${KEY_A}"
{ "baseURL": "https://a.example.com", "apiKey": "${KEY_A}" }
{ "baseURL": "https://b.example.com/v1", "apiKey": "${KEY_B}" }`
    const out = parseUpstreamConfig(text)
    expect(out.map(c => [c.base_url, c.api_key])).toEqual([
      ['https://a.example.com', KEY_A],
      ['https://b.example.com/v1', KEY_B]
    ])
  })

  it('skips placeholder values', () => {
    expect(parseUpstreamConfig('ANTHROPIC_AUTH_TOKEN="${KEY}"\nANTHROPIC_BASE_URL="https://x.example.com"')).toEqual([
      { base_url: 'https://x.example.com', api_key: '', model: '', source: 'generic' }
    ])
  })

  it('falls back to bare sk- keys and URLs in free text', () => {
    const text = `use https://free.example.com with ${KEY_B} please`
    expect(parseUpstreamConfig(text)).toEqual([
      { base_url: 'https://free.example.com', api_key: KEY_B, model: '', source: 'generic' }
    ])
  })

  it('treats a URL with and without /v1 as the same upstream', () => {
    const text = `ANTHROPIC_BASE_URL="https://same.example.com"
ANTHROPIC_AUTH_TOKEN="${KEY_A}"
base_url = "https://same.example.com/v1"
api_key = "${KEY_A}"`
    expect(parseUpstreamConfig(text)).toHaveLength(1)
  })

  it('returns nothing for unrelated text', () => {
    expect(parseUpstreamConfig('hello world')).toEqual([])
  })
})

describe('maskUpstreamKey', () => {
  it('keeps only the ends of a key', () => {
    expect(maskUpstreamKey(KEY_A)).toBe('sk-…aaaa')
    expect(maskUpstreamKey('short')).toBe('****')
    expect(maskUpstreamKey('')).toBe('')
  })
})
