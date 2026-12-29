import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { test } from 'node:test'
import ts from 'typescript'

const require = createRequire(import.meta.url)
function load(path) {
  const source = readFileSync(new URL(path, import.meta.url), 'utf8')
  const compiled = ts.transpileModule(source, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
    },
  }).outputText
  const exports = {}
  new Function('exports', 'require', compiled)(exports, require)
  return exports
}

const {
  TOKEN_USAGE_HEATMAP_DAYS,
  buildTokenUsageHeatmap,
  fillTokenUsageTrend,
  formatCompactTokenCount,
  shiftUtcDate,
  summarizeTokenUsage,
  toTokenUsageChartData,
  tokenUsageHeatmapLevel,
} = load('../lib/token-usage.ts')

const now = new Date('2026-12-29T23:30:00Z')
const points = [
  { date: '2025-12-30', totalTokens: 1000, inputTokens: 600, outputTokens: 200, cacheReadTokens: 300 },
  { date: '2026-12-29', totalTokens: 500, inputTokens: 0, outputTokens: 0, cacheReadTokens: 0 },
]

test('fills the requested UTC window without dropping the newest day', () => {
  const trend = fillTokenUsageTrend(points, TOKEN_USAGE_HEATMAP_DAYS, now)
  assert.equal(trend.length, 365)
  assert.equal(trend[0].date, '2025-12-30')
  assert.equal(trend.at(-1).date, '2026-12-29')
  assert.deepEqual(trend.find((point) => point.date === '2026-06-15'), {
    date: '2026-06-15',
    totalTokens: 0,
    inputTokens: 0,
    outputTokens: 0,
    cacheReadTokens: 0,
  })
  assert.equal(shiftUtcDate('2026-01-01', -1), '2025-12-31')
})

test('summarizes detailed and history-only usage without inventing input/output tokens', () => {
  const summary = summarizeTokenUsage(points)
  assert.deepEqual(
    {
      totalTokens: summary.totalTokens,
      inputTokens: summary.inputTokens,
      outputTokens: summary.outputTokens,
      cacheReadTokens: summary.cacheReadTokens,
      historyTokens: summary.historyTokens,
      hasUsage: summary.hasUsage,
    },
    {
      totalTokens: 1500,
      inputTokens: 600,
      outputTokens: 200,
      cacheReadTokens: 300,
      historyTokens: 700,
      hasUsage: true,
    },
  )
  assert.equal(summary.inputShare.toFixed(4), '0.4000')
  assert.equal(summary.outputShare.toFixed(4), '0.1333')
  assert.equal(summary.historyShare.toFixed(4), '0.4667')
  assert.equal(summary.cacheInputShare.toFixed(4), '0.5000')
  assert.equal(toTokenUsageChartData(points)[1].historyTokens, 500)
  assert.equal(summarizeTokenUsage([]).hasUsage, false)
  assert.equal(summarizeTokenUsage([{ date: '2026-01-01', totalTokens: 10, inputTokens: 0, outputTokens: 0, cacheReadTokens: 0 }]).inputShare, 0)
})

test('builds a 53-week heatmap from the annual window with weekday-aligned padding', () => {
  const heatmap = buildTokenUsageHeatmap(fillTokenUsageTrend(points, TOKEN_USAGE_HEATMAP_DAYS, now), { now })
  const cells = heatmap.weeks.flatMap((week) => week.days)
  assert.equal(heatmap.weeks.length, 53)
  assert.equal(cells.length, 53 * 7)
  assert.equal(cells.filter((cell) => cell.point).length, 365)
  assert.equal(heatmap.totalTokens, 1500)
  assert.equal(heatmap.activeDays, 2)
  assert.equal(heatmap.maxTokens, 1000)
  assert.equal(heatmap.peakDate, '2025-12-30')
  assert.equal(cells.find((cell) => cell.date === '2026-12-29').level, 2)
  assert.equal(cells.find((cell) => cell.date === '2025-12-30').level, 4)
  assert.equal(cells.find((cell) => cell.date === '2025-12-29').point, null)
  assert.equal(cells.find((cell) => cell.date === '2027-01-01').point, null)
  assert.equal(heatmap.months[0].year, 2026)
  assert.equal(heatmap.months[0].month, 1)
  assert.equal(heatmap.months.at(-1).month, 12)
  assert.equal(tokenUsageHeatmapLevel(0, 1000), 0)
  assert.equal(tokenUsageHeatmapLevel(250, 1000), 1)
  assert.equal(tokenUsageHeatmapLevel(500, 1000), 2)
  assert.equal(tokenUsageHeatmapLevel(750, 1000), 3)
  assert.equal(tokenUsageHeatmapLevel(1000, 1000), 4)
  assert.equal(buildTokenUsageHeatmap([], { now }).totalTokens, 0)
})

