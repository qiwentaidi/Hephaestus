export const TOKEN_USAGE_HEATMAP_DAYS = 365
export const TOKEN_USAGE_HEATMAP_WEEKS = 53

export type TokenUsagePoint = {
  date: string
  totalTokens: number
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
}

export type TokenUsageTotals = {
  totalTokens: number
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
}

export type TokenUsageSummary = TokenUsageTotals & {
  historyTokens: number
  hasUsage: boolean
  inputShare: number
  outputShare: number
  historyShare: number
  cacheInputShare: number
}

export type TokenUsageChartPoint = TokenUsagePoint & {
  historyTokens: number
}

export type TokenUsageHeatmapCell = {
  date: string
  point: TokenUsagePoint | null
  level: number
}

export type TokenUsageHeatmapWeek = {
  days: TokenUsageHeatmapCell[]
}

export type TokenUsageHeatmapMonth = {
  weekIndex: number
  year: number
  month: number
}

export type TokenUsageHeatmap = {
  weeks: TokenUsageHeatmapWeek[]
  months: TokenUsageHeatmapMonth[]
  totalTokens: number
  activeDays: number
  peakDate: string | null
  maxTokens: number
}

function tokenCount(value: unknown) {
  const number = Number(value)
  return Number.isFinite(number) && number > 0 ? number : 0
}

function zeroPoint(date: string): TokenUsagePoint {
  return {
    date,
    totalTokens: 0,
    inputTokens: 0,
    outputTokens: 0,
    cacheReadTokens: 0,
  }
}

function normalizePoint(point: Partial<TokenUsagePoint>, date: string): TokenUsagePoint {
  return {
    date: typeof point.date === 'string' && point.date ? point.date : date,
    totalTokens: tokenCount(point.totalTokens),
    inputTokens: tokenCount(point.inputTokens),
    outputTokens: tokenCount(point.outputTokens),
    cacheReadTokens: tokenCount(point.cacheReadTokens),
  }
}

export function utcDateKey(date: Date) {
  return new Date(
    Date.UTC(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate()),
  ).toISOString().slice(0, 10)
}

export function shiftUtcDate(dateKey: string, days: number) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(dateKey)) return dateKey
  const [year, month, day] = dateKey.split('-').map(Number)
  const date = new Date(Date.UTC(year, month - 1, day))
  date.setUTCDate(date.getUTCDate() + Math.trunc(days))
  return date.toISOString().slice(0, 10)
}

// The API groups usage by UTC date. Fill missing days with UTC keys so the
// first/last days are not dropped for users east or west of UTC.
export function fillTokenUsageTrend(
  points: TokenUsagePoint[],
  days: number,
  now = new Date(),
): TokenUsagePoint[] {
  const count = Math.max(1, Math.floor(days))
  const byDate = new Map<string, TokenUsagePoint>()
  for (const point of points) {
    if (point?.date) byDate.set(point.date, point)
  }
  const today = utcDateKey(now)
  const result: TokenUsagePoint[] = []
  for (let index = 0; index < count; index += 1) {
    const date = shiftUtcDate(today, index - count + 1)
    const point = byDate.get(date)
    result.push(point ? normalizePoint(point, date) : zeroPoint(date))
  }
  return result
}

export function summarizeTokenUsage(points: TokenUsagePoint[]): TokenUsageSummary {
  let totalTokens = 0
  let inputTokens = 0
  let outputTokens = 0
  let cacheReadTokens = 0
  for (const point of points) {
    totalTokens += tokenCount(point.totalTokens)
    inputTokens += tokenCount(point.inputTokens)
    outputTokens += tokenCount(point.outputTokens)
    cacheReadTokens += tokenCount(point.cacheReadTokens)
  }
  const detailedTokens = inputTokens + outputTokens
  const historyTokens = Math.max(totalTokens - detailedTokens, 0)
  const denominator = Math.max(totalTokens, detailedTokens, 1)
  return {
    totalTokens,
    inputTokens,
    outputTokens,
    cacheReadTokens,
    historyTokens,
    hasUsage: totalTokens > 0 || detailedTokens > 0,
    inputShare: inputTokens / denominator,
    outputShare: outputTokens / denominator,
    historyShare: historyTokens / denominator,
    cacheInputShare: inputTokens > 0
      ? Math.min(Math.max(cacheReadTokens / inputTokens, 0), 1)
      : 0,
  }
}

