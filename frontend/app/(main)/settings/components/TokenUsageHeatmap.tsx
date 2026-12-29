'use client'

import { useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { Card } from '@/components/ui/card'
import { useI18n } from '@/lib/i18n'
import {
  formatCompactTokenCount,
  shiftUtcDate,
  type TokenUsageHeatmap as TokenUsageHeatmapData,
  type TokenUsageHeatmapCell,
} from '@/lib/token-usage'
import { cn } from '@/lib/utils'

const CELL_GAP = 3
const HEATMAP_LEVELS = [
  'color-mix(in srgb, var(--muted) 80%, transparent)',
  'color-mix(in srgb, var(--primary) 22%, var(--muted))',
  'color-mix(in srgb, var(--primary) 42%, var(--muted))',
  'color-mix(in srgb, var(--primary) 66%, var(--muted))',
  'var(--primary)',
]

export function TokenUsageHeatmap({ heatmap }: { heatmap: TokenUsageHeatmapData }) {
  const { language, t } = useI18n()
  const copy = t.tokenUsagePage.heatmap
  const [detailDate, setDetailDate] = useState<string | null>(null)
  const [focusDate, setFocusDate] = useState<string | null>(null)
  const gridRef = useRef<HTMLDivElement>(null)
  const cells = useMemo(() => heatmap.weeks.flatMap((week) => week.days), [heatmap.weeks])
  const dateFormatter = useMemo(
    () => new Intl.DateTimeFormat(language === 'zh' ? 'zh-CN' : 'en-US', {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
      timeZone: 'UTC',
    }),
    [language],
  )
  const monthFormatter = useMemo(
    () => new Intl.DateTimeFormat(language === 'zh' ? 'zh-CN' : 'en-US', {
      month: 'short',
      timeZone: 'UTC',
    }),
    [language],
  )
  const formatDate = (date: string) => dateFormatter.format(new Date(`${date}T00:00:00Z`))
  const formatMonth = (year: number, month: number) =>
    monthFormatter.format(new Date(Date.UTC(year, month - 1, 1)))
  const gridColumns = `20px repeat(${heatmap.weeks.length}, minmax(0, 1fr))`
  const gridStyle = {
    gridTemplateColumns: gridColumns,
    gridTemplateRows: 'repeat(7, auto)',
    gap: CELL_GAP,
  }
  const monthHeaderStyle = {
    gridTemplateColumns: gridColumns,
    gap: CELL_GAP,
  }

  const lastCell = [...cells].reverse().find((cell) => cell.point)
  const rovingDate = focusDate ?? lastCell?.date ?? ''
  const detailCell = detailDate
    ? cells.find((cell) => cell.date === detailDate)
    : cells.find((cell) => cell.date === heatmap.peakDate)
  const detailPoint = detailCell?.point

  const moveFocus = (event: KeyboardEvent<HTMLButtonElement>, date: string) => {
    const delta = event.key === 'ArrowLeft'
      ? -7
      : event.key === 'ArrowRight'
        ? 7
        : event.key === 'ArrowUp'
          ? -1
          : event.key === 'ArrowDown'
            ? 1
            : 0
    if (!delta) return
    event.preventDefault()
    const nextDate = shiftUtcDate(date, delta)
    const nextButton = gridRef.current?.querySelector<HTMLButtonElement>(
      `[data-token-date="${nextDate}"]`,
    )
    if (!nextButton) return
    setFocusDate(nextDate)
    setDetailDate(nextDate)
    nextButton.focus()
  }

  const renderCell = (cell: TokenUsageHeatmapCell, index: number) => {
    if (!cell.point) {
      return <span key={`${cell.date}-${index}`} className="aspect-square w-full" aria-hidden="true" />
    }
    const label = copy.cellLabel
      .replace('{date}', formatDate(cell.date))
      .replace('{total}', cell.point.totalTokens.toLocaleString('en-US'))
      .replace('{input}', cell.point.inputTokens.toLocaleString('en-US'))
      .replace('{output}', cell.point.outputTokens.toLocaleString('en-US'))
    return (
      <button
        key={cell.date}
        type="button"
        data-token-date={cell.date}
        tabIndex={cell.date === rovingDate ? 0 : -1}
        aria-label={label}
        className={cn(
          'aspect-square w-full cursor-default rounded-[2px] outline-none transition-shadow',
          'hover:ring-1 hover:ring-inset hover:ring-foreground/50 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring',
          cell.date === detailCell?.date && 'ring-1 ring-inset ring-foreground/70',
        )}
        style={{ backgroundColor: HEATMAP_LEVELS[cell.level] }}
        onMouseEnter={() => setDetailDate(cell.date)}
        onMouseLeave={(event) => {
          if (document.activeElement !== event.currentTarget) {
            setDetailDate((current) => current === cell.date ? null : current)
          }
        }}
        onFocus={() => {
          setFocusDate(cell.date)
          setDetailDate(cell.date)
        }}
        onBlur={() => setDetailDate((current) => current === cell.date ? null : current)}
        onKeyDown={(event) => moveFocus(event, cell.date)}
      />
    )
  }

  return (
    <Card className="gap-0 py-0 p-5 sm:p-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <h3 className="text-sm font-semibold text-foreground">{copy.title}</h3>
        <dl className="flex items-start gap-6">
          <div>
            <dt className="text-[11px] text-muted-foreground">{copy.total}</dt>
            <dd className="mt-1 text-base font-semibold tabular-nums text-foreground">
              {formatCompactTokenCount(heatmap.totalTokens)}
            </dd>
          </div>
          <div>
            <dt className="text-[11px] text-muted-foreground">{copy.activeDays}</dt>
            <dd className="mt-1 text-base font-semibold tabular-nums text-foreground">
              {copy.activeDaysValue.replace('{count}', String(heatmap.activeDays))}
            </dd>
          </div>
        </dl>
      </div>

      {heatmap.totalTokens === 0 ? (
        <div className="mt-4 flex min-h-[150px] items-center justify-center rounded-lg border border-dashed border-border text-sm text-muted-foreground">
          {copy.empty}
        </div>
      ) : (
        <>
          <div className="mt-4 min-w-0 overflow-x-auto pb-1">
            <div className="w-full min-w-[760px] pr-2">
              <div className="mb-1 grid h-4" style={monthHeaderStyle}>
                <span aria-hidden="true" />
                {heatmap.weeks.map((_, weekIndex) => {
                  const month = heatmap.months.find((candidate) => candidate.weekIndex === weekIndex)
                  return (
                    <span key={weekIndex} className="relative">
                      {month ? (
                        <span className="absolute left-0 top-0 whitespace-nowrap text-[10px] leading-4 text-muted-foreground">
                          {formatMonth(month.year, month.month)}
                        </span>
                      ) : null}
                    </span>
                  )
                })}
              </div>
              <div
                ref={gridRef}
                role="group"
                aria-label={copy.gridLabel}
                className="grid grid-flow-col"
                style={gridStyle}
              >
                {Array.from({ length: 7 }, (_, index) => (
                  <span
                    key={`weekday-${index}`}
                    aria-hidden="true"
                    className="flex items-center text-[10px] leading-none text-muted-foreground"
                  >
                    {index === 0 ? copy.monday : index === 2 ? copy.wednesday : index === 4 ? copy.friday : ''}
                  </span>
                ))}
                {cells.map(renderCell)}
              </div>
            </div>
          </div>

          <div className="mt-2 flex min-h-5 flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-3">
            <div className="min-w-0 truncate text-[11px] text-muted-foreground" aria-live="polite">
              {detailCell && detailPoint ? (
                <>
                  <span className="font-medium text-foreground">{formatDate(detailCell.date)}</span>
                  <span className="mx-1.5 text-border">/</span>
                  <span className="font-medium tabular-nums text-foreground">
                    {formatCompactTokenCount(detailPoint.totalTokens)}
                  </span>{' '}
                  Token
                  <span className="mx-1.5">·</span>
                  {t.tokenUsage.inputShort} {formatCompactTokenCount(detailPoint.inputTokens)}
                  <span className="mx-1.5">/</span>
                  {t.tokenUsage.outputShort} {formatCompactTokenCount(detailPoint.outputTokens)}
                </>
              ) : null}
            </div>
            <div className="flex shrink-0 items-center gap-1 text-[10px] text-muted-foreground">
              <span>{copy.less}</span>
              {HEATMAP_LEVELS.map((color) => (
                <span
                  key={color}
                  className="size-2.5 rounded-[2px]"
                  style={{ backgroundColor: color }}
                  aria-hidden="true"
                />
              ))}
              <span>{copy.more}</span>
            </div>
          </div>
        </>
      )}
    </Card>
  )
}
