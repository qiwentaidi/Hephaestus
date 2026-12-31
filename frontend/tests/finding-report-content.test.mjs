import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import ts from 'typescript'

const source = readFileSync(new URL('../lib/finding-report-content.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext } }).outputText
const { findingReportBlocks, reportGroups } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`)

test('fenced code preserves indentation, masking and HTML literally', () => {
  const code = '  print("<script>not HTML</script>")\n  # **masked** user_id=1\n'
  const blocks = findingReportBlocks(`说明\n\n\`\`\`\`python\n${code}\`\`\`\n\`\`\`\`\n后续说明`)
  assert.equal(blocks[1].content, code + '```')
  assert.equal(blocks[1].language, 'python')
  assert.equal(blocks[2].content, '后续说明')
})

test('recorded request and incomplete JSON remain verbatim', () => {
  const request = 'GET /fixture?id=1 (token: recorded) →'
  const json = '{"phone":"130****9906","user_id":6,...}'
  const blocks = findingReportBlocks(`1) 核对响应：${request}\n${json}\n结论仅基于上述记录。`)
  assert.equal(blocks[0].content, '### 1. 核对响应')
  assert.equal(blocks[1].content, request)
  assert.equal(blocks[2].content, json)
  assert.equal(blocks[3].kind, 'markdown')
})

test('prose and references are not guessed as executable code', () => {
  const source = '说明：未取得响应，不能确认。\n文件：evidence/order_1.json\n1) 修复鉴权；2) 增加日志。'
  const blocks = findingReportBlocks(source)
  assert.ok(blocks.every(block => block.kind === 'markdown'))
  assert.ok(!blocks.some(block => block.content.includes('###')))
})

test('labeled JSON and tilde fenced content keep original field values', () => {
  const blocks = findingReportBlocks('用户信息：{"user_id":1,"masked":"**"}\n~~~json\n{"field":"value"}\n~~~')
  assert.equal(blocks[1].content, '{"user_id":1,"masked":"**"}')
  assert.equal(blocks[2].content, '{"field":"value"}')
  assert.equal(blocks[2].recorded, false)
})

test('Markdown links and bracketed prose stay prose', () => {
  const blocks = findingReportBlocks('[参考](https://example.invalid/report)\n[待验证] 需要更多证据。')
  assert.equal(blocks.length, 1)
  assert.equal(blocks[0].kind, 'markdown')
})

test('pretty-printed JSON keeps arrays of scalars in one recorded block', () => {
  const json = JSON.stringify({
    asset_ids: [2729, 2720, 2714],
    native_state: 'done',
    summary: 'based on fact1794: path /app/uploads/ "quoted" [bracket]',
    enabled: true,
    missing: null,
    labels: ['a', 'b'],
    nested: [{ item: 1 }, { item: 2 }],
  }, null, 2)
  const blocks = findingReportBlocks(`${json}\n接着说明`)
  assert.equal(blocks.length, 2)
  assert.equal(blocks[0].kind, 'code')
  assert.equal(blocks[0].language, 'json')
  assert.equal(blocks[0].recorded, true)
  assert.equal(blocks[0].content, json)
  assert.equal(blocks[1].kind, 'markdown')
  assert.equal(blocks[1].content, '接着说明')
})

test('a completed JSON block does not swallow following prose', () => {
  const json = JSON.stringify({ asset_ids: [1, 2], done: true }, null, 2)
  const blocks = findingReportBlocks(`${json}\n后续结论`)
  assert.equal(blocks.length, 2)
  assert.equal(blocks[0].kind, 'code')
  assert.equal(blocks[0].content, json)
  assert.equal(blocks[1].kind, 'markdown')
  assert.equal(blocks[1].content, '后续结论')
})

test('brackets and quotes inside JSON strings do not affect nesting', () => {
  const json = '{\n  "url": "https://example.invalid/[x]/\\"q\\"",\n  "text": "} not a close",\n  "items": [\n    -1.5e3,\n    "two",\n    true,\n    null\n  ]\n}'
  const blocks = findingReportBlocks(json)
  assert.equal(blocks.length, 1)
  assert.equal(blocks[0].kind, 'code')
  assert.equal(blocks[0].content, json)
})

test('numbered commands keep their step label outside the copyable text', () => {
  const command = 'curl -I https://example.invalid/'
  for (const step of ['1.', '2)', '3）']) {
    const blocks = findingReportBlocks(`${step} ${command}\n下一步`)
    assert.deepEqual(blocks[0], { kind: 'code', language: 'bash', content: command, recorded: true, step })
    assert.equal(blocks[1].content, '下一步')
  }
  assert.equal(findingReportBlocks('1. curl is a tool')[0].kind, 'markdown')
  assert.equal(findingReportBlocks(`1. ${command} \\\n  --silent`)[0].kind, 'markdown')
})


