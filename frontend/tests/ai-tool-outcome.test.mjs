import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import ts from 'typescript'

const code = readFileSync(new URL('../lib/ai-tool-outcome.ts', import.meta.url), 'utf8')
const js = ts.transpileModule(code, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText
const { displayNormaToolOutcome } = await import(`data:text/javascript;base64,${Buffer.from(js).toString('base64')}`)

test('shows only a Norma outcome output and keeps the raw JSON separately', () => {
  const raw = JSON.stringify({
    runtime: 'norma',
    tool_name: 'Bash',
    tool_call_id: 'call-1',
    status: 'completed',
    task_id: 'task-7',
    output: 'first line\nsecond line\n',
  })
  assert.deepEqual(displayNormaToolOutcome(raw), {
    text: 'first line\nsecond line',
    raw,
  })
})

test('uses the error text when a failed Norma outcome has no output', () => {
  const raw = JSON.stringify({ runtime: 'norma', tool_name: 'Bash', status: 'failed', output: '', error: 'command failed (exit 1)' })
  assert.deepEqual(displayNormaToolOutcome(raw), { text: 'command failed (exit 1)', raw })
})

test('leaves ordinary tool details and non-Norma JSON untouched', () => {
  assert.equal(displayNormaToolOutcome('first line\nsecond line'), null)
  assert.equal(displayNormaToolOutcome('{"runtime":"other","output":"hello"}'), null)
  assert.equal(displayNormaToolOutcome('{"runtime":"norma","output":null}'), null)
})
