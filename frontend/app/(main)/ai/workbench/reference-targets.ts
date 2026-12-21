export function referenceTargets(raw: string, language: string) {
  const value = raw?.trim() || ''
  let targets = value.split(/\r?\n/)
  if (value.startsWith('[') && value.endsWith(']')) {
    try {
      const parsed: unknown = JSON.parse(value)
      if (Array.isArray(parsed)) targets = parsed.filter((item): item is string => typeof item === 'string')
    } catch {
      // Plain text can also be a bracketed IPv6 address.
    }
  }
  const clean = targets.map(item => item.trim()).filter(Boolean)
  const preview = clean.slice(0, 2).join(language === 'zh' ? '、' : ', ')
  const count = clean.length > 2 ? (language === 'zh' ? `等 ${clean.length} 个目标` : `of ${clean.length} targets`) : ''
  return { preview, count }
}
