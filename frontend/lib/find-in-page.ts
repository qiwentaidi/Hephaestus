export const FIND_MATCH_HIGHLIGHT = 'hph-find-match'
export const FIND_CURRENT_HIGHLIGHT = 'hph-find-current'

export type FindMatchOffset = { start: number; end: number }

const REGEXP_SPECIAL = /[.*+?^${}()|[\]\\]/g

/**
 * Locate every non-overlapping, case-insensitive occurrence of a literal query.
 * Offsets are code-unit indexes into the original text so DOM text ranges can be
 * rebuilt without touching the rendered DOM.
 */
export function findMatchOffsets(text: string, query: string): FindMatchOffset[] {
  if (!text || !query) return []
  const pattern = new RegExp(query.replace(REGEXP_SPECIAL, '\\$&'), 'gi')
  const matches: FindMatchOffset[] = []
  let match = pattern.exec(text)
  while (match) {
    if (!match[0]) {
      pattern.lastIndex += 1
    } else {
      matches.push({ start: match.index, end: match.index + match[0].length })
    }
    match = pattern.exec(text)
  }
  return matches
}

export function isFindShortcut(event: { key: string; ctrlKey: boolean; metaKey: boolean; altKey: boolean; shiftKey?: boolean }): boolean {
  return !event.altKey && !event.shiftKey && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'f'
}
