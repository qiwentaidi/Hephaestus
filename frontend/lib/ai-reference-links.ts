export type AIReferenceKind = 'finding' | 'fact'

export interface AIReferenceMatch {
  key: string
  kind: AIReferenceKind
  value: string
  /** The exact text in the source that should become the link label. */
  display: string
  index: number
  end: number
}

export interface AIReferenceCandidate {
  key: string
  kind: AIReferenceKind
  value: string
}

// Canonical refs use the form finding:<id>/fact:<key>. Numeric shorthand is the
// task-exploration node number the Agent actually writes in conclusions
// ("finding 91", "fact #390"). Both forms resolve to the same lookup key.
const referencePattern = /\b(finding|fact)\s*[:：]\s*([^\s<>"'`*()\[\]{}）】》」』，。；：！？、,;!?]+)|\b(finding|fact)\s*#?\s*(\d+)\b/gi
const trailingPunctuation = /[.,;:!?]+$/

export function aiReferenceKey(kind: AIReferenceKind, value: string) {
  return `${kind}:${value}`
}

export function findAIReferenceMatches(text: string): AIReferenceMatch[] {
  const matches: AIReferenceMatch[] = []
  if (!text) return matches
  referencePattern.lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = referencePattern.exec(text))) {
    const kind = (match[1] || match[3] || '').toLowerCase()
    if (kind !== 'finding' && kind !== 'fact') continue
    let value = match[2] ?? match[4] ?? ''
    let end = match.index + match[0].length
    if (match[2] !== undefined) {
      const trimmed = value.replace(trailingPunctuation, '')
      if (!trimmed) continue
      end -= value.length - trimmed.length
      value = trimmed
    }
    if (!value) continue
    matches.push({
      key: aiReferenceKey(kind, value),
      kind,
      value,
      display: text.slice(match.index, end),
      index: match.index,
      end,
    })
  }
  return matches
}

/** Find unique references worth resolving, skipping fenced and inline code. */
export function extractAIReferenceCandidates(source: string): AIReferenceCandidate[] {
  if (!source) return []
  const prose = source
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/~~~[\s\S]*?~~~/g, ' ')
    .replace(/`[^`\n]*`/g, ' ')
  const found = new Map<string, AIReferenceCandidate>()
  for (const match of findAIReferenceMatches(prose)) {
    if (!found.has(match.key)) found.set(match.key, { key: match.key, kind: match.kind, value: match.value })
  }
  return [...found.values()]
}
