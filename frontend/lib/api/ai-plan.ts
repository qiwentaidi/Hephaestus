import { fetchWithAuth } from '@/lib/api'
import { auditMaterialRequest, type APKReport } from '@/lib/api/audit-material'

export const ORCHESTRATION_RUN_PREFIX = 'orchestration:'
export const LEGACY_ORCHESTRATION_RUN_PREFIX = 'artex:'

/** Task scenario. Legacy servers omit it; treat an absent value as pentest. */
export type AIPlanScenario = 'pentest' | 'codeaudit' | 'apkaudit'

export function isOrchestrationRunId(id?: string | null): boolean {
  return Boolean(id && (id.startsWith(ORCHESTRATION_RUN_PREFIX) || id.startsWith(LEGACY_ORCHESTRATION_RUN_PREFIX)))
}

export interface AIPlanRun {
  engine?: 'legacy' | 'orchestration'
  readOnly?: boolean
  id: string
  projectId: string
  /** Absent on runs created before scenarios existed; those are pentest runs. */
  scenario?: AIPlanScenario
  /** Absolute source directory on the server; set only for codeaudit runs. */
  sourcePath?: string
  plannerConversationId: string
  /** Human-facing 主控 conversation for this run; empty for runs created before Phase 2. */
  controllerConversationId?: string
  objective: string
  scopeJson?: string
  status: 'planning' | 'waiting' | 'pausing' | 'paused' | 'blocked' | 'completed' | 'failed' | 'cancelled' | string
  plannerProviderId?: string
  plannerModel?: string
  workerProviderId?: string
  workerModel?: string
  maxWorkers: number
  /** Optional hard cap; 0 means the planner may delegate unlimited workers. */
  maxTotalWorkers: number
  /** Consecutive idle planner rounds; exceeding the reminder budget blocks the run. */
  idleRounds?: number
  wakePending?: boolean
  summary?: string
  error?: string
  createdAt: string
  updatedAt: string
  completedAt?: string | null
}

export interface AIPlanItem {
  id: string
  runId: string
  seq: number
  batchNo: number
  title: string
  instruction: string
  target: string
  scopeJson?: string
  status: 'pending' | 'running' | 'paused' | 'completed' | 'failed' | 'cancelled' | 'blocked' | string
  childConversationId?: string
  resultSummary?: string
  error?: string
  createdAt: string
  startedAt?: string | null
  completedAt?: string | null
}

export interface AIPlanAgentRole {
  conversationId: string
  role: 'controller' | 'planner' | 'worker' | string
  parentConversationId?: string
  planRunId?: string
}

export interface AIPlanConversation {
  id: string
  projectId: string
  title: string
  target: string
  mode: string
  status: string
}

export interface AIPlanDirective {
  id: string
  runId: string
  kind: 'hint' | 'goal' | 'constraint' | string
  content: string
  status: string
  createdBy: string
  createdAt: string
}

export interface AIPlanRunDetail {
  run: AIPlanRun
  items: AIPlanItem[]
  plannerConversation?: AIPlanConversation
  controllerConversation?: AIPlanConversation
  directives?: AIPlanDirective[]
  project: { id: string; name: string; description?: string; status?: string }
  agentRoles: AIPlanAgentRole[]
  /** Native task ids whose blackboard this run inherits read-only. */
  sourceTaskIds?: string[]
}

export interface AIPlanRunListItem {
  run: AIPlanRun
  project: { id: string; name: string; description?: string; status?: string }
  items?: AIPlanItem[]
  /** Native task ids whose blackboard this run inherits read-only. */
  sourceTaskIds?: string[]
}

export interface AIPlanRunSummary extends AIPlanRunListItem {
  itemCounts: Record<string, number>
  itemTotal: number
  planItemMatch: boolean
}

/**
 * Lightweight list projection: the server clips summary/error to a preview and
 * omits the full instruction, so a 250-item run stays a few hundred bytes a row.
 */
export type AIPlanItemRow = Pick<AIPlanItem, 'id' | 'seq' | 'title' | 'target' | 'instruction' | 'status' | 'completedAt'> & {
  childConversationId?: string
  summary?: string
  error?: string
}

export interface AIPlanItemRows {
  items: AIPlanItemRow[]
  apkReport?: APKReport
  summary?: string
  error?: string
}

export interface CreateAIPlanRunRequest {
  projectId?: string
  objective: string
  /**
   * Optional asset list. The native engine lifts the test scope out of the
   * objective itself (add_task_scope), so an objective that names a finding or a
   * system is enough; a declared list is only forwarded when a caller has one.
   */
  targets?: string[]
  projectName?: string
  scope?: string[]
  /** Task scenario; omitted means pentest for backward compatibility. */
  scenario?: AIPlanScenario
  /** Absolute source directory on the server; required when scenario is codeaudit. */
  sourcePath?: string
  materialURL?: string
  plannerProviderId?: string
  plannerModel?: string
  workerProviderId?: string
  workerModel?: string
  maxWorkers?: number
  maxTotalWorkers?: number
  /** Native orchestration task ids to inherit read-only (up to 8). */
  sourceTaskIds?: string[]
}

async function parse<T>(response: Response): Promise<T> {
  const body = await response.json().catch(() => null)
  if (!response.ok || !body?.success) {
    throw new Error(body?.error || `AI plan request failed (HTTP ${response.status})`)
  }
  return body.data as T
}

