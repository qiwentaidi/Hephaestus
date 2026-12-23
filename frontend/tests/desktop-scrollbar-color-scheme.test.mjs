import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const css = readFileSync(new URL('../styles/globals.css', import.meta.url), 'utf8')

test('desktop scrollbar tracks use the WebView backdrop for the active theme', () => {
  // WKWebView's default backdrop is white when the system appearance is light,
  // even when the app uses a dark theme. An undeclared color-scheme lets that
  // white show through the transparent scrollbar track.
  assert.match(
    css,
    /html\.heph-desktop:is\(\.dark, \.shadcn-dark, \.flame, \.graphite, \.qinglan-dark\)\s*\{\s*color-scheme: dark;\s*\}/,
  )
  assert.match(
    css,
    /html\.heph-desktop:is\(\.light, \.shadcn-light, \.paper-ink, \.glass\)\s*\{\s*color-scheme: light;\s*\}/,
  )
})
