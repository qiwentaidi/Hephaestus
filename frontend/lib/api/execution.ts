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
  executorUrl?: string
  executorAuth?: ExecutionAuthMode
  image?: string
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

export async function getExecutionDeploymentPlan(): Promise<ExecutionDeploymentPlan> {
  const response = await fetchWithAuth('/api/v1/config/execution/deployment')
  const result = await readResult(response)
  if (!result.data) throw new Error('execution deployment plan missing')
  return result.data
}
