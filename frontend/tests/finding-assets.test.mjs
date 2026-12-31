import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import ts from 'typescript'

const source = readFileSync(new URL('../lib/finding-assets.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext } }).outputText
const { findingAssets } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`)

test('affected assets recover multiple URLs but keep a single descriptive target intact', () => {
  assert.deepEqual(
    findingAssets('https://a.example/x at https://b.example/y project'),
    ['https://a.example/x', 'https://b.example/y'],
  )
  assert.deepEqual(
    findingAssets('https://a.example/x (Kong 2.8.5, 203.0.113.40)'),
    ['https://a.example/x (Kong 2.8.5, 203.0.113.40)'],
  )
})

test('affected assets split explicit lists and fall back safely', () => {
  assert.deepEqual(findingAssets('www.a.example、api.b.example'), ['www.a.example', 'api.b.example'])
  assert.deepEqual(findingAssets('https://a.example/x\nhttps://a.example/x'), ['https://a.example/x'])
  assert.deepEqual(findingAssets('', 'https://fallback.example'), ['https://fallback.example'])
  assert.deepEqual(findingAssets('  '), [])
})
