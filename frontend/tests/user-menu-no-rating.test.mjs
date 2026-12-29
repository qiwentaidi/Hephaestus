import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { test } from 'node:test'
import ts from 'typescript'

const require = createRequire(import.meta.url)

function load(path) {
  const source = readFileSync(new URL(path, import.meta.url), 'utf8')
  const compiled = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const exports = {}
  new Function('exports', 'require', compiled)(exports, require)
  return exports
}

test('user menu removes the rating entry, trigger state and dialog', () => {
  const component = new URL('../app/(main)/ProductRatingDialog.tsx', import.meta.url)
  const layout = readFileSync(new URL('../app/(main)/MainLayoutClient.tsx', import.meta.url), 'utf8')

  assert.equal(existsSync(component), false)
  assert.doesNotMatch(layout, /ProductRatingDialog|ratingDialogOpen|userMenuTriggerRef|t\.sidebar\.rating/)
  assert.match(layout, /t\.sidebar\.about/)
  assert.match(layout, /t\.sidebar\.logout/)
  assert.match(layout, /navigateTo\("\/settings\?tabs=token-usage"\)/)

  for (const language of ['zh', 'en']) {
    const locale = load(`../lib/i18n/locales/${language}.ts`)[language]
    assert.equal('rating' in locale.sidebar, false)
    assert.ok(locale.sidebar.about)
    assert.ok(locale.sidebar.logout)
  }
})