test('legacy report lists restore escaped boundaries but keep literal data intact', () => {
  const source = '1) 查看 `a\\n2) b` 和 "a\\n2) b"。\\n2) 核对配置。\\n3) 记录结果。\\n（备注）'
  for (const section of ['steps', 'remediation']) {
    const groups = reportGroups(source, section)
    assert.deepEqual(groups.map(g => g.number), ['1','2','3'])
    assert.equal(groups[0].blocks[0].content, '查看 `a\\n2) b` 和 "a\\n2) b"。')
    assert.equal(groups[2].blocks[0].content, '记录结果。\n（备注）')
  }
  assert.equal(reportGroups('1. first\\n4) literal', 'steps').length, 1)
})

test('inline numbered steps are split only at consecutive markers', () => {
  const zh = reportGroups('1. 读取配置。2. 校验签名；3. 构造 JWT。4. 调用接口。', 'steps')
  assert.deepEqual(zh.map(g => g.number), ['1', '2', '3', '4'])
  assert.equal(zh[1].blocks[0].content, '校验签名；')
  assert.equal(zh[3].blocks[0].content, '调用接口。')

  const en = reportGroups('1. Read config. 2. Verify signature; 3. Send request.', 'steps')
  assert.deepEqual(en.map(g => g.number), ['1', '2', '3'])

  const protectedSource = '1. 查看 `a。2. b` 和 "x。2. c"。2. 下一步。'
  const protectedGroups = reportGroups(protectedSource, 'steps')
  assert.deepEqual(protectedGroups.map(g => g.number), ['1', '2'])
  assert.equal(protectedGroups[0].blocks[0].content, '查看 `a。2. b` 和 "x。2. c"。')

  const versions = reportGroups('1. 版本从 2.0 升到 3.1。2. 重启服务。', 'steps')
  assert.deepEqual(versions.map(g => g.number), ['1', '2'])
  assert.equal(reportGroups('1. 第一步。3. 跳过一步。', 'steps').length, 1)

  const escapedWithoutSpaces = reportGroups('3. 检查完成。\\n4)结论链。', 'steps')
  assert.deepEqual(escapedWithoutSpaces.map(g => g.number), ['3', '4'])
  assert.equal(escapedWithoutSpaces[1].blocks[0].content, '结论链。')

  const doubledEscape = reportGroups('3. 检查完成。\\\\n4)结论链。', 'steps')
  assert.deepEqual(doubledEscape.map(g => g.number), ['3', '4'])
  assert.equal(doubledEscape[1].blocks[0].content, '结论链。')

  const escapedQuotes = reportGroups('3. 读 \\"output\\" extra。\\n4) 结论链。', 'steps')
  assert.deepEqual(escapedQuotes.map(g => g.number), ['3', '4'])
  assert.match(escapedQuotes[0].blocks[0].content, /\\"output\\"/)

  const inlineWithoutSpaces = reportGroups('1. 检查完成。2)结论链。3. 下一步。', 'steps')
  assert.deepEqual(inlineWithoutSpaces.map(g => g.number), ['1', '2', '3'])
  assert.equal(inlineWithoutSpaces[1].blocks[0].content, '结论链。')

  assert.equal(reportGroups('1. 目标是 2.0 版本。2. 升级到 3.1。', 'steps').length, 2)
})

test('verification wording stays in the summary prose', () => {
  const source = '描述\n已验证：配置\n未验证/推断：运行结果\n\n结尾'
  for (const section of ['summary', undefined]) {
    const groups = reportGroups(source, section)
    assert.equal(groups.length, 1)
    assert.equal(groups[0].blocks[0].content, source)
    assert.equal('verdict' in groups[0], false)
  }
})

test('code stays within its step without parsing fake numbers', () => {
  const code = '1) plain\\n2) literal\n已验证：literal'
  const groups = reportGroups('1. 检查\n~~~text\n' + code + '\n~~~\n2. 结束', 'steps')
  assert.deepEqual(groups.map(g => g.number), ['1','2'])
  assert.equal(groups[0].blocks[1].content, code)
  assert.equal(reportGroups('~~~text\n' + code + '\n~~~', 'summary')[0].blocks[0].content, code)
})

test('technical tokens receive inline styling only in prose', () => {
  const source = '查看 res/xml/sample.xml:10-12 和 IMAGE_CAPTURE'
  assert.equal(reportGroups(source, 'summary')[0].blocks[0].content, '查看 `res/xml/sample.xml:10-12` 和 `IMAGE_CAPTURE`')
  assert.equal(reportGroups(source, 'evidence')[0].blocks[0].content, source)
  assert.equal(reportGroups('[sample.xml](https://example.invalid/sample.xml)', 'steps')[0].blocks[0].content, '[sample.xml](https://example.invalid/sample.xml)')
})
