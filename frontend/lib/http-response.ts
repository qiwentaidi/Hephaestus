const HTTP_STATUS_LINE = /^HTTP\/\d+(?:\.\d+)?\s+\d{3}(?:\s|$)/
const HEADER_SEPARATOR = /\r?\n\r?\n/
const LARGE_INTEGER_MARKER_PREFIX = '\u0000__HEPHAESTUS_JSON_NUMBER_'
const JSON_NUMBER = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/

export type HttpResponseParts = {
  header: string
  separator: string
  body: string
}

export function splitHttpResponse(response: string): HttpResponseParts | null {
  if (!response) return null
  const firstLineEnd = response.search(/\r?\n/)
  const firstLine = firstLineEnd === -1 ? response : response.slice(0, firstLineEnd)
  if (!HTTP_STATUS_LINE.test(firstLine)) return null
  const match = HEADER_SEPARATOR.exec(response)
  if (!match || match.index === undefined) return null
  return {
    header: response.slice(0, match.index),
    separator: match[0],
    body: response.slice(match.index + match[0].length),
  }
}

export function getResponseBody(response: string): string {
  return splitHttpResponse(response)?.body ?? response
}

function replaceUnsafeJsonIntegers(input: string): { json: string; values: string[] } {
  const values: string[] = []
  let json = ''
  let index = 0
  let inString = false
  let escaped = false

  while (index < input.length) {
    const char = input[index]
    if (inString) {
      json += char
      if (escaped) escaped = false
      else if (char === '\\') escaped = true
      else if (char === '"') inString = false
      index += 1
      continue
    }
    if (char === '"') {
      inString = true
      json += char
      index += 1
      continue
    }
    if (char === '-' || (char >= '0' && char <= '9')) {
      const match = JSON_NUMBER.exec(input.slice(index))
      const token = match?.[0] ?? char
      if (/^-?\d+$/.test(token)) {
        let unsafe = false
        try {
          const value = BigInt(token)
          unsafe = value > BigInt(Number.MAX_SAFE_INTEGER) || value < -BigInt(Number.MAX_SAFE_INTEGER)
        } catch {
          unsafe = false
        }
        if (unsafe) {
          values.push(token)
          json += JSON.stringify(`${LARGE_INTEGER_MARKER_PREFIX}${values.length - 1}__`)
          index += token.length
          continue
        }
      }
      json += token
      index += token.length
      continue
    }
    json += char
    index += 1
  }

  return { json, values }
}

export function formatJsonPreservingLargeIntegers(input: string): string {
  const transformed = replaceUnsafeJsonIntegers(input)
  const parsed = JSON.parse(transformed.json)
  let formatted = JSON.stringify(parsed, null, 2)
  transformed.values.forEach((value, index) => {
    const marker = JSON.stringify(`${LARGE_INTEGER_MARKER_PREFIX}${index}__`)
    formatted = formatted.split(marker).join(value)
  })
  return formatted
}

// Formats only the JSON response body. Status line, response headers and the
// original header/body separator stay untouched. Returns null when the body is
// not a JSON object or array, so callers can hide the formatting switch.
export function formatResponseJson(response: string): string | null {
  const parts = splitHttpResponse(response)
  const body = (parts ? parts.body : response).trim()
  if (!body || !(body.startsWith('{') || body.startsWith('['))) return null
  try {
    const formatted = formatJsonPreservingLargeIntegers(body)
    return parts ? `${parts.header}${parts.separator}${formatted}` : formatted
  } catch {
    return null
  }
}
