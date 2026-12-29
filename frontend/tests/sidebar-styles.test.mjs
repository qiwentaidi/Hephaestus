import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { test } from 'node:test'
import ts from 'typescript'

const require = createRequire(import.meta.url)

function load(path, imports = {}) {
  const source = readFileSync(new URL(path, import.meta.url), 'utf8')
  const compiled = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const exports = {}
  new Function('exports', 'require', compiled)(exports, name => imports[name] || require(name))
  return exports
}

test('floating sidebar variant is removed and stored values fall back to sidebar', () => {
  const appearanceSource = readFileSync(new URL('../lib/appearance.ts', import.meta.url), 'utf8')
  assert.match(appearanceSource, /export type SidebarVariant = 'sidebar' \| 'inset'/)
  assert.doesNotMatch(appearanceSource, /floating/)

  const appearance = load('../lib/appearance.ts', {
    '@/lib/api': { persistDesktopConfigItems: async () => {} },
  })
  const previousWindow = globalThis.window
  globalThis.window = {
    localStorage: {
      getItem: (key) => key === appearance.SIDEBAR_VARIANT_STORAGE_KEY ? 'floating' : null,
    },
  }
  try {
    assert.equal(appearance.getSidebarVariant(), 'sidebar')
  } finally {
    globalThis.window = previousWindow
  }

  const theme = readFileSync(new URL('../app/(main)/settings/components/ThemeTab.tsx', import.meta.url), 'utf8')
  assert.doesNotMatch(theme, /floating/)
  assert.match(theme, /labelKey: 'sidebar' \| 'inset'/)
  assert.match(theme, /grid grid-cols-1 gap-3 md:grid-cols-2/)

  const layout = readFileSync(new URL('../app/(main)/MainLayoutClient.tsx', import.meta.url), 'utf8')
  assert.doesNotMatch(layout, /floating/)
  // The temporary floating tab-bar treatment is fully reverted.
  assert.match(layout, /border-b border-border bg-card px-2 py-1/)
  assert.match(layout, /group mr-1\.5 flex shrink-0 items-center rounded-md border/)

  for (const language of ['zh', 'en']) {
    const locale = load(`../lib/i18n/locales/${language}.ts`)[language]
    assert.deepEqual(Object.keys(locale.theme.sidebarStyle.options).sort(), ['inset', 'sidebar'])
  }
})