export async function createAIPlanRun(payload: CreateAIPlanRunRequest, file?: File): Promise<AIPlanRunDetail> {
  const response = await fetchWithAuth('/api/v1/ai/plan-runs', auditMaterialRequest(payload, file))
  return parse<AIPlanRunDetail>(response)
}

export interface AIPlanRunPage {
  items: AIPlanRunListItem[]
  total: number
  page: number
  pageSize: number
  hasMore: boolean
}

export async function listAIPlanRuns(params: { projectId?: string; page?: number; pageSize?: number } = {}): Promise<AIPlanRunPage> {
  const query = new URLSearchParams()
  if (params.projectId) query.set('projectId', params.projectId)
  if (params.page) query.set('page', String(params.page))
  if (params.pageSize) query.set('pageSize', String(params.pageSize))
  const suffix = query.toString()
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs${suffix ? `?${suffix}` : ''}`, { cache: 'no-store' })
  const data = await parse<Partial<AIPlanRunPage>>(response)
  const items = Array.isArray(data.items) ? data.items : []
  // Older servers omit paging metadata; treat the response as one complete page.
  const pageSize = typeof data.pageSize === 'number' && data.pageSize > 0 ? data.pageSize : items.length || params.pageSize || 1
  const page = typeof data.page === 'number' && data.page > 0 ? data.page : params.page || 1
  const total = typeof data.total === 'number' && data.total >= items.length ? data.total : items.length
  return { items, total, page, pageSize, hasMore: typeof data.hasMore === 'boolean' ? data.hasMore : false }
}

export async function listAIPlanRunSummaries(search = '', signal?: AbortSignal, projectId = ''): Promise<AIPlanRunSummary[]> {
  const params = new URLSearchParams({ view: 'summary' })
  if (search) params.set('search', search)
  if (projectId) params.set('projectId', projectId)
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs?${params}`, { cache: 'no-store', signal })
  const data = await parse<{ items: (Omit<AIPlanRunSummary, 'project'> & { projectName: string })[] }>(response)
  return data.items.map(({ projectName, ...item }) => ({
    ...item, project: { id: item.run.projectId, name: projectName },
  }))
}

export async function listAIPlanItemRows(runId: string, search: string, signal: AbortSignal): Promise<AIPlanItemRows> {
  const query = search ? `?search=${encodeURIComponent(search)}` : ''
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(runId)}/items${query}`, { cache: 'no-store', signal })
  return parse<AIPlanItemRows>(response)
}

export async function getAIPlanItem(runId: string, itemId: string, signal: AbortSignal): Promise<AIPlanItem> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(runId)}/items/${encodeURIComponent(itemId)}`, { cache: 'no-store', signal })
  return parse<AIPlanItem>(response)
}

export async function getAIPlanRun(id: string): Promise<AIPlanRunDetail> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(id)}`, { cache: 'no-store' })
  return parse<AIPlanRunDetail>(response)
}

/**
 * Attaches the per-run 主控 conversation if it does not exist yet (runs created
 * before Phase 2) and returns the run snapshot.
 */
export async function ensureAIPlanRunController(id: string): Promise<AIPlanRunDetail> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(id)}/controller`, {
    method: 'POST',
  })
  return parse<AIPlanRunDetail>(response)
}

export async function cancelAIPlanRun(id: string): Promise<AIPlanRunDetail> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(id)}/cancel`, {
    method: 'POST',
  })
  return parse<AIPlanRunDetail>(response)
}

export async function pauseAIPlanRun(id: string): Promise<AIPlanRunDetail & { stopPending?: boolean }> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(id)}/pause`, { method: 'POST' })
  return parse<AIPlanRunDetail & { stopPending?: boolean }>(response)
}

export async function resumeAIPlanRun(id: string): Promise<{ id: string; status: string; projectionPending?: boolean }> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(id)}/resume`, { method: 'POST' })
  return parse<{ id: string; status: string; projectionPending?: boolean }>(response)
}

export async function deleteAIPlanRun(id: string): Promise<void> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  await parse<null>(response)
}

/**
 * One row of a run's test scope. Static review (code audit / APK review) carries
 * a single repo/app row describing its material, never a network host. The native
 * engine registers the rows the agent inferred (`agent`), the material or assets
 * it inserted (`auto`), and the operator's additions (`manual`); together they
 * are the run's authorization boundary.
 */
export interface AIPlanScopeRow {
  id: number
  kind: 'root_domain' | 'subdomain' | 'ip' | 'cidr' | 'company' | 'icp' | 'keyword' | 'repo' | 'app' | string
  value: string
  source: 'agent' | 'auto' | 'manual' | string
  reason?: string
}

async function parseScope(response: Response): Promise<AIPlanScopeRow[]> {
  const data = await parse<{ scope?: AIPlanScopeRow[] }>(response)
  return Array.isArray(data.scope) ? data.scope : []
}

export async function listAIPlanScope(runId: string, signal?: AbortSignal): Promise<AIPlanScopeRow[]> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(runId)}/scope`, { cache: 'no-store', signal })
  return parseScope(response)
}

export async function addAIPlanScope(runId: string, payload: { kind: string; value: string; reason?: string }): Promise<AIPlanScopeRow[]> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(runId)}/scope`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
  return parseScope(response)
}

export async function deleteAIPlanScope(runId: string, scopeId: number): Promise<AIPlanScopeRow[]> {
  const response = await fetchWithAuth(`/api/v1/ai/plan-runs/${encodeURIComponent(runId)}/scope/${scopeId}`, {
    method: 'DELETE',
  })
  return parseScope(response)
}
