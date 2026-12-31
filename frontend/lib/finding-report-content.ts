export type ReportBlock = { kind: 'markdown'; content: string } | { kind: 'code'; content: string; language: string; recorded: boolean; step?: string }

const requestLine = /^(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|CONNECT|TRACE)\s+\S+/
const jsonLine = /^\s*(?:\{(?=\s*(?:"|\}|$))|\[(?=\s*(?:["{\[\]0-9-]|true\b|false\b|null\b|$))|[\]}][,;]?\s*$|"[^"\n]+"\s*:)/
// Pretty-printed arrays put primitive items on their own lines. They carry no
// structural punctuation beyond an optional comma, so recognize them only while
// a JSON expression is still open.
const jsonScalarLine = /^\s*(?:"(?:[^"\\]|\\.)*"|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?|true|false|null)\s*,?\s*$/
const formLine = /^[\w.%-]+=[^\s]+(?:&[\w.%-]+=)/

function jsonNesting(line: string, depth: number): number {
  let quoted = false
  let escaped = false
  for (const char of line) {
    if (quoted) {
      if (escaped) escaped = false
      else if (char === '\\') escaped = true
      else if (char === '"') quoted = false
    } else if (char === '"') quoted = true
    else if (char === '{' || char === '[') depth++
    else if (char === '}' || char === ']') depth = Math.max(0, depth - 1)
  }
  return depth
}

/** Presentation only: recognize explicit fences and unambiguous recorded snippets.
 * Never generate a request, infer missing content, or rewrite stored evidence.
 */
