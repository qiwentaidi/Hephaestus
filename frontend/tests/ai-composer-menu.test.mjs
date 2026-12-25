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

test('goal and tools share a compact list without source groups or a description panel', () => {
  const menu = read('components/ComposerCommandMenu.tsx')
  assert.match(menu, /if \(showGoal\) commands.push[\s\S]+for \(const tool/)
  assert.match(menu, /!tool && 'sticky top-0/)
  assert.doesNotMatch(menu.slice(menu.indexOf('data-slot="composer-command-menu"')), /composer-mcp-label|mcpToolSummary|sourceName|item\.description/)
})

test('keyboard navigation scrolls only the list and keeps the selection below the sticky goal row', () => {
  const menu = read('components/ComposerCommandMenu.tsx')
  assert.doesNotMatch(menu, /\.scrollIntoView\(/)
  assert.match(menu, /data-composer-command-sticky/)
  assert.match(menu, /stickyHeight = sticky\?\.getBoundingClientRect\(\)\.height/)
  assert.match(menu, /container\.scrollTop [-+]= /)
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
