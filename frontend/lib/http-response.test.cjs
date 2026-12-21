const { test } = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const ts = require('typescript')

function load(file) {
  const code = ts.transpileModule(fs.readFileSync(path.join(__dirname, file), 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const loaded = { exports: {} }
  new Function('exports', 'module', code)(loaded.exports, loaded)
  return loaded.exports
}
const { formatJsonPreservingLargeIntegers, formatResponseJson, getResponseBody, splitHttpResponse } = load('http-response.ts')

test('formats a JSON body inside a CRLF raw HTTP response without changing the response head', () => {
  const head = 'HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 28\r\nX-Trace-Id: trace-1'
  const response = `${head}\r\n\r\n{"id":123,"name":"alice"}`
  const formatted = formatResponseJson(response)
  assert.ok(formatted)
  assert.ok(formatted.startsWith(`${head}\r\n\r\n`))
  assert.equal(formatted.slice(head.length + 4), JSON.stringify({ id: 123, name: 'alice' }, null, 2))
  assert.equal(splitHttpResponse(response).body, '{"id":123,"name":"alice"}')
  assert.equal(getResponseBody(response), '{"id":123,"name":"alice"}')
})

test('accepts LF raw responses and JSON-only response bodies', () => {
  const lf = 'HTTP/1.1 400 Bad Request\nContent-Type: application/json\n\n{"error":{"code":1}}'
  assert.ok(formatResponseJson(lf).startsWith('HTTP/1.1 400 Bad Request\nContent-Type: application/json\n\n{\n  "error": {'))
  assert.equal(formatResponseJson('{"ok":true}'), '{\n  "ok": true\n}')
})

test('keeps large JSON integer literals exact while formatting', () => {
  const body = '{"id":2471756193140650,"nested":[9007199254740993,-9007199254740993],"text":"9007199254740993"}'
  const formatted = formatJsonPreservingLargeIntegers(body)
  assert.match(formatted, /"id": 2471756193140650/)
  assert.match(formatted, /9007199254740993/)
  assert.match(formatted, /-9007199254740993/)
  assert.match(formatted, /"text": "9007199254740993"/)
  const parsedRepresentation = JSON.parse(formatted.replace(/(?<![\w"])(-?\d{16,})(?![\w"])/g, '"$1"'))
  assert.equal(parsedRepresentation.id, '2471756193140650')
})

test('does not offer JSON formatting for non-JSON, invalid or empty response bodies', () => {
  assert.equal(formatResponseJson('HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n<html></html>'), null)
  assert.equal(formatResponseJson('notice: not json'), null)
  assert.equal(formatResponseJson('HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n'), null)
  assert.equal(formatResponseJson('{"broken":'), null)
})

test('only a real HTTP status line is treated as a raw response head', () => {
  assert.equal(splitHttpResponse('{"note":"HTTP/1.1 200 OK"}'), null)
  assert.equal(splitHttpResponse('HTTP/1.1 200 OK\r\nContent-Type: application/json'), null)
  assert.equal(getResponseBody('{"ok":true}'), '{"ok":true}')
})