test('formats compact token counts safely', () => {
  assert.equal(formatCompactTokenCount(0), '0')
  assert.equal(formatCompactTokenCount(Number.NaN), '0')
  assert.equal(formatCompactTokenCount(999), '999')
  assert.equal(formatCompactTokenCount(1500), '1.5K')
  assert.equal(formatCompactTokenCount(1_234_567), '1.2M')
  assert.equal(formatCompactTokenCount(2_000_000_000), '2B')
})

test('keeps Token usage copy and the settings tab in both locales', () => {
  const { zh } = load('../lib/i18n/locales/zh.ts')
  const { en } = load('../lib/i18n/locales/en.ts')
  assert.deepEqual(Object.keys(zh.tokenUsagePage).sort(), Object.keys(en.tokenUsagePage).sort())
  assert.deepEqual(Object.keys(zh.tokenUsagePage.heatmap).sort(), Object.keys(en.tokenUsagePage.heatmap).sort())
  assert.deepEqual(Object.keys(zh.settings.tabs).sort(), Object.keys(en.settings.tabs).sort())
  assert.ok(zh.settings.tabs.tokenUsage)
  assert.ok(en.settings.tabs.tokenUsage)
  assert.equal(zh.settings.tabs.tokenUsage, '用量统计')
  assert.equal(en.settings.tabs.tokenUsage, 'Usage statistics')
  assert.equal(zh.tokenUsagePage.title, '用量统计')
  assert.equal(en.tokenUsagePage.title, 'Usage statistics')
  assert.doesNotMatch(JSON.stringify(zh.tokenUsagePage), /Token 使用/)
  assert.equal(zh.tokenUsagePage.heatmap.title, '热力图')
  assert.equal(en.tokenUsagePage.heatmap.title, 'Heatmap')
  assert.equal('description' in zh.tokenUsagePage.heatmap, false)
  assert.equal('description' in en.tokenUsagePage.heatmap, false)
})

test('routes Token usage through the settings tab and user menu, not the dashboard', () => {
  const dashboard = readFileSync(new URL('../app/(main)/dashboard/page.tsx', import.meta.url), 'utf8')
  const layout = readFileSync(new URL('../app/(main)/MainLayoutClient.tsx', import.meta.url), 'utf8')
  const settings = readFileSync(new URL('../app/(main)/settings/components/SettingsContent.tsx', import.meta.url), 'utf8')
  const heatmap = readFileSync(new URL('../app/(main)/settings/components/TokenUsageHeatmap.tsx', import.meta.url), 'utf8')
  assert.doesNotMatch(dashboard, /dashboard\/token-usage/)
  assert.match(layout, /navigateTo\("\/settings\?tabs=token-usage"\)/)
  assert.match(settings, /value: 'token-usage'/)
  assert.match(settings, /<TokenUsageTab \/>/)
  assert.match(heatmap, /\{copy\.title\}<\/h3>/)
  assert.doesNotMatch(heatmap, /CalendarDays|copy\.description/)
})

test('heatmap fills the card width and keeps hover highlights inside cells', () => {
  const heatmap = readFileSync(new URL('../app/(main)/settings/components/TokenUsageHeatmap.tsx', import.meta.url), 'utf8')
  assert.match(heatmap, /repeat\(\$\{heatmap\.weeks\.length\}, minmax\(0, 1fr\)\)/)
  assert.match(heatmap, /min-w-\[760px\]/)
  assert.match(heatmap, /hover:ring-1 hover:ring-inset/)
  assert.match(heatmap, /focus-visible:ring-2 focus-visible:ring-inset/)
  assert.doesNotMatch(heatmap, /CELL_SIZE|size-3/)
})
