import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const layout = readFileSync(new URL('../app/(main)/MainLayoutClient.tsx', import.meta.url), 'utf8')

test('desktop collapsed sidebar releases the brand header placeholder', () => {
  const headerStart = layout.indexOf('"relative flex')
  assert.notEqual(headerStart, -1, 'sidebar header markup is present')

  const header = layout.slice(headerStart, layout.indexOf('<nav aria-label={t.sidebar.navigation}', headerStart))
  assert.ok(header.length > 0, 'sidebar header markup is found before the navigation')
  // Only the desktop shell moves the sidebar toggle into the titlebar. When
  // that sidebar collapses there is no control left in the brand row, so its
  // 58px height must collapse with it instead of leaving a blank gap.
  assert.match(header, /desktopMode && isSidebarCompact \? "h-0" : "h-\[58px\]"/)
  assert.match(header, /transition-\[height\] duration-300 ease-in-out/)
  assert.match(header, /overflow-hidden/)
  // Web collapse keeps its in-sidebar expand button, so the row stays visible.
  assert.match(header, /\{\(!desktopMode \|\| narrowViewport\) && \(/)
})
