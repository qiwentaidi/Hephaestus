const { test } = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const ts = require('typescript')

function loadMarkdown() {
  const source = fs.readFileSync(__dirname + '/markdown.ts', 'utf8')
  const compiled = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
  }).outputText
  const loadedModule = { exports: {} }
  const hljs = { registerLanguage() {}, getLanguage() { return null }, highlight() { return '' } }
  const loadLocal = (name) => {
    const file = path.resolve(__dirname, name.replace(/\.ts$/, '') + '.ts')
    const localSource = fs.readFileSync(file, 'utf8')
    const localCompiled = ts.transpileModule(localSource, {
      compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
    }).outputText
    const localModule = { exports: {} }
    new Function('exports', 'require', 'module', localCompiled)(localModule.exports, requireModule, localModule)
    return localModule.exports
  }
  const requireModule = (name) => {
    if (name.startsWith('./') || name.startsWith('../')) return loadLocal(name)
    if (name === 'dompurify') return { __esModule: true, default: { sanitize: html => html } }
    if (name === 'highlight.js/lib/core') return { __esModule: true, default: hljs }
    if (name.startsWith('highlight.js/lib/languages/')) return { __esModule: true, default: () => ({}) }
    throw new Error(`Unexpected import: ${name}`)
  }
  new Function('exports', 'require', 'module', compiled)(loadedModule.exports, requireModule, loadedModule)
  return loadedModule.exports
}

test('remote markdown images are click-to-load and never auto-requested', () => {
  const { renderMarkdownHTML } = loadMarkdown()
  const html = renderMarkdownHTML('![shot](https://example.test/a.png)', {
    remoteImages: 'click', loadImageLabel: 'Load remote image',
  })
  assert.match(html, /data-remote-image="https:\/\/example\.test\/a\.png"/)
  assert.match(html, /markdown-image-placeholder/)
  assert.doesNotMatch(html, /<img /)
})

test('code fences expose language, copy control and highlighted markup', () => {
  const { renderMarkdownHTML } = loadMarkdown()
  const html = renderMarkdownHTML('```json\n{"a":1}\n```', {
    copyCodeLabel: 'Copy code',
  })
  assert.match(html, /markdown-code-block/)
  assert.match(html, /data-copy-code/)
  assert.match(html, /markdown-code-language">json/)
  assert.match(html, /class="hljs language-json"/)
  assert.match(html, /\{&quot;a&quot;:1\}/)
})

test('report mode removes images entirely', () => {
  const { renderMarkdownHTML } = loadMarkdown()
  const html = renderMarkdownHTML('![shot](https://example.test/a.png)', { allowImages: false })
  assert.doesNotMatch(html, /<img |data-remote-image/)
})

test('resolved finding and fact references become internal links with tooltip metadata', () => {
  const { renderMarkdownHTML } = loadMarkdown()
  const html = renderMarkdownHTML('见 finding 91 与 fact 390，以及 finding:abc 与 fact:auth/token。', {
    references: {
      'finding:91': { href: '/vulnerabilities/detail?id=f1&from=%2Fai%2Fworkbench', title: 'Finding one' },
      'fact:390': { href: '/ai/workbench/project?project=p&tab=evidence&node=fact%3Arun%3Anode%3A390', title: 'Fact title' },
      'finding:abc': { href: '/vulnerabilities/detail?id=abc', title: 'ABC' },
      'fact:auth/token': { href: '/ai/workbench/project?project=p&tab=evidence&node=fact%3Aauth%2Ftoken', title: 'Token' },
    },
  })
  assert.match(html, /<a href="\/vulnerabilities\/detail\?id=f1&amp;from=%2Fai%2Fworkbench" class="markdown-reference-link" data-ai-ref="finding:91" data-ai-ref-kind="finding" data-ai-ref-title="Finding one">finding 91<\/a>/)
  assert.match(html, /data-ai-ref="fact:390"/)
  assert.match(html, /data-ai-ref-title="Fact title">fact 390<\/a>/)
  assert.match(html, /data-ai-ref="finding:abc"/)
  assert.match(html, /data-ai-ref="fact:auth\/token"/)
  assert.equal((html.match(/data-ai-ref=/g) || []).length, 4)
})

test('unresolved references stay plain text and emphasis wraps the link', () => {
  const { renderMarkdownHTML } = loadMarkdown()
  const unresolved = renderMarkdownHTML('finding 91', { references: {} })
  assert.doesNotMatch(unresolved, /<a /)
  assert.match(unresolved, /<p>finding 91<\/p>/)

  const bold = renderMarkdownHTML('**finding 91**', {
    references: { 'finding:91': { href: '/finding/91', title: 'Finding' } },
  })
  assert.match(bold, /<strong><a href="\/finding\/91"[^>]*>finding 91<\/a><\/strong>/)
})

test('references inside code spans, code fences and markdown links are not rewritten', () => {
  const { renderMarkdownHTML } = loadMarkdown()
  const references = { 'finding:91': { href: '/finding/91' } }
  const inline = renderMarkdownHTML('`finding 91` and [finding 91](https://example.test/x) and finding 91', { references })
  assert.equal((inline.match(/data-ai-ref=/g) || []).length, 1)
  assert.match(inline, /<code>finding 91<\/code>/)
  assert.doesNotMatch(inline, /<a href="\/finding\/91"[^>]*>finding 91<\/a> and/)

  const fenced = renderMarkdownHTML('```\nfinding 91\n```', { references })
  assert.doesNotMatch(fenced, /data-ai-ref=/)
})
