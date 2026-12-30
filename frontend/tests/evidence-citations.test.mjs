import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import ts from 'typescript'

const source = readFileSync(new URL('../app/(main)/ai/workbench/evidence-citations.ts', import.meta.url), 'utf8')
const js = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText
const { citationLayout, visibleStreamText } = await import(`data:text/javascript;base64,${Buffer.from(js).toString('base64')}`)
const ref = (executionId, offset, status = 'completed') => ({ executionId, offset, status })

const origin = 'https://app.example'

test('keyword spans preserve the original label and group only its own executions', () => {
  const content = '📝一二'
  const refs = [ref('b', 3), ref('a', 3, 'failed'), ref('b', 3), ref('b', 4)].map(item => ({ ...item, length: 1 }))
  const layout = citationLayout(content, refs, origin)
  assert.deepEqual(layout.slots, [
    { kind: 'evidence', ids: ['b', 'a'], label: '一' },
    { kind: 'evidence', ids: ['b'], label: '二' },
  ])
  assert.deepEqual(layout.links, [])
  assert.equal(layout.markdown, '📝\uE0000\uE001\uE0001\uE001')
})

test('blocked records and offsets outside a truncated reply produce no links', () => {
  const layout = citationLayout('hello', [ref('a', -1), ref('b', 3, 'blocked'), ref('c', 8)], origin)
  assert.deepEqual(layout, { markdown: 'hello', slots: [], links: [] })
})

test('only explicit external markdown links become website sources', () => {
  const untouched = 'https://example.org [local](https://app.example/path) ![image](https://a.co/img) `[code](https://b.co)`'
  const content = untouched + '\n```\n[example](https://c.co)\n```\n'
  assert.equal(citationLayout(content, [], origin).markdown, content)
  const link = '[Docs](https://site.example/a?q=1&b=2 "A description")'
  const result = citationLayout(content + link + link + '[More](https://site.example/b)', [], origin)
  assert.equal(result.slots.length, 3)
  assert.equal(result.links.length, 2)
  assert.deepEqual(result.links[0], { title: 'Docs', href: 'https://site.example/a?q=1&b=2', host: 'site.example', summary: 'A description' })
})

test('legacy citations leave punctuation and existing web links intact', () => {
  const text = '[Docs](https://site.example)，核对完成。'
  const layout = citationLayout(text, [ref('a', text.length)], origin)
  assert.equal(layout.slots[0].kind, 'web')
  assert.equal(layout.slots[1].label, '核对完成')
  assert.equal(layout.links.length, 1)
})

test('streaming preserves the label but hides the internal execution ID', () => {
  assert.equal(visibleStreamText('版本[[cite:abc|1.2.3]]。'), '版本1.2.3。')
  assert.equal(visibleStreamText('版本[[cite:abc|1.2'), '版本1.2')
  assert.equal(visibleStreamText('版本[[cite:abc|1.2]'), '版本1.2')
})

test('streaming hides complete and partially received citation tokens', () => {
  const marker = '[[cite:abc,def]]'
  for (let i = 2; i <= marker.length; i++) {
    assert.equal(visibleStreamText('结论' + marker.slice(0, i)), '结论')
  }
  assert.equal(visibleStreamText('A' + marker + '。B' + marker), 'A。B')
  assert.equal(visibleStreamText('[link](https://example.com) [1]'), '[link](https://example.com) [1]')
})

test('inline evidence stays outside existing finding and fact links', async () => {
  const code = readFileSync(new URL('../lib/ai-reference-links.ts', import.meta.url), 'utf8')
  const compiled = ts.transpileModule(code, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText
  const { extractAIReferenceCandidates } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`)
  const { markdown } = citationLayout('fact:key finding:42', [ref('a', 8), ref('b', 19)], origin)
  assert.deepEqual(extractAIReferenceCandidates(markdown).map(item => item.key), ['fact:key', 'finding:42'])
})
