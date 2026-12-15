const { test } = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const ts = require('typescript')
const compiled = ts.transpileModule(fs.readFileSync(path.join(__dirname, 'find-in-page.ts'), 'utf8'), {
  compilerOptions: { module: ts.ModuleKind.CommonJS },
}).outputText
const loaded = { exports: {} }
new Function('exports', 'require', 'module', compiled)(loaded.exports, require, loaded)
const { findMatchOffsets, isFindShortcut } = loaded.exports

test('find offsets are case-insensitive, literal and non-overlapping', () => {
  assert.deepEqual(findMatchOffsets('Foo foo FOO', 'foo'), [
    { start: 0, end: 3 },
    { start: 4, end: 7 },
    { start: 8, end: 11 },
  ])
  assert.deepEqual(findMatchOffsets('aaaa', 'aa'), [{ start: 0, end: 2 }, { start: 2, end: 4 }])
  assert.deepEqual(findMatchOffsets('a+b? (c)', 'b? (c'), [{ start: 2, end: 7 }])
  assert.deepEqual(findMatchOffsets('abc', ''), [])
  assert.deepEqual(findMatchOffsets('', 'a'), [])
})

test('find offsets keep original indexes for unicode text', () => {
  assert.deepEqual(findMatchOffsets('漏洞 漏洞', '漏洞'), [{ start: 0, end: 2 }, { start: 3, end: 5 }])
  assert.deepEqual(findMatchOffsets('ÄBC äbc', 'äbc'), [{ start: 0, end: 3 }, { start: 4, end: 7 }])
})

test('shortcut accepts Ctrl+F and Cmd+F but not unrelated chords', () => {
  assert.equal(isFindShortcut({ key: 'f', ctrlKey: true, metaKey: false, altKey: false }), true)
  assert.equal(isFindShortcut({ key: 'F', ctrlKey: false, metaKey: true, altKey: false }), true)
  assert.equal(isFindShortcut({ key: 'f', ctrlKey: false, metaKey: false, altKey: false }), false)
  assert.equal(isFindShortcut({ key: 'f', ctrlKey: true, metaKey: false, altKey: true }), false)
  assert.equal(isFindShortcut({ key: 'f', ctrlKey: true, metaKey: false, altKey: false, shiftKey: true }), false)
  assert.equal(isFindShortcut({ key: 'g', ctrlKey: true, metaKey: false, altKey: false }), false)
})
