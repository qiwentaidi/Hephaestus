import type { CallableMCPTool } from '@/lib/api/ai-mcp-tools'

export type ComposerCommandGroup = 'mode' | 'scan' | 'evidence' | 'execution' | 'extension' | 'other'

export const COMPOSER_COMMAND_GROUP_ORDER: ComposerCommandGroup[] = [
  'mode', 'scan', 'evidence', 'execution', 'extension', 'other',
]

// Curated tools shown before the user types a search. Keep each group short so
// the menu stays scannable; "browse all" exposes the complete catalog.
export const COMPOSER_CURATED_TOOL_NAMES = [
  'attack_surface_create_webscan_task',
  'attack_surface_create_portscan_task',
  'subdomain_create_task',
  'attack_surface_create_jsscan_task',
  'api_doc_test_create_task',
  'retest_vulnerability',
  'generate_target_test_report',
  'attack_surface_list_scan_results',
]

export type ComposerCommandSubmenu = {
  id: string
  anchorToolName: string
  childToolNames: string[]
}

// Capability families with several tools collapse into one parent row. The
// anchor tool is what the parent row used to open before it received children.
export const COMPOSER_COMMAND_SUBMENUS: ComposerCommandSubmenu[] = [
  {
    id: 'jsscan',
    anchorToolName: 'attack_surface_create_jsscan_task',
    childToolNames: [
      'attack_surface_create_jsscan_task',
      'attack_surface_get_jsscan_overview',
      'attack_surface_search_jsscan_operations',
      'attack_surface_search_jsscan_resources',
      'attack_surface_search_jsscan_vulnerabilities',
      'attack_surface_get_jsscan_evidence',
      'attack_surface_export_jsscan_openapi',
    ],
  },
  {
    id: 'api-doc-test',
    anchorToolName: 'api_doc_test_create_task',
    childToolNames: [
      'api_doc_test_create_task',
      'api_doc_test_list_tasks',
      'api_doc_test_get_task',
      'api_doc_test_list_results',
      'api_doc_test_get_result',
      'api_doc_test_retest_task',
    ],
  },
]

const TOOL_GROUPS: Record<string, ComposerCommandGroup> = {
  // 侦察与扫描
  dns_lookup: 'scan',
  dnslog: 'scan',
  space_engine_search: 'scan',
  space_engine_native_search: 'scan',
  waybackurls: 'scan',
  subdomain_create_task: 'scan',
  attack_surface_create_webscan_task: 'scan',
  attack_surface_create_portscan_task: 'scan',
  attack_surface_create_jsscan_task: 'scan',
  attack_surface_create_dirscan_task: 'scan',
  attack_surface_create_crack_task: 'scan',
  nuclei: 'scan',
  sqlmap: 'scan',
  jwt_bruteforce: 'scan',
  'http-framework-test': 'scan',
  miniprogram_list_programs: 'scan',
  miniprogram_decompile: 'scan',
  api_doc_test_create_task: 'scan',
  api_doc_test_retest_task: 'scan',

  // 结果与验证
  attack_surface_get_scan_task: 'evidence',
  attack_surface_list_scan_results: 'evidence',
  attack_surface_read_reference: 'evidence',
  subdomain_get_task: 'evidence',
  subdomain_list_results: 'evidence',
  attack_surface_get_jsscan_overview: 'evidence',
  attack_surface_search_jsscan_vulnerabilities: 'evidence',
  attack_surface_search_jsscan_operations: 'evidence',
  attack_surface_search_jsscan_resources: 'evidence',
  attack_surface_get_jsscan_evidence: 'evidence',
  attack_surface_export_jsscan_openapi: 'evidence',
  search_findings: 'evidence',
  search_project_facts: 'evidence',
  get_project_fact: 'evidence',
  get_exploration_graph: 'evidence',
  expand_digest: 'evidence',
  nuclei_list_templates: 'evidence',
  nuclei_read_template: 'evidence',
  jwt_list_dictionaries: 'evidence',
  retest_vulnerability: 'evidence',
  record_vulnerability_retest: 'evidence',
  record_vulnerability: 'evidence',
  update_vulnerability: 'evidence',
  generate_target_test_report: 'evidence',
  add_intent: 'evidence',
  update_intent: 'evidence',
  update_exploration_goal: 'evidence',
  update_todo_plan: 'evidence',
  upsert_project_fact: 'evidence',
  api_doc_test_get_task: 'evidence',
  api_doc_test_list_tasks: 'evidence',
  api_doc_test_list_results: 'evidence',
  api_doc_test_get_result: 'evidence',

  // 执行环境
  Bash: 'execution',
  TaskOutput: 'execution',
  TaskList: 'execution',
  TaskStop: 'execution',
  Monitor: 'execution',
  shell_open: 'execution',
  shell_send: 'execution',
  shell_read: 'execution',
  shell_close: 'execution',
  shell_list: 'execution',
  Read: 'execution',
  Write: 'execution',
  Edit: 'execution',
  MultiEdit: 'execution',
  LS: 'execution',
  Glob: 'execution',
  Grep: 'execution',
  sleep: 'execution',
  read_tool_output: 'execution',
  'execute-python-script': 'execution',
  'install-python-package': 'execution',
}

export function composerToolGroup(tool: Pick<CallableMCPTool, 'name' | 'source'>): ComposerCommandGroup {
  if (tool.source === 'external') return 'extension'
  return TOOL_GROUPS[tool.name] ?? 'other'
}
