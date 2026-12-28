import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const layout = readFileSync(new URL('../app/(main)/MainLayoutClient.tsx', import.meta.url), 'utf8')

test('desktop collapsed sidebar releases the brand header placeholder', () => {
  const headerStart = layout.indexOf('data-sidebar-brand')
  assert.notEqual(headerStart, -1, 'sidebar header markup is present')

  const header = layout.slice(headerStart, layout.indexOf('<nav aria-label={t.sidebar.navigation}', headerStart))
  assert.ok(header.length > 0, 'sidebar header markup is found before the navigation')
  // Only the desktop shell moves the sidebar toggle into the titlebar. When
  // that sidebar collapses there is no control left in the brand row, so its
  // 58px height must collapse with it instead of leaving a blank gap.
  assert.match(header, /desktopMode && isSidebarCompact \? "h-0" : "h-\[58px\]"/)
  assert.match(header, /!desktopSidebar && "transition-\[height\] duration-300 ease-in-out"/)
  assert.match(header, /overflow-hidden/)
  // Web collapse keeps its in-sidebar expand button, so the row stays visible.
  assert.match(header, /\{\(!desktopMode \|\| narrowViewport\) && \(/)
})

test('desktop motion moves the entire row together until the animation settles', () => {
  const motion = readFileSync(new URL('../app/(main)/useDesktopSidebarMotion.ts', import.meta.url), 'utf8')
  assert.match(layout, /isSidebarCompact = sidebarCollapsed && !narrowViewport && !moving/)
  assert.match(layout, /moving && "-mr-48 will-change-transform"/)
  assert.match(motion, /prefers-reduced-motion: reduce/)
  assert.match(layout, /\[&_\[data-dashboard-grid\]\]:mr-48/)
  assert.match(motion, /fit\(dashboard, ratio\)/)
  assert.match(motion, /fit\(label, 1 \/ ratio\)/)
  assert.doesNotMatch(motion, /fit\(main,/)
  assert.match(motion, /animate\(row, \[\s*\{ transform: "translate3d/)
  assert.doesNotMatch(motion, /animate\((sidebar|main),/)
  assert.match(motion, /animation\.currentTime = 0[\s\S]*requestAnimationFrame[\s\S]*animation\.play\(\)/)
  assert.match(motion, /cancelAnimationFrame\(frame\)/)
  assert.doesNotMatch(motion, /\b(width|height|gridTemplateRows):/)
})

test('only inset desktop motion anchors the rounded frame outside the moving row', () => {
  assert.match(layout, /movingInset = desktopSidebar && moving && sidebarVariant === "inset"/)
  const frame = layout.slice(layout.indexOf('<div className={movingInset'), layout.indexOf('ref={rowRef}'))
  assert.match(frame, /m-3 .*overflow-hidden rounded-xl/)
  assert.match(frame, /after:rounded-l-xl .*after:border-l/)
  assert.match(frame, /: "contents"/)
  assert.match(layout, /!movingInset && "md:p-3"/)
})
