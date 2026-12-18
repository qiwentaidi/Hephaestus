import { fetchWithAuth } from '@/lib/api'

export type ScanFindingRetestSource = 'web' | 'js'

export interface ScanFindingRetestRef {
  source: ScanFindingRetestSource
  taskId: string
  version: number
  nativeId: string
}

export interface ScanFindingRetest {
  id: string
  source: string
  taskId: string
  version: number
  nativeId: string
  conversationId: string
  result: 'still_vulnerable' | 'fixed' | 'inconclusive' | string
  summary: string
  evidence: string
  executionRefs?: string[]
  createdAt: string
}

export interface ScanFindingRetestSession {
  id: string
  kind: 'ai' | 'scan' | string
  findingId: string
  findingTitle?: string
  source?: string
  taskId?: string
  version?: number
  conversationId: string
  conversationTitle: string
  conversationStatus: string
  conversationUpdatedAt: string
  createdAt: string
  active: boolean
  completed: boolean
  standalone?: boolean
  retestId?: string
}

export interface ScanFindingRetestPreparation {
  project: { id: string; name: string }
  content: string
  target: string
  finding: {
    source: string
    taskId: string
    version: number
    nativeId: string
    taskName: string
    title: string
    severity: string
    target: string
  }
}

async function parseData<T>(response: Response): Promise<T> {
  const body = await response.json().catch(() => {
    throw new Error(`HTTP ${response.status}: ${response.statusText}`)
  })
  if (!response.ok || !body.success) throw new Error(body.error || `HTTP ${response.status}`)
  return body.data as T
}

export async function prepareScanFindingRetest(
  reference: ScanFindingRetestRef,
  language: string,
): Promise<ScanFindingRetestPreparation> {
  const response = await fetchWithAuth('/api/v1/ai/scan-findings/retest', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...reference, language }),
  })
  return parseData<ScanFindingRetestPreparation>(response)
}

export async function listScanFindingRetests(
  reference: Pick<ScanFindingRetestRef, 'nativeId'>,
  signal?: AbortSignal,
): Promise<ScanFindingRetest[]> {
  const query = new URLSearchParams({ id: reference.nativeId })
  const response = await fetchWithAuth(`/api/v1/ai/scan-findings/retests?${query.toString()}`, {
    cache: 'no-store',
    signal,
  })
  return parseData<ScanFindingRetest[]>(response)
}

export async function listScanFindingRetestSessions(
  reference: Pick<ScanFindingRetestRef, 'nativeId'>,
  signal?: AbortSignal,
): Promise<ScanFindingRetestSession[]> {
  const query = new URLSearchParams({ id: reference.nativeId })
  const response = await fetchWithAuth(`/api/v1/ai/scan-findings/retest-sessions?${query.toString()}`, {
    cache: 'no-store',
    signal,
  })
  return parseData<ScanFindingRetestSession[]>(response)
}
