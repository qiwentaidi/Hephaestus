export type Citation = {
  executionId: string
  status: 'completed' | 'failed'
  offset: number
  length?: number
}

export type WebSource = { href: string; host: string; title: string; summary: string }
type Slot = { kind: 'web'; source: WebSource } | { kind: 'evidence'; label: string; ids: string[] }

// Links in code, image syntax and existing Markdown links are opaque to evidence matching.
const syntax = /```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$)|`[^`\n]*`|!?\[([^\]\n]*)\]\((https?:\/\/(?:[^()\s]|\([^()\s]*\))+)(?:\s+"([^"\n]*)")?\)/gi
const stripMarkers = (text: string) => text.replace(/[\uE000\uE001]/g, '')

export function citationLayout(content: string, citations: Citation[], origin: string) {
  const slots: Slot[] = []
  const links = new Map<string, WebSource>()
  const ranges: { start: number; end: number; slot?: Slot }[] = []
  for (const match of content.matchAll(syntax)) {
    const range = { start: match.index, end: match.index + match[0].length }
    ranges.push(range)
    if (!match[2] || match[0].startsWith('!') || content[range.start - 1] === '\\') continue
    let url: URL
    try { url = new URL(match[2]) } catch { continue }
    if (url.origin === origin || url.username || url.password) continue
    const source = { href: url.href, host: url.hostname, title: match[1].trim() || url.hostname, summary: match[3] || '' }
    if (!links.has(url.href)) links.set(url.href, source)
    ranges[ranges.length - 1] = { ...range, slot: { kind: 'web', source } }
  }

  const phrases = new Map<number, Citation[]>()
  for (const ref of citations) {
    if (!ref?.executionId || !['completed', 'failed'].includes(ref.status) ||
        !Number.isInteger(ref.offset) || ref.offset <= 0 || ref.offset > content.length) continue
    const group = phrases.get(ref.offset) ?? []
    group.push(ref)
    phrases.set(ref.offset, group)
  }
  let previous = 0
  for (const [offset, refs] of phrases) {
    const size = refs[0].length
    if (size != null && (!Number.isInteger(size) || size < 0 || size > offset)) continue
    // Older replies only have an end offset. Use the immediately preceding
    // clause and leave its sentence punctuation outside the button.
    const prefix = content.slice(previous, offset)
    const phrase = size ? content.slice(offset - size, offset) : prefix.match(/[^。！？；，,;!?\n]+(?=[。！？；，,;!?\s]*$)/u)?.[0] || ''
    const label = phrase.trim()
    const start = size ? offset - size + phrase.indexOf(label) : previous + prefix.lastIndexOf(label)
    const end = start + label.length
    previous = offset
    if (!label || /[\n`\[\]]|\b(?:finding|fact)[:：]/i.test(label) || ranges.some(r => start < r.end && end > r.start)) continue
    const ids = [...new Set(refs.map(ref => ref.executionId))]
    ranges.push({ start, end, slot: { kind: 'evidence', label, ids } })
  }
  let markdown = ''
  let cursor = 0
  for (const { start, end, slot } of ranges.sort((a, b) => a.start - b.start)) {
    if (!slot) continue
    markdown += stripMarkers(content.slice(cursor, start)) + `\uE000${slots.length}\uE001`
    slots.push(slot)
    cursor = end
  }
  markdown += stripMarkers(content.slice(cursor))
  return { markdown, slots, links: [...links.values()] }
}

export function visibleStreamText(text: string) {
  return text.replace(/\[\[cite:([^\]\r\n]*)(?:\]\]|\]?$)/g, (_, value: string) => {
    const separator = value.indexOf('|')
    return separator < 0 ? '' : value.slice(separator + 1)
  }).replace(/\[\[(?:c(?:i(?:t(?:e)?)?)?)?$/, '')
}
