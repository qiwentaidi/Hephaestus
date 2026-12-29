const { test } = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const ts = require('typescript')

function loadReferences() {
  const source = fs.readFileSync(__dirname + '/ai-reference-links.ts', 'utf8')
  const compiled = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const loadedModule = { exports: {} }
  new Function('exports', 'require', 'module', compiled)(loadedModule.exports, require, loadedModule)
  return loadedModule.exports
}

test('finds numeric shorthand and canonical references without rewriting display text', () => {
  const { findAIReferenceMatches } = loadReferences()
  const text = '见 finding 91、fact #390、finding:abc、fact:auth/token 与 finding 91。'
  const matches = findAIReferenceMatches(text)
  assert.deepEqual(matches.map(item => item.key), ['finding:91', 'fact:390', 'finding:abc', 'fact:auth/token', 'finding:91'])
  assert.equal(matches[0].display, 'finding 91')
  assert.equal(matches[1].display, 'fact #390')
  assert.equal(matches[4].display, 'finding 91')
})

test('trims sentence punctuation from canonical references', () => {
  const { findAIReferenceMatches } = loadReferences()
  const matches = findAIReferenceMatches('fact:auth/token. 已验证。')
  assert.equal(matches.length, 1)
  assert.equal(matches[0].key, 'fact:auth/token')
  assert.equal(matches[0].value, 'auth/token')
})

test('extracts unique candidates and skips fenced and inline code', () => {
  const { extractAIReferenceCandidates } = loadReferences()
  const candidates = extractAIReferenceCandidates([
    'finding 91 and finding 91 again',
    '`fact 390`',
    '```',
    'finding 92',
    '```',
    'canonical finding:abc and fact:auth/token',
  ].join('\n'))
  assert.deepEqual(candidates.map(item => item.key), ['finding:91', 'finding:abc', 'fact:auth/token'])
})
