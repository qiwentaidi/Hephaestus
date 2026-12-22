'use client'

import { useI18n } from '@/lib/i18n'
import { cn } from '@/lib/utils'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { AIWorkbenchTokenUsage } from '@/lib/api/ai-workbench'

function format(value: number | undefined, language: string) {
  return typeof value === 'number' ? value.toLocaleString(language === 'zh' ? 'zh-CN' : 'en-US') : '—'
}

export function TokenUsage({ total, compact = false, scope = 'session' }: { total?: number; compact?: boolean; scope?: 'session' | 'turn' }) {
  const { t, language } = useI18n()
  const value = format(total, language)
  const separator = language === 'zh' ? '：' : ': '
  return <span data-slot="session-token-usage" title={t.tokenUsage.recordedOnly} className={cn('block text-xs font-normal tabular-nums text-muted-foreground', compact ? 'mt-0.5 truncate' : 'shrink-0 whitespace-nowrap')}>{compact ? `${value} Tokens` : `${scope === 'turn' ? t.tokenUsage.turnTotal : t.tokenUsage.sessionTotal}${separator}${value}`}</span>
}

function cacheHitRate(usage?: AIWorkbenchTokenUsage) {
  const { inputTokens, cacheReadTokens } = usage ?? {}
  if (!inputTokens || inputTokens < 0 || cacheReadTokens == null || cacheReadTokens < 0 || cacheReadTokens > inputTokens) return null
  return (cacheReadTokens / inputTokens) * 100
}

export function TokenUsageButton({ projectUsage, sessionUsage, showProject = projectUsage !== undefined }: { projectUsage?: AIWorkbenchTokenUsage; sessionUsage?: AIWorkbenchTokenUsage; showProject?: boolean }) {
  const { t, language } = useI18n()
  const labels = t.tokenUsage
  const columns = [
    ...(showProject ? [{ label: labels.projectCumulative, short: labels.projectShort, accessible: labels.projectTotal, usage: projectUsage }] : []),
    ...(sessionUsage ? [{ label: labels.currentSession, short: labels.sessionShort, accessible: labels.currentSession, usage: sessionUsage }] : []),
  ]
  const rows = [
    ['inputTokens', labels.inputShort],
    ['outputTokens', labels.outputShort],
    ['cacheReadTokens', labels.cacheRead],
    ['totalTokens', labels.total],
  ] as const
  const totalParts = columns.map(({ usage }) => formatCompact(usage?.totalTokens, 1))
  const ariaParts = columns.map(({ accessible, usage }) => `${accessible}: ${format(usage?.totalTokens, language)}`)
  return <Tooltip>
    <TooltipTrigger asChild>
      <button type="button" data-slot="token-usage-button" className="shrink-0 whitespace-nowrap rounded-md px-2 py-1 text-xs tabular-nums text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" aria-label={ariaParts.join(' / ')}>
        Token {totalParts.join(' / ')}
      </button>
    </TooltipTrigger>
    <TooltipContent
      side="bottom"
      align="end"
      collisionPadding={8}
      className={cn('max-w-[calc(100vw-1rem)] space-y-3 rounded-xl p-4 text-xs tabular-nums shadow-lg', columns.length === 2 ? 'w-[360px]' : 'w-64')}
    >
      <h3 className="text-sm font-semibold">{labels.usageTitle}</h3>
      <div className="flex divide-x divide-border">
        {columns.map(({ label, usage }) => (
          <section key={label} data-slot="token-usage-section" className="min-w-0 flex-1 space-y-0.5 pl-4 first:pl-0">
            <div className="text-muted-foreground">{label}</div>
            <div className="text-xl font-semibold tracking-tight">{formatCompact(usage?.totalTokens, 2)}</div>
          </section>
        ))}
      </div>
      <table className="w-full border-t text-right">
        <thead className="text-muted-foreground">
          <tr>
            <td />
            {columns.map(({ label }) => <th key={label} scope="col" className="pb-1 pt-2.5 font-medium">{label}</th>)}
          </tr>
        </thead>
        <tbody>
          {rows.map(([key, label]) => (
            <tr key={key} className="last:border-t last:font-semibold last:[&>*]:pt-2">
              <th scope="row" className="py-1 text-left font-normal text-muted-foreground">{label}</th>
              {columns.map(({ label, usage }) => (
                <td key={label} className="break-all py-1 pl-2">{format(usage?.[key], language)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      <div className="space-y-2 border-t pt-3">
        <h4 className="font-medium">{labels.cacheRate}</h4>
        {columns.map(({ short, usage }) => {
          const rate = cacheHitRate(usage)
          return (
            <div key={short} className="flex items-center gap-3">
              <span className="text-muted-foreground">{short}</span>
              <div aria-hidden="true" className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                <div className="h-full rounded-full bg-primary" style={{ width: `${rate ?? 0}%` }} />
              </div>
              <span className="w-12 text-right">{rate === null ? '—' : `${rate.toFixed(1)}%`}</span>
            </div>
          )
        })}
      </div>
    </TooltipContent>
  </Tooltip>
}

function formatCompact(value: number | undefined, precision: number) {
  if (value == null) return '—'
  if (value >= 1_000_000) return `${Number((value / 1_000_000).toFixed(precision))}M`
  if (value >= 1_000) return `${Number((value / 1_000).toFixed(precision))}K`
  return String(value)
}
