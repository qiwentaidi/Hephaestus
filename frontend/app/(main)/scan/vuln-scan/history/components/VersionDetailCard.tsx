'use client'

import { useMemo } from 'react'
import {
  Activity,
  ArrowRight,
  ArrowUpRight,
  CircleCheck,
  Clock3,
  Eye,
  GitCompare,
  Info,
  Layers,
  Minus,
  Bug,
  ShieldCheck,
  Sparkles,
  TrendingDown,
  TrendingUp,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { getStatusBadge } from '@/lib/status-badge'
import { useI18n } from '@/lib/i18n'
import { formatDateTime, formatDuration, formatPercent } from '../format'
import { getStatusLabels } from '../labels'
import {
  getFindingsTab,
  getKpiKeys,
  getMetricDelta,
  getMetricKeys,
  getMetricValue,
  getSeverityTotal,
  getVersionDurationMs,
  isCompletedVersion,
  HISTORY_METRICS,
  SEVERITY_ROWS,
  type HistoryMetricKey,
} from '../metrics'
import type { ScanVersion } from '../types'

interface VersionDetailCardProps {
  isLatest: boolean
  onViewDetail: () => void
  onViewFindings?: () => void
  previousVersion: ScanVersion | null
  scanType?: string
  version: ScanVersion
}

export function VersionDetailCard({
  isLatest,
  onViewDetail,
  onViewFindings,
  previousVersion,
  scanType,
  version,
}: VersionDetailCardProps) {
  const { t, language } = useI18n()
  const statusLabels = getStatusLabels(t)
  const kpiKeys = getKpiKeys(scanType)
  const compareKeys = getMetricKeys(scanType)
  const duration = formatDuration(
    getVersionDurationMs(version),
    t.vulnScan.history.durationFormat,
  )
  const severityTotal = getSeverityTotal(version)
  const vulnTotal = version.vulnCount ?? 0
  const findingsTab = getFindingsTab(scanType)
  const previousVulnTotal = previousVersion?.vulnCount ?? null

  return (
    <Card className="flex min-h-0 min-w-0 flex-col gap-0 overflow-hidden p-0">
      <div className="flex flex-col gap-3 border-b border-border/70 px-5 py-4 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-semibold tracking-tight">
              {t.vulnScan.history.scanNumber.replace('{n}', String(version.version))}
            </h2>
            {getStatusBadge(version.status, statusLabels)}
            {isLatest ? (
              <Badge
                variant="outline"
                className="border-primary/25 bg-primary/10 px-1.5 py-0 text-[10px] text-primary"
              >
                {t.vulnScan.history.latestVersion}
              </Badge>
            ) : null}
          </div>
          <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <span className="inline-flex items-center gap-1.5">
              <Clock3 className="h-3 w-3" />
              <span className="tabular-nums">
                {formatDateTime(version.createdAt, language, 'full')}
              </span>
              <ArrowRight className="h-3 w-3 text-muted-foreground/50" />
              <span className="tabular-nums">
                {version.completedAt
                  ? formatDateTime(version.completedAt, language, 'clock')
                  : '—'}
              </span>
            </span>
            {duration ? (
              <span className="inline-flex items-center gap-1.5">
                <Clock3 className="h-3 w-3" />
                {t.vulnScan.history.duration} {duration}
              </span>
            ) : null}
            {typeof version.resultCount === 'number' ? (
              <span className="inline-flex items-center gap-1.5">
                <Layers className="h-3 w-3" />
                {t.vulnScan.history.results}{' '}
                {t.vulnScan.history.resultsCount.replace('{count}', String(version.resultCount))}
              </span>
            ) : null}
            <span className="inline-flex items-center gap-1.5">
              <CircleCheck className="h-3 w-3" />
              {t.vulnScan.history.progress} {Math.min(100, Math.max(0, version.progress))}%
            </span>
          </div>
        </div>
        <Button size="sm" className="shrink-0 self-start" onClick={onViewDetail}>
          <Eye className="h-4 w-4" />
          {t.vulnScan.history.viewDetail}
        </Button>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-5">
        <div
          className={cn(
            'grid gap-2 xl:grid-cols-[repeat(auto-fit,minmax(150px,1fr))] xl:gap-px xl:overflow-hidden xl:rounded-lg xl:border xl:border-border/70 xl:bg-border',
            kpiKeys.length === 1
              ? 'grid-cols-1 sm:grid-cols-2'
              : 'grid-cols-2 sm:grid-cols-3',
            kpiKeys.length === 1 && 'xl:max-w-[240px]',
          )}
        >
          {kpiKeys.map((key) => {
            const meta = HISTORY_METRICS[key]
            const Icon = meta.icon
            const value = getMetricValue(version, key)
            const previousValue = previousVersion ? getMetricValue(previousVersion, key) : null
            const delta =
              previousValue === null ? null : getMetricDelta(value, previousValue)
            return (
              <div
                key={key}
                className="min-w-0 rounded-lg border border-border/70 bg-card px-4 py-3 xl:rounded-none xl:border-0"
              >
                <div className="flex items-center gap-1.5 text-[11.5px] text-muted-foreground">
                  <Icon className="h-3.5 w-3.5 text-muted-foreground/70" />
                  <span className="truncate">{t.vulnScan.history.metrics[key]}</span>
                </div>
                <div className="mt-1.5 flex flex-wrap items-baseline gap-1.5">
                  <span
                    className={cn(
                      'text-[25px] font-semibold leading-none tracking-tight tabular-nums',
                      meta.isVulnerability && 'text-orange-700 dark:text-orange-300',
                    )}
                  >
                    {value}
                  </span>
                  {delta ? (
                    <DeltaPill
                      delta={delta}
                      isVulnerability={Boolean(meta.isVulnerability)}
                    />
                  ) : null}
                </div>
                <div className="mt-1 text-[10.5px] text-muted-foreground/80">
                  {previousValue !== null
                    ? t.vulnScan.history.previousValue.replace(
                        '{value}',
                        String(previousValue),
                      )
                    : t.vulnScan.history.firstScanShort}
                </div>
              </div>
            )
          })}
        </div>

        {previousVersion ? (
          <ComparePanel
            compareKeys={compareKeys}
            currentVersion={version}
            previousVersion={previousVersion}
          />
        ) : (
          <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-border/80 px-4 py-8 text-center">
            <GitCompare className="h-5 w-5 text-muted-foreground/60" />
            <span className="max-w-[420px] text-xs leading-relaxed text-muted-foreground">
              {t.vulnScan.history.firstScanHint}
            </span>
          </div>
        )}

        <div
          className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:min-h-[252px]"
        >
          <SeverityPanel
            findingsTab={findingsTab}
            onViewFindings={onViewFindings}
            previousVulnTotal={previousVulnTotal}
            previousVersion={previousVersion}
            severityTotal={severityTotal}
            version={version}
            vulnTotal={vulnTotal}
          />

          {previousVersion ? (
            <ChangeSummaryPanel
              currentVersion={version}
              metricKeys={compareKeys}
              previousVersion={previousVersion}
            />
          ) : (
            <ExecutionInfoPanel version={version} />
          )}
        </div>
      </div>
    </Card>
  )
}

function DeltaPill({
  delta,
  isVulnerability,
}: {
  delta: ReturnType<typeof getMetricDelta>
  isVulnerability: boolean
}) {
  const { t } = useI18n()
  if (delta.direction === 'flat') {
    return (
      <span className="inline-flex h-[18px] items-center rounded bg-muted px-1.5 text-[10px] font-semibold text-muted-foreground">
        {t.vulnScan.history.unchanged}
      </span>
    )
  }
  const percent = formatPercent(delta.percent)
  const text =
    percent ?? `${delta.direction === 'up' ? '+' : '-'}${Math.abs(delta.count)}`
  return (
    <span
      className={cn(
        'inline-flex h-[18px] items-center gap-0.5 rounded px-1.5 text-[10px] font-semibold tabular-nums',
        isVulnerability
          ? delta.direction === 'down'
            ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
            : 'bg-red-500/10 text-red-700 dark:text-red-300'
          : 'bg-muted text-muted-foreground',
      )}
    >
      {delta.direction === 'down' ? '↓' : '↑'} {text}
    </span>
  )
}

function ComparePanel({
  compareKeys,
  currentVersion,
  previousVersion,
}: {
  compareKeys: HistoryMetricKey[]
  currentVersion: ScanVersion
  previousVersion: ScanVersion
}) {
  const { t } = useI18n()
  return (
    <div className="rounded-lg border border-border/70 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Activity className="h-3.5 w-3.5 text-muted-foreground" />
          <span className="text-xs font-semibold">{t.vulnScan.history.scanChange}</span>
          <span className="text-[11px] text-muted-foreground">
            {t.vulnScan.history.scanNumber.replace(
              '{n}',
              String(previousVersion.version),
            )}{' '}
            →{' '}
            {t.vulnScan.history.scanNumber.replace(
              '{n}',
              String(currentVersion.version),
            )}
          </span>
        </div>
        <div className="flex items-center gap-3 text-[10.5px] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="h-1 w-2.5 rounded-sm bg-muted-foreground/30" />
            {t.vulnScan.history.previous}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span
              className="h-1 w-2.5 rounded-sm"
              style={{
                background:
                  'linear-gradient(90deg, #3e63dd 0%, #2f9e63 35%, #0d9488 65%, #d9730d 100%)',
              }}
            />
            {t.vulnScan.history.current}
          </span>
        </div>
      </div>

      <div className="mt-4 space-y-3">
        {compareKeys.map((key) => {
          const meta = HISTORY_METRICS[key]
          const previous = getMetricValue(previousVersion, key)
          const current = getMetricValue(currentVersion, key)
          const delta = getMetricDelta(current, previous)
          const max = Math.max(previous, current, 1)
          return (
            <div
              key={key}
              className="grid min-h-[30px] grid-cols-[74px_minmax(0,1fr)] items-center gap-x-3 gap-y-1 sm:grid-cols-[128px_minmax(0,1fr)_168px]"
            >
              <div className="flex min-w-0 items-center gap-1.5 text-xs text-foreground/80">
                <span
                  className="h-[7px] w-[7px] shrink-0 rounded-sm"
                  style={{ backgroundColor: meta.color }}
                />
                <span className="truncate">{t.vulnScan.history.metrics[key]}</span>
              </div>
              <div className="relative h-[10px] min-w-0">
                <div className="absolute inset-x-0 top-0 h-[4px] overflow-hidden rounded-full bg-muted">
                  <div
                    className="h-full rounded-full bg-muted-foreground/25"
                    style={{ width: `${(previous / max) * 100}%` }}
                  />
                </div>
                <div className="absolute inset-x-0 bottom-0 h-[4px] overflow-hidden rounded-full bg-muted">
                  <div
                    className="h-full rounded-full"
                    style={{
                      width: `${(current / max) * 100}%`,
                      backgroundColor: meta.color,
                    }}
                  />
                </div>
              </div>
              <div className="col-span-2 flex items-center justify-end gap-1.5 text-[11px] tabular-nums sm:col-auto">
                {delta.direction === 'flat' ? (
                  <span className="font-semibold text-foreground">{current}</span>
                ) : (
                  <>
                    <span className="text-muted-foreground">{previous}</span>
                    <ArrowRight className="h-3 w-3 text-muted-foreground/50" />
                    <span className="font-semibold text-foreground">{current}</span>
                  </>
                )}
                <DeltaPill delta={delta} isVulnerability={Boolean(meta.isVulnerability)} />
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

function SeverityPanel({
  findingsTab,
  onViewFindings,
  previousVulnTotal,
  previousVersion,
  severityTotal,
  version,
  vulnTotal,
}: {
  findingsTab: string | null
  onViewFindings?: () => void
  previousVulnTotal: number | null
  previousVersion: ScanVersion | null
  severityTotal: number
  version: ScanVersion
  vulnTotal: number
}) {
  const { t } = useI18n()
  const counts = SEVERITY_ROWS.map((row) => ({
    ...row,
    count: version[row.key] || 0,
  }))
  const previousCounts = previousVersion
    ? SEVERITY_ROWS.map((row) => ({
        ...row,
        count: previousVersion[row.key] || 0,
      }))
    : []
  const total = severityTotal > 0 ? severityTotal : 0
  const previousTotal = previousVersion ? getSeverityTotal(previousVersion) : 0
  const maxTotal = Math.max(total, previousTotal, 1)
  const allLow =
    total > 0 &&
    (version.criticalCount || 0) === 0 &&
    (version.highCount || 0) === 0 &&
    (version.mediumCount || 0) === 0 &&
    (version.infoCount || 0) === 0
  const mediumHigh =
    (version.criticalCount || 0) + (version.highCount || 0) + (version.mediumCount || 0)
  const vulnDelta = previousVulnTotal === null ? 0 : vulnTotal - previousVulnTotal

  let gradient = 'var(--muted)'
  if (total > 0) {
    let cursor = 0
    const stops: string[] = []
    for (const row of counts) {
      if (row.count <= 0) continue
      const start = cursor
      cursor += (row.count / total) * 360
      stops.push(`${row.color} ${start}deg ${cursor}deg`)
    }
    if (stops.length > 0) {
      gradient = `conic-gradient(${stops.join(', ')})`
    }
  }

  return (
    <div className="flex min-h-0 flex-col rounded-lg border border-border/70 p-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs font-semibold">
          <Bug className="h-3.5 w-3.5 text-muted-foreground" />
          {t.vulnScan.history.severityDistribution}
        </div>
        {previousVulnTotal !== null && vulnDelta !== 0 ? (
          <span
            className={cn(
              'inline-flex h-[18px] items-center rounded px-1.5 text-[10px] font-semibold tabular-nums',
              vulnDelta < 0
                ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                : 'bg-red-500/10 text-red-700 dark:text-red-300',
            )}
          >
            {t.vulnScan.history.vsPrevious.replace(
              '{delta}',
              `${vulnDelta > 0 ? '+' : ''}${vulnDelta}`,
            )}
          </span>
        ) : null}
      </div>

      {total === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 py-4 text-center">
          <span className="grid h-12 w-12 place-items-center rounded-full bg-emerald-500/10 text-emerald-700 dark:text-emerald-300">
            <ShieldCheck className="h-6 w-6" />
          </span>
          <span className="text-sm font-semibold">{t.vulnScan.history.noFindings}</span>
          <span className="max-w-[240px] text-[11px] leading-relaxed text-muted-foreground">
            {t.vulnScan.history.noFindingsHint}
          </span>
        </div>
      ) : (
        <>
          <div className="mt-3 flex items-center gap-5">
            <div
              className="relative h-[96px] w-[96px] shrink-0 rounded-full"
              style={{ background: gradient }}
            >
              <div className="absolute inset-[12px] flex flex-col items-center justify-center rounded-full bg-card">
                <span className="text-[24px] font-semibold leading-none tracking-tight tabular-nums">
                  {total}
                </span>
                <span
                  className={cn(
                    'mt-1 text-[10px]',
                    allLow ? 'text-blue-700 dark:text-blue-300' : 'text-muted-foreground',
                  )}
                >
                  {allLow
                    ? t.vulnScan.history.lowVulns
                    : t.vulnScan.history.vulnsUnit}
                </span>
              </div>
            </div>
            <div className="flex min-w-0 flex-1 flex-col gap-1.5">
              {counts.map((row) => (
                <div
                  key={row.key}
                  className="flex items-center gap-2 text-[11px] text-muted-foreground"
                >
                  <span
                    className="h-[7px] w-[7px] shrink-0 rounded-sm"
                    style={{ backgroundColor: row.color }}
                  />
                  <span className="truncate">{t.vulnScan.severity[row.labelKey]}</span>
                  <span className="ml-auto font-semibold tabular-nums text-foreground">
                    {row.count}
                  </span>
                </div>
              ))}
            </div>
          </div>

          <div className="mt-3 space-y-1.5">
            <SeverityVolumeRow
              counts={counts}
              label={t.vulnScan.history.current}
              maxTotal={maxTotal}
              total={total}
            />
            {previousVersion ? (
              <SeverityVolumeRow
                counts={previousCounts}
                label={t.vulnScan.history.previous}
                maxTotal={maxTotal}
                total={previousTotal}
              />
            ) : null}
          </div>
        </>
      )}

      {total > 0 ? (
        <div className="mt-auto flex items-center justify-between gap-2 border-t border-dashed border-border/70 pt-3 text-[10.5px] text-muted-foreground">
          <span className="truncate">
            {mediumHigh === 0
              ? t.vulnScan.history.noMediumHigh
              : t.vulnScan.history.mediumHighCount.replace(
                  '{count}',
                  String(mediumHigh),
                )}
          </span>
          {findingsTab && vulnTotal > 0 && onViewFindings ? (
            <Button
              variant="link"
              size="sm"
              className="h-auto shrink-0 p-0 text-[11px]"
              onClick={onViewFindings}
            >
              {t.vulnScan.history.viewFindings}
              <ArrowUpRight className="h-3 w-3" />
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

function SeverityVolumeRow({
  counts,
  label,
  maxTotal,
  total,
}: {
  counts: { key: string; count: number; color: string }[]
  label: string
  maxTotal: number
  total: number
}) {
  return (
    <div className="flex items-center gap-2">
      <span className="w-12 shrink-0 text-[10px] text-muted-foreground">{label}</span>
      <div className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
        {total > 0 ? (
          <div
            className="flex h-full overflow-hidden rounded-full"
            style={{ width: `${(total / maxTotal) * 100}%` }}
          >
            {counts
              .filter((row) => row.count > 0)
              .map((row) => (
                <span
                  key={row.key}
                  className="block h-full"
                  style={{
                    width: `${(row.count / total) * 100}%`,
                    backgroundColor: row.color,
                  }}
                />
              ))}
          </div>
        ) : null}
      </div>
      <span className="w-6 text-right text-[10px] tabular-nums text-muted-foreground">
        {total}
      </span>
    </div>
  )
}

function ExecutionInfoPanel({ version }: { version: ScanVersion }) {
  const { t, language } = useI18n()
  const duration = formatDuration(
    getVersionDurationMs(version),
    t.vulnScan.history.durationFormat,
  )
  return (
    <div className="flex min-h-0 flex-col rounded-lg border border-border/70 p-4">
      <div className="flex items-center gap-2 text-xs font-semibold">
        <Clock3 className="h-3.5 w-3.5 text-muted-foreground" />
        {t.vulnScan.history.executionInfo}
      </div>
      <div className="mt-2 flex flex-1 flex-col divide-y divide-dashed divide-border/60">
        <InfoLine
          label={t.vulnScan.history.startedAt}
          value={formatDateTime(version.createdAt, language, 'full')}
        />
        <InfoLine
          label={t.vulnScan.history.completedAt}
          value={
            version.completedAt
              ? formatDateTime(version.completedAt, language, 'full')
              : '—'
          }
        />
        <InfoLine label={t.vulnScan.history.duration} value={duration || '—'} />
        <InfoLine
          label={t.vulnScan.history.resultCountLabel}
          value={version.resultCount != null ? String(version.resultCount) : '—'}
        />
        <InfoLine
          label={t.vulnScan.history.progress}
          value={`${Math.min(100, Math.max(0, version.progress))}%`}
        />
      </div>
      <div className="mt-auto flex items-center gap-1.5 border-t border-dashed border-border/70 pt-3 text-[10.5px] text-muted-foreground">
        <Info className="h-3 w-3 shrink-0" />
        <span className="truncate">{t.vulnScan.history.firstVersionFooter}</span>
      </div>
    </div>
  )
}

function InfoLine({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3 py-2 text-[11.5px]">
      <span className="text-muted-foreground">{label}</span>
      <span className="min-w-0 truncate text-right font-medium text-foreground/90">
        {value}
      </span>
    </div>
  )
}

function ChangeSummaryPanel({
  currentVersion,
  metricKeys,
  previousVersion,
}: {
  currentVersion: ScanVersion
  metricKeys: HistoryMetricKey[]
  previousVersion: ScanVersion
}) {
  const { t } = useI18n()
  const items = useMemo(() => {
    const summaryOrder: HistoryMetricKey[] = [
      'webVulnerability',
      'port',
      'fingerprint',
      'subdomain',
      'jsVulnerability',
      'directory',
      'vulnerability',
    ]
    const available = summaryOrder.filter((key) => metricKeys.includes(key))
    const changed: HistoryMetricKey[] = []
    const unchanged: HistoryMetricKey[] = []
    for (const key of available) {
      const current = getMetricValue(currentVersion, key)
      const previous = getMetricValue(previousVersion, key)
      if (current === previous) unchanged.push(key)
      else changed.push(key)
    }
    const selected = [...changed, ...unchanged].slice(0, 4)
    return selected.map((key) => {
      const meta = HISTORY_METRICS[key]
      const current = getMetricValue(currentVersion, key)
      const previous = getMetricValue(previousVersion, key)
      const delta = getMetricDelta(current, previous)
      const label = t.vulnScan.history.metrics[key]
      let text = ''
      if (delta.direction === 'flat') {
        text = t.vulnScan.history.summaryUnchanged
          .replace('{label}', label)
          .replace('{value}', String(current))
      } else {
        const template =
          delta.direction === 'down'
            ? t.vulnScan.history.summaryDecrease
            : t.vulnScan.history.summaryIncrease
        text = template
          .replace('{label}', label)
          .replace('{from}', String(previous))
          .replace('{to}', String(current))
          .replace('{count}', String(Math.abs(delta.count)))
      }
      return { key, meta, delta, text }
    })
  }, [currentVersion, metricKeys, previousVersion, t])

  const complete =
    isCompletedVersion(currentVersion) && isCompletedVersion(previousVersion)

  return (
    <div className="flex min-h-0 flex-col rounded-lg border border-border/70 p-4">
      <div className="flex items-center gap-2 text-xs font-semibold">
        <Sparkles className="h-3.5 w-3.5 text-muted-foreground" />
        {t.vulnScan.history.changeSummary}
      </div>
      <div className="mt-1 flex-1 divide-y divide-dashed divide-border/60">
        {items.length === 0 ? (
          <p className="py-4 text-[11px] leading-relaxed text-muted-foreground">
            {t.vulnScan.history.summaryEmpty}
          </p>
        ) : (
          items.map((item) => {
            const Icon =
              item.delta.direction === 'down'
                ? TrendingDown
                : item.delta.direction === 'up'
                  ? TrendingUp
                  : Minus
            const semantic = Boolean(item.meta.isVulnerability)
            return (
              <div key={item.key} className="flex items-start gap-2 py-2">
                <span
                  className={cn(
                    'mt-0.5 grid h-6 w-6 shrink-0 place-items-center rounded-md',
                    semantic && item.delta.direction === 'down'
                      ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                      : semantic && item.delta.direction === 'up'
                        ? 'bg-red-500/10 text-red-700 dark:text-red-300'
                        : 'bg-muted text-muted-foreground',
                  )}
                >
                  <Icon className="h-3 w-3" />
                </span>
                <p className="min-w-0 text-[11.5px] leading-relaxed text-foreground/80">
                  {item.text}
                </p>
              </div>
            )
          })
        )}
      </div>
      <div className="mt-auto flex items-center gap-1.5 border-t border-dashed border-border/70 pt-3 text-[10.5px] text-muted-foreground">
        <Info className="h-3 w-3 shrink-0" />
        <span className="truncate">
          {complete
            ? t.vulnScan.history.compareComplete
            : t.vulnScan.history.compareIncomplete}
        </span>
      </div>
    </div>
  )
}
