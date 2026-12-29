'use client'

import { useEffect, useMemo, useState } from 'react'
import { LoaderCircle, RefreshCw } from 'lucide-react'
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip as RechartsTooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { fetchWithAuth } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import {
  buildTokenUsageHeatmap,
  fillTokenUsageTrend,
  formatCompactTokenCount,
  summarizeTokenUsage,
  toTokenUsageChartData,
  TOKEN_USAGE_HEATMAP_DAYS,
  type TokenUsageChartPoint,
  type TokenUsagePoint,
  type TokenUsageTotals,
} from '@/lib/token-usage'
import { cn } from '@/lib/utils'
import { TokenUsageHeatmap } from './TokenUsageHeatmap'

const CHART_HEIGHT = 240
const RANGE_OPTIONS = [7, 30, 90] as const

type TokenUsageApiData = TokenUsageTotals & {
  trend: TokenUsagePoint[]
}

function TokenUsageTooltip({
  active,
  payload,
  label,
  messages,
}: {
  active?: boolean
  payload?: Array<{ payload?: TokenUsageChartPoint }>
  label?: string | number
  messages: {
    total: string
    input: string
    output: string
    history: string
    cache: string
  }
}) {
  const point = payload?.[0]?.payload
  if (!active || !point) return null
  const rows: Array<[string, number]> = [
    [messages.total, point.totalTokens],
    [messages.input, point.inputTokens],
    [messages.output, point.outputTokens],
  ]
  if (point.historyTokens > 0) rows.push([messages.history, point.historyTokens])
  if (point.cacheReadTokens > 0) rows.push([messages.cache, point.cacheReadTokens])
  return (
    <div className="min-w-[188px] rounded-lg border border-border bg-popover px-3 py-2 text-xs shadow-lg">
      <p className="mb-1.5 font-semibold text-foreground">{String(label ?? point.date)}</p>
      <div className="space-y-1">
        {rows.map(([name, value]) => (
          <div key={name} className="flex items-center justify-between gap-6">
            <span className="text-muted-foreground">{name}</span>
            <span className="font-medium tabular-nums text-foreground">
              {value.toLocaleString('en-US')}
            </span>
          </div>
        ))}
      </div>
    </div>
  )
}