export function toTokenUsageChartData(points: TokenUsagePoint[]): TokenUsageChartPoint[] {
  return points.map((point) => {
    const totalTokens = tokenCount(point.totalTokens)
    const detailedTokens = tokenCount(point.inputTokens) + tokenCount(point.outputTokens)
    return {
      ...point,
      totalTokens,
      inputTokens: tokenCount(point.inputTokens),
      outputTokens: tokenCount(point.outputTokens),
      cacheReadTokens: tokenCount(point.cacheReadTokens),
      historyTokens: Math.max(totalTokens - detailedTokens, 0),
    }
  })
}

export function tokenUsageHeatmapLevel(totalTokens: number, maxTokens: number) {
  if (!(totalTokens > 0) || !(maxTokens > 0)) return 0
  const ratio = totalTokens / maxTokens
  if (ratio <= 0.25) return 1
  if (ratio <= 0.5) return 2
  if (ratio <= 0.75) return 3
  return 4
}

// The calendar always ends with the current week and shows 53 columns. Cells
// before the requested range or after today have no point and are not drawn.
export function buildTokenUsageHeatmap(
  points: TokenUsagePoint[],
  options: { now?: Date; weeks?: number; days?: number } = {},
): TokenUsageHeatmap {
  const now = options.now ?? new Date()
  const weekCount = Math.max(1, Math.floor(options.weeks ?? TOKEN_USAGE_HEATMAP_WEEKS))
  const dayCount = Math.max(1, Math.floor(options.days ?? TOKEN_USAGE_HEATMAP_DAYS))
  const today = utcDateKey(now)
  const rangeStart = shiftUtcDate(today, -(dayCount - 1))
  const [year, month, day] = today.split('-').map(Number)
  const weekday = (new Date(Date.UTC(year, month - 1, day)).getUTCDay() + 6) % 7
  const gridStart = shiftUtcDate(today, -weekday - (weekCount - 1) * 7)
  const byDate = new Map<string, TokenUsagePoint>()
  for (const point of points) {
    if (point?.date) byDate.set(point.date, normalizePoint(point, point.date))
  }

  const weeks: TokenUsageHeatmapWeek[] = []
  let totalTokens = 0
  let activeDays = 0
  let maxTokens = 0
  let peakDate: string | null = null

  for (let weekIndex = 0; weekIndex < weekCount; weekIndex += 1) {
    const days: TokenUsageHeatmapCell[] = []
    for (let dayIndex = 0; dayIndex < 7; dayIndex += 1) {
      const date = shiftUtcDate(gridStart, weekIndex * 7 + dayIndex)
      const inRange = date >= rangeStart && date <= today
      let point: TokenUsagePoint | null = null
      if (inRange) {
        point = byDate.get(date) ?? zeroPoint(date)
        totalTokens += point.totalTokens
        if (point.totalTokens > 0) activeDays += 1
        if (point.totalTokens > 0 && point.totalTokens >= maxTokens) {
          maxTokens = point.totalTokens
          peakDate = date
        }
      }
      days.push({ date, point, level: 0 })
    }
    weeks.push({ days })
  }

  if (maxTokens > 0) {
    for (const week of weeks) {
      for (const cell of week.days) {
        if (cell.point) cell.level = tokenUsageHeatmapLevel(cell.point.totalTokens, maxTokens)
      }
    }
  }

  const months: TokenUsageHeatmapMonth[] = []
  weeks.forEach((week, weekIndex) => {
    const first = week.days.find((cell) => cell.point)
    if (!first) return
    const [cellYear, cellMonth] = first.date.split('-').map(Number)
    const previous = months.at(-1)
    if (!previous || previous.year !== cellYear || previous.month !== cellMonth) {
      months.push({ weekIndex, year: cellYear, month: cellMonth })
    }
  })
  // Avoid overlapping the first day of a month with the trailing previous
  // month label when the range starts near a month boundary.
  if (months.length > 1 && months[1].weekIndex - months[0].weekIndex < 3) {
    months.shift()
  }

  return { weeks, months, totalTokens, activeDays, peakDate, maxTokens }
}

export function formatCompactTokenCount(value: number) {
  if (!Number.isFinite(value)) return '0'
  const absValue = Math.abs(value)
  if (absValue < 1000) return String(value)
  const units = [
    { threshold: 1_000_000_000, suffix: 'B' },
    { threshold: 1_000_000, suffix: 'M' },
    { threshold: 1_000, suffix: 'K' },
  ]
  const unit = units.find(({ threshold }) => absValue >= threshold)
  if (!unit) return String(value)
  const scaledValue = value / unit.threshold
  const digits = Math.abs(scaledValue) >= 100 ? 0 : 1
  return `${parseFloat(scaledValue.toFixed(digits))}${unit.suffix}`
}
