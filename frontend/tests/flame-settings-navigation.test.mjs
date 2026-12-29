import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('Flame tab styling does not add a background layer to the settings navigation', () => {
  const css = read('styles/globals.css')
  const settings = read('app/(main)/settings/components/SettingsContent.tsx')

  assert.match(settings, /<TabsList\s+data-settings-navigation="true"/)
  // Horizontal tab strips keep Flame's native treatment.
  assert.match(css, /html\.flame \[data-slot='tabs-list'\],\s*\.flame \[data-slot='tabs-list'\]\s*\{[^}]*linear-gradient/)
  assert.match(css, /html\.flame \[data-slot='tabs-list'\]\[data-settings-navigation\],\s*\.flame \[data-slot='tabs-list'\]\[data-settings-navigation\]\s*\{[^}]*background: transparent;/)
  assert.match(css, /html\.flame \[data-slot='tabs-list'\]\[data-settings-navigation\] \[data-slot='tabs-trigger'\]\[data-state='active'\],\s*\.flame \[data-slot='tabs-list'\]\[data-settings-navigation\] \[data-slot='tabs-trigger'\]\[data-state='active'\]\s*\{[^}]*background-image: none;/)
})
