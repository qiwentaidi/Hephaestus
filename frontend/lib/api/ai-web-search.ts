import { fetchWithAuth } from '@/lib/api'

export type AIWebSearchBackend =
  | 'cleversee'
  | 'searxng'
  | 'ddgs'
  | 'brave-free'
  | 'tavily'
  | 'deepseek'
  | 'deepseek-search'
  | 'qwen-search'

export interface AIWebSearchOptions {
  enabled: boolean
  backend: AIWebSearchBackend
  proxy: string
  fallbackEnabled: boolean
  fallback: AIWebSearchBackend
  independent: boolean
  deepSeekBaseUrl: string
  cleverSeeEngine: string
  searxngBaseUrl: string
}

export interface AIWebSearchSettings extends AIWebSearchOptions {
  deepSeekKeySet: boolean
  cleverSeeKeySet: boolean
  braveKeySet: boolean
  tavilyKeySet: boolean
}

export interface AIWebSearchResult {
  title: string
  url: string
  description: string
  position: number
}

export interface AIWebSearchUpdate extends AIWebSearchOptions {
  deepSeekApiKey?: string
  cleverSeeApiKey?: string
  braveApiKey?: string
  tavilyApiKey?: string
}

async function readPayload<T>(response: Response): Promise<T> {
  const result = await response.json().catch(() => ({}))
  if (!response.ok || !result.success) {
    throw new Error(result.error || result.message || `HTTP ${response.status}`)
  }
  return result.data as T
}

export async function getAIWebSearchSettings(): Promise<AIWebSearchSettings> {
  return readPayload<AIWebSearchSettings>(await fetchWithAuth('/api/v1/config/ai/web-search'))
}

export async function saveAIWebSearchSettings(input: AIWebSearchUpdate): Promise<AIWebSearchSettings> {
  return readPayload<AIWebSearchSettings>(await fetchWithAuth('/api/v1/config/ai/web-search', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  }))
}

export async function testAIWebSearch(input: AIWebSearchUpdate): Promise<AIWebSearchResult[]> {
  return readPayload<AIWebSearchResult[]>(await fetchWithAuth('/api/v1/config/ai/web-search/test', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  }))
}
