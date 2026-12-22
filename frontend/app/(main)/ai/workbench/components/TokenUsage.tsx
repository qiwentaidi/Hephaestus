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

function TokenUsagePanel({ label, usage, note }: { label: string; usage?: AIWorkbenchTokenUsage | null; note?: string }) {
  const { t, language } = useI18n()
  const separator = language === 'zh' ? '：' : ': '
  const total = usage?.totalTokens
  return <section data-slot="token-usage-section" className="space-y-1">
    <div className="flex items-baseline justify-between gap-6">
      <span className="font-medium">{label}</span>
      <span className="font-medium tabular-nums text-foreground">{formatCompactTokenTotal(total)}</span>
    </div>
    <div>{t.tokenUsage.input}{separator}{format(usage?.inputTokens, language)}</div>
    <div>{t.tokenUsage.output}{separator}{format(usage?.outputTokens, language)}</div>
    <div>{t.tokenUsage.cacheRead}{separator}{format(usage?.cacheReadTokens, language)}</div>
    <div className="border-t border-border/60 pt-1 font-medium">{t.tokenUsage.total}{separator}{format(total, language)}</div>
    {note ? <div className="max-w-64 border-t border-border/60 pt-1 text-muted-foreground">{note}</div> : null}
  </section>
}

function formatCompactTokenTotal(total: number | undefined) {
  return typeof total === 'number' ? formatTokenMillions(total) : '—'
}

export function TokenUsageButton({ projectUsage, sessionUsage, showProject = projectUsage !== undefined }: { projectUsage?: AIWorkbenchTokenUsage; sessionUsage?: AIWorkbenchTokenUsage; showProject?: boolean }) {
  const { t, language } = useI18n()
  const hasSession = sessionUsage !== undefined
  const projectTotal = projectUsage?.totalTokens
  const sessionTotal = sessionUsage?.totalTokens
  const totalParts = [
    showProject ? formatCompactTokenTotal(projectTotal) : null,
    hasSession ? formatCompactTokenTotal(sessionTotal) : null,
  ].filter((value): value is string => value !== null)
  const ariaParts = [
    showProject ? `${t.tokenUsage.projectTotal}: ${format(projectTotal, language)}` : null,
    hasSession ? `${t.tokenUsage.currentSession}: ${format(sessionTotal, language)}` : null,
  ].filter((value): value is string => value !== null)
  return <Tooltip>
    <TooltipTrigger asChild>
      <button type="button" data-slot="token-usage-button" className="shrink-0 whitespace-nowrap rounded-md px-2 py-1 text-xs tabular-nums text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" aria-label={ariaParts.join(' / ')}>
        Token {totalParts.join(' / ')}
      </button>
    </TooltipTrigger>
    <TooltipContent side="bottom" align="end" className="w-72 space-y-2 p-3 text-xs">
      {showProject ? <TokenUsagePanel label={t.tokenUsage.projectTotal} usage={projectUsage} note={t.tokenUsage.projectRecordedOnly} /> : null}
      {showProject && hasSession ? <div className="border-t border-border/60" /> : null}
      {hasSession ? <TokenUsagePanel label={t.tokenUsage.currentSession} usage={sessionUsage} /> : null}
    </TooltipContent>
  </Tooltip>
}

function formatTokenMillions(value: number) {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1).replace(/\.0$/, '')}M`
  if (value >= 1_000) return `${(value / 1_000).toFixed(1).replace(/\.0$/, '')}K`
  return String(value)
}
