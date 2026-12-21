import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import ts from 'typescript'

const code = readFileSync(new URL('../app/(main)/ai/agents/role-tree.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(code, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
})
const exports = {}
const agentPromptKey = item => item.key || item.role
new Function('require', 'exports', compiled.outputText)(() => ({ agentPromptKey }), exports)
const { buildRoleGroups, groupForKey, roleForKey } = exports
const copy = {
  groups: { dialogue: '通用对话' },
  scenarios: { pentest: '渗透编排', codeaudit: '代码审计', apkaudit: '移动端测试' },
  roles: {},
}
const keys = [
  'pentest', 'planner', 'worker', 'controller',
  'codeaudit_planner', 'codeaudit_worker', 'codeaudit_mainagent',
  'apkaudit_planner', 'apkaudit_worker', 'apkaudit_mainagent',
]
const items = keys.map(key => ({ key, role: roleForKey(key), prompt: 'original' })).reverse()
const search = (query, drafts = {}) => buildRoleGroups(items, drafts, copy, query)

test('groups ten roles in display order and keeps native role identities distinct', () => {
  const groups = search('')
  assert.deepEqual(groups.map(g => g.title), ['通用对话', '渗透编排', '代码审计', '移动端测试'])
  assert.deepEqual(groups.flatMap(g => g.entries.map(agentPromptKey)), keys)
  assert.equal(groupForKey('pentest'), 'dialogue')
  assert.equal(groupForKey('planner'), 'pentest')
  assert.equal(groupForKey('codeaudit_mainagent'), 'codeaudit')
  assert.equal(roleForKey('apkaudit_mainagent'), 'controller')
})

test('search spans groups and matches only the appropriate draft', () => {
  assert.deepEqual(search(' Worker ').flatMap(g => g.entries.map(agentPromptKey)), ['worker', 'codeaudit_worker', 'apkaudit_worker'])
  assert.equal(search('移动端测试')[0].entries.length, 3)
  assert.deepEqual(search('edited', { codeaudit_worker: 'Edited' })[0].entries.map(agentPromptKey), ['codeaudit_worker'])
  assert.deepEqual(search('missing'), [])
})

test('absent scenarios are omitted and legacy roles still work', () => {
  const groups = buildRoleGroups([{ role: 'worker', prompt: '' }], {}, copy, '')
  assert.deepEqual(groups.map(g => g.group), ['pentest'])
})
