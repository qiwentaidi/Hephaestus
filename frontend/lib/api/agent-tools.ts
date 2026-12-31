import { fetchWithAuth } from '@/lib/api'

// Scenario-specific visibility keys, e.g. planner, codeaudit_planner,
// apkaudit_worker. The value is free-form so new scenarios do not need a
// client release first.
export type AgentToolRole = string
export type AgentToolSource = 'platform' | 'system' | 'mcp'

export interface AgentTool {
  name: string
  title: string
  description: string
  source: AgentToolSource
  /** Globally enabled (AI capability switch, or MCP server + tool switches). */
  enabled: boolean
  /** Available in this runtime (background tasks / interactive shell features). */
  available: boolean
  serverId?: string
  serverName?: string
}

export interface AgentToolVisibilityConfig {
  roles: AgentToolRole[]
  tools: AgentTool[]
  /** Tool catalog per scenario (pentest / codeaudit / apkaudit). */
  scenarios?: Record<string, AgentTool[]>
  /** Disabled tool names per role. Missing names are visible. */
  visibility: Record<string, string[]>
  /** Program default disabled tool names per role, used by "restore defaults". */
  defaults?: Record<string, string[]>
}

export async function listAgentTools(): Promise<AgentToolVisibilityConfig> {
  const response = await fetchWithAuth('/api/v1/mcp/agent-tool-visibility')
  const result = await response.json()
  if (!response.ok || !result.success || !result.data) throw new Error('load_failed')
  return result.data as AgentToolVisibilityConfig
}

export async function saveAgentTools(visibility: Record<AgentToolRole, string[]>): Promise<void> {
  const response = await fetchWithAuth('/api/v1/mcp/agent-tool-visibility', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ visibility }),
  })
  const result = await response.json()
  if (!response.ok || !result.success) throw new Error(result.error || 'save_failed')
}