export function TokenUsageTab() {
  const { t } = useI18n()
  const copy = t.tokenUsagePage
  const [days, setDays] = useState<number>(30)
  const [usage, setUsage] = useState<TokenUsageApiData | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    let active = true
    fetchWithAuth(`/api/v1/dashboard/token-usage?days=${TOKEN_USAGE_HEATMAP_DAYS}`, {
      signal: controller.signal,
      cache: 'no-store',
    })
      .then(async (response) => {
        if (!response.ok) throw new Error(`token usage request failed: ${response.status}`)
        const payload = await response.json()
        if (!payload?.success || !payload?.data) throw new Error('token usage response is invalid')
        if (!active) return
        const data = payload.data
        setUsage({
          totalTokens: Number(data.totalTokens) || 0,
          inputTokens: Number(data.inputTokens) || 0,
          outputTokens: Number(data.outputTokens) || 0,
          cacheReadTokens: Number(data.cacheReadTokens) || 0,
          trend: Array.isArray(data.trend) ? data.trend : [],
        })
      })
      .catch((requestError: { name?: string }) => {
        if (!active || requestError?.name === 'AbortError') return
        setError(true)
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
      controller.abort()
    }
  }, [reloadKey])

  const trend = useMemo(
    () => fillTokenUsageTrend(usage?.trend ?? [], TOKEN_USAGE_HEATMAP_DAYS),
    [usage],
  )
  const rangePoints = useMemo(() => trend.slice(-days), [trend, days])
  const summary = useMemo(() => summarizeTokenUsage(rangePoints), [rangePoints])
  const chartData = useMemo(() => toTokenUsageChartData(rangePoints), [rangePoints])
  const heatmap = useMemo(() => buildTokenUsageHeatmap(trend), [trend])

  const header = (
    <header className="flex flex-wrap items-end justify-between gap-4">
      <div className="space-y-1">
        <h2 className="text-xl font-semibold tracking-tight">{copy.title}</h2>
        <p className="text-sm leading-6 text-muted-foreground">{copy.description}</p>
      </div>
      <div
        role="group"
        aria-label={copy.rangeLabel}
        className="flex shrink-0 items-center gap-0.5 rounded-lg border border-border/70 bg-muted/40 p-0.5"
      >
        {RANGE_OPTIONS.map((option) => (
          <button
            key={option}
            type="button"
            aria-pressed={days === option}
            onClick={() => setDays(option)}
            className={cn(
              'rounded-md px-2.5 py-1 text-xs transition-colors',
              days === option
                ? 'bg-primary/15 text-primary shadow-sm ring-1 ring-primary/25'
                : 'text-muted-foreground hover:bg-background/60 hover:text-foreground',
            )}
          >
            {copy.days.replace('{days}', String(option))}
          </button>
        ))}
      </div>
    </header>
  )

  if (!usage) {
    return (
      <div className="mx-auto w-full max-w-[960px] space-y-6">
        {header}
        <Card className="gap-0 py-0 p-5 sm:p-6">
          {loading ? (
            <div className="flex min-h-[240px] items-center justify-center gap-2 text-sm text-muted-foreground" role="status">
              <LoaderCircle className="size-4 animate-spin" />
              {copy.loading}
            </div>
          ) : (
            <div className="flex min-h-[240px] flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
              <p>{error ? copy.loadFailed : copy.noData}</p>
              {error ? (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setLoading(true)
                    setError(false)
                    setReloadKey((key) => key + 1)
                  }}
                >
                  <RefreshCw className="size-3.5" />
                  {copy.retry}
                </Button>
              ) : null}
            </div>
          )}
        </Card>
      </div>
    )
  }

  const totalDetail = summary.totalTokens.toLocaleString('en-US')
  const inputDetail = summary.inputTokens > 0
    ? copy.inputShare.replace('{percent}', (summary.inputShare * 100).toFixed(1))
    : '—'
  const outputDetail = summary.outputTokens > 0
    ? copy.outputShare.replace('{percent}', (summary.outputShare * 100).toFixed(1))
    : '—'
  const cacheDetail = summary.inputTokens > 0
    ? copy.cacheInputShare.replace('{percent}', (summary.cacheInputShare * 100).toFixed(1))
    : '—'
  const metrics = [
    { label: copy.totalUsage, value: summary.totalTokens, detail: totalDetail },
    { label: t.tokenUsage.input, value: summary.inputTokens, detail: inputDetail },
    { label: t.tokenUsage.output, value: summary.outputTokens, detail: outputDetail },
    { label: t.tokenUsage.cacheRead, value: summary.cacheReadTokens, detail: cacheDetail },
  ]

  return (
    <div className="mx-auto w-full max-w-[960px] space-y-6">
      {header}

      <Card className="gap-0 py-0 p-5 sm:p-6">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">
            {copy.lastDays.replace('{days}', String(days))}
          </h3>
          <p className="text-[11px] text-muted-foreground">
            {copy.allTimeTotal.replace('{total}', formatCompactTokenCount(usage.totalTokens))}
            {' · '}
            {t.tokenUsage.recordedOnly}
          </p>
        </div>
        <div className="mt-4 grid grid-cols-2 gap-x-5 gap-y-5 xl:grid-cols-4">
          {metrics.map((metric) => (
            <div
              key={metric.label}
              className="min-w-0 xl:border-l xl:border-border/60 xl:pl-5 xl:first:border-l-0 xl:first:pl-0"
            >
              <p className="text-xs text-muted-foreground">{metric.label}</p>
              <p
                className="mt-1.5 text-2xl font-semibold leading-none tracking-tight text-foreground tabular-nums"
                title={metric.value.toLocaleString('en-US')}
              >
                {formatCompactTokenCount(metric.value)}
              </p>
              <p className="mt-2 text-[11px] text-muted-foreground">{metric.detail}</p>
            </div>
          ))}
        </div>
      </Card>

      <Card className="gap-0 py-0 p-5 sm:p-6">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">{copy.dailyTitle}</h3>
          <div className="flex items-center gap-3 text-[11px] text-muted-foreground">
            <span className="flex items-center gap-1.5">
              <span className="size-1.5 rounded-full bg-blue-500" />
              {t.tokenUsage.inputShort}
            </span>
            <span className="flex items-center gap-1.5">
              <span className="size-1.5 rounded-full bg-amber-500" />
              {t.tokenUsage.outputShort}
            </span>
            {summary.historyTokens > 0 ? (
              <span className="flex items-center gap-1.5">
                <span className="size-1.5 rounded-full bg-muted-foreground/40" />
                {copy.historyOnly}
              </span>
            ) : null}
          </div>
        </div>
        <div
          role="img"
          aria-label={copy.dailyTitle}
          className="h-[240px] w-full text-muted-foreground"
        >
          {!summary.hasUsage ? (
            <div className="flex h-full items-center justify-center rounded-lg border border-dashed border-border text-sm text-muted-foreground">
              {copy.noData}
            </div>
          ) : (
            <ResponsiveContainer width="100%" height={CHART_HEIGHT}>
              <BarChart
                data={chartData}
                margin={{ top: 8, right: 4, left: 0, bottom: 0 }}
                barCategoryGap={days > 30 ? '12%' : '28%'}
              >
                <CartesianGrid
                  vertical={false}
                  strokeDasharray="3 4"
                  stroke="var(--border)"
                  opacity={0.7}
                />
                <XAxis
                  dataKey="date"
                  tick={{ fontSize: 10, fill: 'currentColor' }}
                  tickFormatter={(value) => String(value).slice(5)}
                  tickLine={false}
                  axisLine={false}
                  tickMargin={6}
                  interval={Math.max(0, Math.ceil(days / 8) - 1)}
                />
                <YAxis
                  tick={{ fontSize: 10, fill: 'currentColor' }}
                  tickFormatter={(value) => formatCompactTokenCount(Number(value))}
                  tickLine={false}
                  axisLine={false}
                  width={42}
                />
                <RechartsTooltip
                  cursor={{ fill: 'var(--muted)', opacity: 0.6 }}
                  content={(
                    <TokenUsageTooltip
                      messages={{
                        total: t.tokenUsage.total,
                        input: t.tokenUsage.inputShort,
                        output: t.tokenUsage.outputShort,
                        history: copy.historyOnly,
                        cache: t.tokenUsage.cacheRead,
                      }}
                    />
                  )}
                />
                <Bar
                  dataKey="inputTokens"
                  stackId="token"
                  style={{ fill: 'var(--color-blue-500)' }}
                  radius={[2, 2, 0, 0]}
                  maxBarSize={days > 30 ? 10 : 26}
                  isAnimationActive={false}
                />
                <Bar
                  dataKey="outputTokens"
                  stackId="token"
                  style={{ fill: 'var(--color-amber-500)' }}
                  radius={[2, 2, 0, 0]}
                  maxBarSize={days > 30 ? 10 : 26}
                  isAnimationActive={false}
                />
                {summary.historyTokens > 0 ? (
                  <Bar
                    dataKey="historyTokens"
                    stackId="token"
                    style={{ fill: 'var(--muted-foreground)', fillOpacity: 0.32 }}
                    radius={[2, 2, 0, 0]}
                    maxBarSize={days > 30 ? 10 : 26}
                    isAnimationActive={false}
                  />
                ) : null}
              </BarChart>
            </ResponsiveContainer>
          )}
        </div>
      </Card>

      <TokenUsageHeatmap heatmap={heatmap} />
    </div>
  )
}
