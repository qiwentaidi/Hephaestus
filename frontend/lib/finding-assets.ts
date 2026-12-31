const URL_PATTERN = /https?:\/\/[^\s<>"'，,。；;、）】》\]]+/giu
const TRAILING_PUNCTUATION = /[.,;:!?，。；：！？、)）\]】}》〉"']+$/u

/**
 * The finding view stores its affected target as free-form text. Older reports
 * often put several URLs in that text, so recover those URLs for a compact UI;
 * fall back to explicit list separators for host / package style targets.
 */
export function findingAssets(rawTarget?: string | null, fallback?: string | null): string[] {
  const value = (rawTarget ?? '').trim() || (fallback ?? '').trim()
  if (!value) return []
  const urls = Array.from(value.matchAll(URL_PATTERN), match => match[0].replace(TRAILING_PUNCTUATION, ''))
    .filter(Boolean)
  if (urls.length > 1) return Array.from(new Set(urls))
  const parts = value.split(/\r?\n|[；;、]/u).map(part => part.trim()).filter(Boolean)
  return Array.from(new Set(parts.length > 1 ? parts : [value]))
}
