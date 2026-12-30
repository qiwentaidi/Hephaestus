import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const findingDetail = readFileSync(new URL('../app/(main)/vulnerabilities/detail/FindingDetailClient.tsx', import.meta.url), 'utf8')
const exploration = readFileSync(new URL('../app/(main)/ai/workbench/exploration/ExplorationClient.tsx', import.meta.url), 'utf8')
const explorationCss = readFileSync(new URL('../app/(main)/ai/workbench/exploration/exploration.module.css', import.meta.url), 'utf8')

test('finding evidence chain opens node details for every node except the finding facts drawer', () => {
  const graph = findingDetail.match(/<ExplorationGraphView[\s\S]*?\/>/)
  assert.ok(graph, 'finding detail renders ExplorationGraphView')
  // The shared node detail panel is hidden only while the current finding is
  // selected, where the dedicated facts drawer takes over. Intents and other
  // nodes keep the project graph's click-to-inspect behavior.
  assert.match(findingDetail, /const lineageFindingSelected = lineageSelected === `finding:\$\{canonicalID\}`/)
  assert.match(graph[0], /hideDetails=\{lineageFindingSelected\}/)
  assert.match(graph[0], /detailPanel=\{lineageFindingSelected \? <FindingFactsDrawer/)
  assert.doesNotMatch(graph[0], /&& <FindingFactsDrawer/)
})

test('graph view renders node details for the selected node unless explicitly hidden', () => {
  assert.match(exploration, /\{detailPanel \?\? \(active && !hideDetails && <NodeDetail/)
})

test('finding facts use the same side panel layout as node details', () => {
  const drawer = findingDetail.match(/function FindingFactsDrawer[\s\S]*?<\/aside>/)
  assert.ok(drawer, 'finding facts panel is rendered as an aside')
  // Reusing the graph's panel class keeps the width, padding, border and
  // in-flow placement identical to project-node details.
  assert.match(drawer[0], /className=\{explorationStyles\.details\}/)
  assert.doesNotMatch(drawer[0], /w-\[min\(560px,88%\)\]|absolute inset-y-0/)
  assert.match(exploration, /detailPanel \?\? \(active && !hideDetails && <NodeDetail/)
  assert.match(explorationCss, /\.details \{ width: 440px; flex-shrink: 0; padding: 18px; border-left: 1px solid var\(--border\); background: var\(--card\); overflow-y: auto; overflow-wrap: anywhere; \}/)
})
