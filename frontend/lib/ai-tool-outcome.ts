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
export function displayNormaToolOutcome(detail?: string | null): { text: string; raw: string; exitCode?: number } | null {
  const raw = detail ?? ''
  const trimmed = raw.trim()
  if (!trimmed.startsWith('{')) return null
  try {
    const envelope = JSON.parse(trimmed) as ParsedNormaToolOutcome & { runtime?: unknown }
    if (envelope.runtime !== 'norma' || typeof envelope.output !== 'string') return null
    const output = envelope.output.replace(/\s+$/, '')
    const error = typeof envelope.error === 'string' ? envelope.error : ''
    const result = { text: output || error, raw }
    return Number.isInteger(envelope.exit_code) ? { ...result, exitCode: envelope.exit_code } : result
  } catch {
    return null
  }
}

// Keep plain output and partial JSON intact. Copy always uses the original text.
export function formatToolOutput(text: string) {
  if (/^\s*(?:\{|\[)/.test(text) && text.length <= 100_000) {
    try {
      return { content: JSON.stringify(JSON.parse(text), null, 2), json: true }
    } catch {
      // The service may return a truncated output summary.
    }
  }
  return { content: text, json: false }
}
