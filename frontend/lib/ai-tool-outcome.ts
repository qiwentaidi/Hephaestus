export interface ParsedNormaToolOutcome {
  status?: string
  output?: string
  error?: string
  exit_code?: number
}

/**
 * The Norma runtime wraps a tool's actual result in a JSON envelope. The
 * expanded trace is meant to show what the command printed, not the envelope's
 * internal identifiers. Keep the envelope only as an optional raw-detail view.
 */
export function displayNormaToolOutcome(detail?: string | null): { text: string; raw: string } | null {
  const raw = detail ?? ''
  const trimmed = raw.trim()
  if (!trimmed.startsWith('{')) return null
  try {
    const envelope = JSON.parse(trimmed) as ParsedNormaToolOutcome & { runtime?: unknown }
    if (envelope.runtime !== 'norma' || typeof envelope.output !== 'string') return null
    const output = envelope.output.replace(/\s+$/, '')
    const error = typeof envelope.error === 'string' ? envelope.error : ''
    return { text: output || error, raw }
  } catch {
    return null
  }
}
