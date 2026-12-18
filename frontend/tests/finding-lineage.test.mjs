import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import ts from 'typescript'
const source = readFileSync(new URL('../lib/exploration-graph.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2020 } }).outputText
const { buildFindingLineageGraph, buildFindingChainView } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`)

test('finding lineage keeps facts in the drawer and collapses their explicit path in the graph', () => {
  const lineage = {
    nodes: [
      { id: 'intent:i', kind: 'intent', title: 'Verify access' },
      { id: 'fact:f', kind: 'fact', title: 'Observed access' },
      { id: 'finding:v', kind: 'finding', title: 'Missing authorization' },
      ...Array.from({ length: 100 }, (_, i) => ({ id: `execution:${i}`, kind: 'execution', title: 'http_request' })),
    ],
    edges: [
      { id: 'produces', source: 'intent:i', target: 'fact:f', relation: 'yields', persisted: true },
      { id: 'supports', source: 'fact:f', target: 'finding:v', relation: 'supports', persisted: true },
      ...Array.from({ length: 100 }, (_, i) => ({ id: `e${i}`, source: 'intent:i', target: `execution:${i}`, relation: 'evidence', persisted: true })),
    ],
  }
  const graph = buildFindingLineageGraph(lineage)
  assert.deepEqual(graph.nodes.map(n => n.id), ['intent:i', 'finding:v'])
  assert.equal(graph.edges.length, 1)
  assert.equal(graph.edges[0].source, 'intent:i')
  assert.equal(graph.edges[0].target, 'finding:v')
  assert.equal(graph.edges[0].relation, 'supports')
})

test('a complete recorded start wins over a higher scoring broken branch', () => {
  const lineage = {
    nodes: ['session:s', 'intent:i', 'fact:a', 'fact:b', 'finding:f'].map(id => ({
      id, title: id, kind: id === 'session:s' ? 'start' : id.split(':')[0],
    })),
    edges: [
      { source: 'fact:a', target: 'fact:b', relation: 'supports', persisted: true },
      { source: 'fact:b', target: 'finding:f', relation: 'supports', persisted: true },
      { source: 'session:s', target: 'intent:i', relation: 'spawns', persisted: false },
      { source: 'intent:i', target: 'finding:f', relation: 'yields', persisted: true },
    ],
  }
  const chain = buildFindingChainView(lineage, 'f')
  assert.deepEqual(chain.graph.nodes.map(node => node.id), ['session:s', 'intent:i', 'finding:f'])
  assert.equal(chain.graph.edges[0].provenance, true)
})
