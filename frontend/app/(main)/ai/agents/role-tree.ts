import type { Locale } from '@/lib/i18n/locales/zh'
import { agentPromptKey, type AgentPrompt } from '@/lib/api/agent-prompts'

type AgentPromptCopy = Locale['agentPrompts']
type AgentRoleCopy = AgentPromptCopy['roles'][keyof AgentPromptCopy['roles']]
const SHARED_ROLES = ['planner', 'worker', 'controller'] as const
type SharedRole = (typeof SHARED_ROLES)[number]

export const SCENARIO_ROLES = {
  pentest: { planner: 'planner', worker: 'worker', controller: 'controller' },
  codeaudit: { planner: 'codeaudit_planner', worker: 'codeaudit_worker', controller: 'codeaudit_mainagent' },
  apkaudit: { planner: 'apkaudit_planner', worker: 'apkaudit_worker', controller: 'apkaudit_mainagent' },
} as const satisfies Record<string, Record<SharedRole, string>>
type Scenario = keyof typeof SCENARIO_ROLES
const SCENARIOS = Object.keys(SCENARIO_ROLES) as Scenario[]
export type RoleGroup = Scenario | 'dialogue'
const ROLE_GROUPS: RoleGroup[] = ['dialogue', ...SCENARIOS]
const roleInfo = new Map<string, { group: RoleGroup; role: string }>([
  ['pentest', { group: 'dialogue', role: 'pentest' }],
])
for (const group of SCENARIOS) {
  for (const role of SHARED_ROLES) roleInfo.set(SCENARIO_ROLES[group][role], { group, role })
}

export function groupForKey(key: string): RoleGroup {
  return roleInfo.get(key)?.group ?? 'dialogue'
}

export function roleForKey(key: string): string {
  return roleInfo.get(key)?.role ?? key
}

export function roleCopyFor(copy: AgentPromptCopy, key: string): AgentRoleCopy {
  const roles = copy.roles as Record<string, AgentRoleCopy | undefined>
  return roles[key] ?? { name: key, description: '' }
}

export function buildRoleGroups(
  items: AgentPrompt[],
  drafts: Record<string, string>,
  copy: AgentPromptCopy,
  query: string,
) {
  const keyword = query.trim().toLowerCase()
  const byKey = new Map(items.map(entry => [agentPromptKey(entry), entry]))
  return ROLE_GROUPS.map(group => {
    const title = group === 'dialogue' ? copy.groups.dialogue : copy.scenarios[group]
    const keys = group === 'dialogue' ? ['pentest'] : SHARED_ROLES.map(role => SCENARIO_ROLES[group][role])
    const entries = keys.flatMap(key => {
      const entry = byKey.get(key)
      if (!entry) return []
      if (!keyword) return [entry]
      const { name, description } = roleCopyFor(copy, key)
      const text = `${title} ${name} ${description} ${drafts[key] ?? entry.prompt}`
      return text.toLowerCase().includes(keyword) ? [entry] : []
    })
    return { group, title, entries }
  }).filter(group => group.entries.length > 0)
}
