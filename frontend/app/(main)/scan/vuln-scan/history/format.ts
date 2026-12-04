export type DateFormatMode = 'full' | 'short' | 'time' | 'clock'

export function formatDateTime(
  value: string | undefined,
  language: 'zh' | 'en',
  mode: DateFormatMode = 'full',
): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  const locale = language === 'zh' ? 'zh-CN' : 'en-US'
  if (mode === 'time') {
    return date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
  }
  if (mode === 'clock') {
    return date.toLocaleTimeString(locale, {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    })
  }
  if (mode === 'short') {
    return date.toLocaleString(locale, {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    })
  }
  return date.toLocaleString(locale, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

export function formatDuration(
  milliseconds: number | null,
  template: string,
): string | null {
  if (milliseconds === null || milliseconds <= 0) return null
  const totalSeconds = Math.round(milliseconds / 1000)
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return template
    .replace('{minutes}', String(minutes))
    .replace('{seconds}', String(seconds).padStart(2, '0'))
}

export function formatPercent(value: number | null): string | null {
  if (value === null || !Number.isFinite(value)) return null
  if (value === 0) return '0%'
  return `${value.toFixed(1)}%`
}
