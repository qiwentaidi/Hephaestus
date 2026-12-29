import { fetchWithAuth } from '@/lib/api'

export type ExecutionMode = 'auto' | 'isolated' | 'local'
export type ExecutionAuthMode = 'token' | 'socket-session'
export type ExecutionSource = 'env' | 'settings' | 'none'

export interface ExecutionConfig {
  mode: ExecutionMode
  effectiveMode: ExecutionMode
  modeSource: ExecutionSource
  executorUrl: string
  executorAuth: ExecutionAuthMode
  tokenConfigured: boolean
  endpointSource: ExecutionSource
  envOverride: boolean
}

export interface ExecutionConfigPayload {
  mode: ExecutionMode
  executorUrl: string
  executorAuth: ExecutionAuthMode
  executorToken: string
}

export interface ExecutionDeploymentPlan {
  available: boolean
  reason?: string
  phase?: 'waiting' | 'installing' | 'verifying' | 'connected' | 'timeout' | 'failed' | 'changed'
  events?: { phase: string; at: number }[]
  container?: boolean
  expires?: number
  command?: string
}

async function readResult(response: Response) {
  const result = await response.json().catch(() => ({}))
  if (!response.ok || !result.success) {
    throw new Error(result.error || result.message || `HTTP ${response.status}`)
  }
  return result
}

export async function getExecutionConfig(): Promise<ExecutionConfig> {
  const response = await fetchWithAuth('/api/v1/config/execution')
  const result = await readResult(response)
  if (!result.data) throw new Error('execution config missing')
  return result.data
}

export async function saveExecutionConfig(payload: ExecutionConfigPayload): Promise<ExecutionConfig> {
  const response = await fetchWithAuth('/api/v1/config/execution', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
  const result = await readResult(response)
  if (!result.data) throw new Error('execution config missing')
  return result.data
}

export async function testExecutionConfig(payload: ExecutionConfigPayload): Promise<string> {
  const response = await fetchWithAuth('/api/v1/config/execution/test', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
  const result = await readResult(response)
  return result.message || ''
}

export async function getExecutionDeploymentPlan(status = false): Promise<ExecutionDeploymentPlan> {
  const response = await fetchWithAuth('/api/v1/config/execution/deployment' + (status ? '?status=1' : ''), { cache: 'no-store' })
  const result = await readResult(response)
  if (!result.data) throw new Error('execution deployment plan missing')
  return result.data
}

export interface ExecutorUpdate {
  configured: boolean
  connected: boolean
  managed: boolean
  legacy?: boolean
  pendingImage?: boolean
  deployment: 'native' | 'compose' | 'remote' | 'custom' | 'installed'
  version: string
  mode: 'worker' | 'shared' | ''
  arch: string
  workerMatches?: boolean
  active: number
  latest: string
  checked: number
  available: boolean
  job: { phase?: string; version?: string; error?: string }
}

export async function getExecutorUpdate(force = false): Promise<ExecutorUpdate> {
  const response = await fetchWithAuth('/api/v1/config/execution/update' + (force ? '?refresh=1' : ''), { cache: 'no-store' })
  return (await readResult(response)).data
}

export async function startExecutorUpdate(version: string) {
  await readResult(await fetchWithAuth('/api/v1/config/execution/update', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ version }),
  }))
}

export async function saveExecutionMode(mode: ExecutionMode): Promise<ExecutionConfig> {
  return (await readResult(await fetchWithAuth('/api/v1/config/execution', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode, modeOnly: true }),
  }))).data
}

export async function beginExecutionDeployment(mode: ExecutionMode): Promise<ExecutionDeploymentPlan> {
  return (await readResult(await fetchWithAuth('/api/v1/config/execution/deployment', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode: mode === 'local' ? 'auto' : mode }),
  }))).data
}

export async function unbindExecution(): Promise<ExecutionConfig> {
  return (await readResult(await fetchWithAuth('/api/v1/config/execution/deployment', { method: 'DELETE' }))).data
}
