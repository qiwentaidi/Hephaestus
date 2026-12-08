import { fetchWithAuth } from '@/lib/api'

/** Legacy pentest role identifiers. Native roles use their agent key instead. */
export type AgentPromptRole = 'pentest' | 'planner' | 'worker' | 'controller'

export interface AgentPrompt {
  /**
   * Stable backend identity. Pentest roles use their role name; native agents
   * (including the code-audit roles) use the hephaestus_orchestration agent key.
   */
  key: string
  role: string
  prompt: string
  defaultPrompt: string
  version: number
  customized: boolean
  updatedAt: string
}

export function agentPromptKey(item: AgentPrompt): string {
  return item.key || item.role
}

export async function listAgentPrompts(): Promise<AgentPrompt[]> {
  const response = await fetchWithAuth('/api/v1/ai/agent-prompts')
  const result = await response.json()
  if (!response.ok || !result.success || !Array.isArray(result.data)) throw new Error('load_failed')
  return result.data
}

export async function saveAgentPrompt(item: AgentPrompt, prompt: string, reset = false): Promise<AgentPrompt> {
  const response = await fetchWithAuth(`/api/v1/ai/agent-prompts/${encodeURIComponent(agentPromptKey(item))}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ prompt, version: item.version, reset }),
  })
  const result = await response.json()
  if (!response.ok || !result.success) throw new Error(result.code || 'save_failed')
  return result.data
}