export function findingReportBlocks(source: string, structuredList = false): ReportBlock[] {
  const lines = source.replace(/\r\n/g, '\n').split('\n')
  const blocks: ReportBlock[] = []
  let prose: string[] = []
  const flush = () => {
    if (prose.some(line => line.trim())) blocks.push({ kind: 'markdown', content: prose.join('\n') })
    prose = []
  }
  for (let i = 0; i < lines.length; i++) {
    let line = lines[i]
    const fence = line.match(/^\s*(`{3,}|~{3,})\s*([^\s]*)[^\n]*$/)
    if (fence) {
      flush()
      const content: string[] = []
      const close = new RegExp(`^\\s*${fence[1][0]}{${fence[1].length},}\\s*$`)
      while (++i < lines.length && !close.test(lines[i])) content.push(lines[i])
      blocks.push({ kind: 'code', content: content.join('\n'), language: fence[2] || 'text', recorded: false })
      continue
    }
    // Some reports contain numbered single-line commands without a fence.
    const command = line.match(/^(\d+[.)）])\s+(curl\s+(?:-|https?:\/\/)\S.*)$/)
    if (command && !line.endsWith('\\')) {
      flush()
      blocks.push({ kind: 'code', step: command[1], content: command[2], language: 'bash', recorded: true })
      continue
    }
    // Old records use "1) 操作：GET ..." without Markdown structure.
    const step = line.match(/^(\d+)[)）]\s*(.*)$/)
    if (step && !structuredList) {
      flush()
      const request = step[2].search(/(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(?:https?:\/\/|\/)/)
      if (request > 0) {
        prose.push(`### ${step[1]}. ${step[2].slice(0, request).replace(/[：:\s]+$/, '')}`)
        flush()
        line = step[2].slice(request)
      } else {
        prose.push(`**${step[1]}.** ${step[2]}`)
        continue
      }
    }
    const labeledJSON = line.match(/^([^{}\[\]\n]{1,40}[：:]\s*)([\[{].*)$/)
    if (labeledJSON && jsonLine.test(labeledJSON[2])) {
      prose.push(labeledJSON[1])
      flush()
      line = labeledJSON[2]
    }
    const language = requestLine.test(line.trim()) || /^HTTP\/\d/.test(line.trim()) ? 'http' : jsonLine.test(line) ? 'json' : formLine.test(line.trim()) ? 'text' : ''
    if (language) {
      flush()
      const content = [line]
      if (language === 'json') {
        // Keep excerpts (including ellipses and masking) verbatim, not JSON.parse/stringify.
        let depth = jsonNesting(line, 0)
        while (i + 1 < lines.length) {
          const next = lines[i + 1]
          if (!jsonLine.test(next) && !(depth > 0 && jsonScalarLine.test(next))) break
          content.push(lines[++i])
          depth = jsonNesting(next, depth)
        }
      } else if (language === 'http') {
        while (i + 1 < lines.length && /^[A-Za-z][A-Za-z0-9-]*:\s*\S/.test(lines[i + 1])) content.push(lines[++i])
      }
      blocks.push({ kind: 'code', content: content.join('\n'), language, recorded: true })
    } else prose.push(line)
  }
  flush()
  return blocks
}

export type ReportSection = 'summary' | 'preconditions' | 'steps' | 'evidence' | 'remediation'
export type ReportGroup = {
  number?: string
  blocks: ReportBlock[]
}

// Split legacy numbered prose at consecutive markers, including lists the model
// wrote inline as "。2. …。3. …". Literal escapes, code spans, command lines,
// JSON, decimal versions, and quoted values belong to the source.
function numberedLines(line: string): string[] {
  const first = line.match(/^\s*(\d{1,4})(?:[)）、]\s*|[.．](?=\s|[^\d\s])\s*)/)
  if (!first || /^\s*\d+[.)）、．]\s+(?:curl\b|[\[{]|HTTP\/|[A-Z]+\s+\/)/.test(line)) return [line]
  let expected = Number(first[1]) + 1
  const parts = line.split(/(`[^`]*`|\\".*?\\"|"(?:\\.|[^"\\])*"|'[^']*')/g)
  return parts.map((part, i) => {
    if (i % 2) return part
    return part
      .replace(
        /\\+(?:r\\+)?n[ \t]*(?:(\d{1,4})([.)）、．])(?=[ \t]|[^\d\s])|(?=[（(]))/g,
        (match, number, marker) => {
          if (!number) return expected > Number(first[1]) + 1 ? '\n' : match
          if (Number(number) !== expected) return match
          expected++
          return '\n' + number + marker
        },
      )
      .replace(
        /([。；;]|\.(?=\s))[ \t]*(\d{1,4})(?:([)）、])[ \t]*|([.．])(?=[ \t]|[^\d\s])[ \t]*)/g,
        (match, boundary, number, closeMarker, dotMarker) => {
          if (Number(number) !== expected) return match
          expected++
          return boundary + '\n' + number + (closeMarker ?? dotMarker) + ' '
        },
      )
  }).join('').split('\n')
}

// Mark only standalone technical tokens in prose. Leave existing Markdown,
// links and source snippets alone.
function inlineTechnicalText(line: string) {
  if (/[`\[\]]|:\/\//.test(line)) return line
  return line.replace(
    /<\/?[a-zA-Z][\w.-]*(?:\s+[^<>\n]{1,400})?\/?>|(?<![\w./-])(?:[\w.-]+\/)*[\w.-]+\.(?:xml|java|kt|tsx?|jsx?|py|go)(?::\d+(?:-\d+)?)?\b|\b[A-Z][A-Z\d]+(?:_[A-Z\d]+)+\b/g,
    token => '`' + token + '`',
  )
}

export function reportGroups(source: string, section?: ReportSection): ReportGroup[] {
  const list = section === 'steps' || section === 'remediation' || section === 'preconditions'
  const groups: ReportGroup[] = []
  let current: ReportGroup = { blocks: [] }
  const start = (next: ReportGroup) => {
    if (current.blocks.length) groups.push(current)
    current = next
  }
  for (const block of findingReportBlocks(source, list)) {
    if (block.kind === 'code') {
      if (list && block.step) {
        start({ number: block.step.slice(0, -1), blocks: [] })
        current.blocks.push({ ...block, step: undefined })
      } else current.blocks.push(block)
      continue
    }
    if (!list && section !== 'summary') {
      current.blocks.push(block)
      continue
    }
    let prose: string[] = []
    const flush = () => {
      if (prose.some(line => line.trim())) current.blocks.push({ kind: 'markdown', content: prose.map(inlineTechnicalText).join('\n') })
      prose = []
    }
    for (const line of block.content.split('\n').flatMap(line => list ? numberedLines(line) : [line])) {
      const item = list && line.match(/^(\d{1,4})(?:[)）、]\s*|[.．](?=\s|[^\d\s])\s*)(.+)$/)
      if (item) {
        flush()
        start({ number: item[1], blocks: [] })
        prose.push(item[2])
      } else prose.push(line)
    }
    flush()
  }
  if (current.blocks.length) groups.push(current)
  return groups
}
