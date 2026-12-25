import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import ts from 'typescript'

const read = path => readFileSync(new URL(`../app/(main)/ai/workbench/${path}`, import.meta.url), 'utf8')
const exports = {}
const { outputText } = ts.transpileModule(read('reference-targets.ts'), {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
})
new Function('exports', outputText)(exports)
const { referenceTargets } = exports

test('task previews render readable targets and keep the count separate from truncated addresses', () => {
  assert.deepEqual(referenceTargets('["https://example.org/a,b"]', 'zh'), { preview: 'https://example.org/a,b', count: '' })
  assert.deepEqual(referenceTargets('["a"," b ","","c"]', 'zh'), { preview: 'a、b', count: '等 3 个目标' })
  assert.deepEqual(referenceTargets('a\r\nb\nc', 'en'), { preview: 'a, b', count: 'of 3 targets' })
  assert.deepEqual(referenceTargets('[]', 'zh'), { preview: '', count: '' })
  assert.equal(referenceTargets('[::1]', 'zh').preview, '[::1]')
})

test('slash commands are grouped and show a one-line description', () => {
  const menu = read('components/ComposerCommandMenu.tsx')
  assert.match(menu, /composer-command-group/)
  assert.match(menu, /commandGroups\.map/)
  assert.match(menu, /entry\.description/)
  assert.match(menu, /COMPOSER_CURATED_TOOL_NAMES/)
  assert.match(menu, /data-slot="composer-command-browse-all"/)
})

test('JS / API tools open a submenu in place with a trailing chevron and no count', () => {
  const menu = read('components/ComposerCommandMenu.tsx')
  assert.match(menu, /COMPOSER_COMMAND_SUBMENUS/)
  assert.match(menu, /data-command-submenu=\{entry\.submenuId\}/)
  assert.match(menu, /setSubmenuId\(entry\.submenuId\)/)
  assert.match(menu, /activeSubmenu\s*\?\s*orderedCommands\.map/)
  assert.match(menu, /\{entry\.submenuId \? <ChevronRight/)
  assert.doesNotMatch(menu, /7 项|7 items/)
})

test('keyboard navigation scrolls only the command list', () => {
  const menu = read('components/ComposerCommandMenu.tsx')
  assert.doesNotMatch(menu, /\.scrollIntoView\(/)
  assert.match(menu, /data-command-index/)
  assert.match(menu, /container\.scrollTop [-+]= /)
})

test('tool catalog is assigned to user-facing command groups', () => {
  const source = read('composer-command-groups.ts')
  const helper = {}
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  })
  new Function('exports', outputText)(helper)
  assert.equal(helper.composerToolGroup({ name: 'attack_surface_create_webscan_task', source: 'platform' }), 'scan')
  assert.equal(helper.composerToolGroup({ name: 'attack_surface_list_scan_results', source: 'platform' }), 'evidence')
  assert.equal(helper.composerToolGroup({ name: 'Bash', source: 'system' }), 'execution')
  assert.equal(helper.composerToolGroup({ name: 'my-tool', source: 'external' }), 'extension')
  assert.equal(helper.composerToolGroup({ name: 'future-tool', source: 'platform' }), 'other')
  assert(helper.COMPOSER_CURATED_TOOL_NAMES.includes('attack_surface_create_webscan_task'))
  const jsscan = helper.COMPOSER_COMMAND_SUBMENUS.find(submenu => submenu.id === 'jsscan')
  assert.equal(jsscan.anchorToolName, 'attack_surface_create_jsscan_task')
  assert.equal(jsscan.childToolNames.length, 7)
  assert(jsscan.childToolNames.includes('attack_surface_search_jsscan_operations'))
  const apiDoc = helper.COMPOSER_COMMAND_SUBMENUS.find(submenu => submenu.id === 'api-doc-test')
  assert.equal(apiDoc.anchorToolName, 'api_doc_test_create_task')
  assert.equal(apiDoc.childToolNames.length, 6)
  assert(helper.COMPOSER_CURATED_TOOL_NAMES.includes('api_doc_test_create_task'))
})

test('desktop project strip uses a 40px single-line bar with 4px vertical padding', () => {
  const composer = read('page.tsx')
  const stripClass = composer.match(/data-slot="ai-workbench-project-strip"[\s\S]{0,300}?className=\{cn\(\s*'([^']+)'/)?.[1] ?? ''
  const tokens = stripClass.split(/\s+/)
  assert(tokens.includes('md:h-10'))
  assert(tokens.includes('md:py-1'))
  assert(!tokens.includes('md:py-2.5') && !tokens.includes('md:py-0.5'))
  assert(tokens.includes('px-2') && tokens.includes('py-1') && tokens.includes('text-sm'))
  assert.match(composer, /data-slot="ai-workbench-project-trigger"[\s\S]{0,300}?className="h-8 [^"]*text-sm font-medium/)
})

test('SelectTrigger base styles no longer paint a focus-visible ring', () => {
  const select = readFileSync(new URL('../components/ui/select.tsx', import.meta.url), 'utf8')
  const baseClass = select.match(/function SelectTrigger[\s\S]*?className=\{cn\(\s*"([^"]+)"/)?.[1] ?? ''
  assert.match(baseClass, /outline-none/)
  assert.doesNotMatch(baseClass, /focus-visible:(?:border-ring|ring-ring|ring-\[3px\])/)
})

test('commands overlay the top project strip without moving the composer', () => {
  const composer = read('page.tsx')
  assert.match(composer, /bottom-full z-40 mb-1\.5" data-slot="composer-command-popup"/)
  assert.match(composer, /data-slot="ai-workbench-project-strip".*command && !disabled && 'invisible'/)
  assert.match(composer, /data-slot="ai-workbench-project-trigger"[\s\S]+data-slot="composer-command-popup"[\s\S]+data-slot="ai-workbench-composer-shell"/)
  assert.equal(composer.match(/data-slot="ai-workbench-project-trigger"/g)?.length, 1)
})
