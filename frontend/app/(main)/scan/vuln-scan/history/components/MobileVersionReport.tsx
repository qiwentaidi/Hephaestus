'use client'

import { useMemo } from 'react'
import {
  Activity,
  ArrowRight,
  ArrowUpRight,
  Bug,
  Clock3,
  GitCompare,
  Info,
  Minus,
  ShieldCheck,
  Sparkles,
  TrendingDown,
  TrendingUp,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'
import { getStatusBadge } from '@/lib/status-badge'
import { useI18n } from '@/lib/i18n'
import { formatDateTime, formatDuration, formatPercent } from '../format'
import { getStatusLabels } from '../labels'
import {
  getKpiKeys,
  getMetricDelta,
  getMetricKeys,
  getMetricValue,
  getSeverityTotal,
  getFindingsTab,
  getVersionDurationMs,
  isCompletedVersion,
  HISTORY_METRICS,
  SEVERITY_ROWS,
  type HistoryMetricKey,
} from '../metrics'
import type { ScanVersion } from '../types'

interface MobileVersionReportProps {
  isLatest: boolean
  onViewFindings?: () => void
  previousVersion: ScanVersion | null
  scanType?: string
  version: ScanVersion
}

export function MobileVersionReport({
  isLatest,
  onViewFindings,
  previousVersion,
  scanType,
  version,
}: MobileVersionReportProps) {
  const { t, language } = useI18n()
  const statusLabels = getStatusLabels(t)
  const kpiKeys = getKpiKeys(scanType)
  const compareKeys = getMetricKeys(scanType)
  const hiddenKeys = compareKeys.filter((key) => !kpiKeys.includes(key))
  const duration = formatDuration(
    getVersionDurationMs(version),
    t.vulnScan.history.durationFormat,
  )
  const severityTotal = getSeverityTotal(version)
  const vulnTotal = version.vulnCount ?? 0
  const previousVulnTotal = previousVersion?.vulnCount ?? null

  return (
    <div className="flex flex-col gap-3">
      <section className="rounded-xl border border-border bg-card p-4">
        <div className="flex min-w-0 items-center gap-1.5">
          <h2 className="text-[16px] font-semibold tracking-tight">
            {t.vulnScan.history.scanNumber.replace('{n}', String(version.version))}
          </h2>
          {getStatusBadge(version.status, statusLabels)}
          {isLatest ? (
            <Badge
              variant="outline"
              className="border-primary/25 bg-primary/10 px-1.5 py-0 text-[10px] text-primary"
            >
              {t.vulnScan.history.latest}
            </Badge>
          ) : null}
          {duration ? (
            <span className="ml-auto shrink-0 text-[10.5px] text-muted-foreground">
              {duration}
            </span>
          ) : null}
        </div>

        <div className="mt-1 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10.5px] text-muted-foreground">
          <span className="tabular-nums">
            {formatDateTime(version.createdAt, language, 'full')}
          </span>
          <ArrowRight className="h-2.5 w-2.5 text-muted-foreground/50" />
          <span className="tabular-nums">
            {version.completedAt
              ? formatDateTime(version.completedAt, language, 'time')
              : '—'}
          </span>
          {typeof version.resultCount === 'number' ? (
            <>
              <span className="text-muted-foreground/40">·</span>
              <span>
                {t.vulnScan.history.results}{' '}
                {t.vulnScan.history.resultsCount.replace(
                  '{count}',
                  String(version.resultCount),
                )}
              </span>
            </>
          ) : null}
        </div>

        <div className="mt-2 h-[3px] overflow-hidden rounded-full bg-muted">
          <div
            className={cn(
              'h-full rounded-full',
              version.status === 'completed' ? 'bg-emerald-500' : 'bg-amber-500',
            )}
            style={{ width: `${Math.min(100, Math.max(0, version.progress))}%` }}
          />
        </div>

        <div className="mt-3 grid grid-cols-2 gap-2">
          {kpiKeys.map((key, index) => {
            const meta = HISTORY_METRICS[key]
            const Icon = meta.icon
            const value = getMetricValue(version, key)
            const previous = previousVersion ? getMetricValue(previousVersion, key) : null
            const delta = previous === null ? null : getMetricDelta(value, previous)
            return (
              <div
                key={key}
                className={cn(
                  'min-w-0 rounded-lg border border-border/60 bg-muted/30 px-2.5 py-2.5',
                  kpiKeys.length % 2 === 1 && index === kpiKeys.length - 1 && 'col-span-2',
                )}
              >
                <div className="flex items-center gap-1 text-[10.5px] text-muted-foreground">
                  <Icon className="h-3 w-3 text-muted-foreground/60" />
                  <span className="truncate">{t.vulnScan.history.metrics[key]}</span>
                </div>
                <div className="mt-1 flex flex-wrap items-baseline gap-1">
                  <b
                    className={cn(
                      'text-[21px] font-semibold leading-none tracking-tight tabular-nums',
                      meta.isVulnerability && 'text-orange-700 dark:text-orange-300',
                    )}
                  >
                    {value}
                  </b>
                  {delta ? (
                    <MobileDeltaPill
                      delta={delta}
                      isVulnerability={Boolean(meta.isVulnerability)}
                    />
                  ) : null}
                </div>
                <div className="mt-1 text-[9.5px] text-muted-foreground/80">
                  {previous !== null
                    ? t.vulnScan.history.previousValue.replace(
                        '{value}',
                        String(previous),
                      )
                    : t.vulnScan.history.firstScanShort}
                </div>
              </div>
            )
          })}
        </div>

        {hiddenKeys.length > 0 && !previousVersion ? (
          <div className="mt-2 flex flex-wrap items-center gap-x-1.5 border-t border-dashed border-border/70 pt-2 text-[10px] text-muted-foreground">
            <Minus className="h-3 w-3" />
            {hiddenKeys.map((key, index) => (
              <span key={key}>
                {index > 0 ? <span className="mr-1.5 text-muted-foreground/40">·</span> : null}
                {t.vulnScan.history.metrics[key]}{' '}
                <b className="font-semibold text-foreground/80">
                  {getMetricValue(version, key)}
                </b>
              </span>
            ))}
            <span className="ml-1 text-muted-foreground/70">
              {previousVersion && hiddenKeys.every((key) => getMetricValue(previousVersion, key) === getMetricValue(version, key))
                ? t.vulnScan.history.unchanged
                : previousVersion
                  ? null
                  : t.vulnScan.history.firstScanShort}
            </span>
          </div>
        ) : null}
      </section>

      {previousVersion ? (
        <MobileCompare
          compareKeys={compareKeys}
          currentVersion={version}
          previousVersion={previousVersion}
        />
      ) : (
        <section className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-border/80 px-4 py-6 text-center">
          <GitCompare className="h-5 w-5 text-muted-foreground/60" />
          <span className="max-w-[280px] text-[11px] leading-relaxed text-muted-foreground">
            {t.vulnScan.history.firstScanHint}
          </span>
        </section>
      )}

      <MobileSeverity
        findingsTab={getFindingsTab(scanType)}
        onViewFindings={onViewFindings}
        previousVulnTotal={previousVulnTotal}
        severityTotal={severityTotal}
        version={version}
        vulnTotal={vulnTotal}
      />

      {previousVersion ? (
        <MobileSummary
          currentVersion={version}
          metricKeys={compareKeys}
          previousVersion={previousVersion}
        />
      ) : (
        <MobileExecution version={version} />
      )}
    </div>
  )
}

function MobileDeltaPill({
  delta,
  isVulnerability,
}: {
  delta: ReturnType<typeof getMetricDelta>
  isVulnerability: boolean
}) {
  const { t } = useI18n()
  if (delta.direction === 'flat') {
    return (
      <span className="inline-flex h-[16px] items-center rounded bg-muted px-1 text-[9.5px] font-semibold text-muted-foreground">
        {t.vulnScan.history.unchanged}
      </span>
    )
  }
  const percent = formatPercent(delta.percent)
  return (
    <span
      className={cn(
        'inline-flex h-[16px] items-center rounded px-1 text-[9.5px] font-semibold tabular-nums',
        isVulnerability
          ? delta.direction === 'down'
            ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
            : 'bg-red-500/10 text-red-700 dark:text-red-300'
          : 'bg-muted text-muted-foreground',
      )}
    >
      {delta.direction === 'down' ? '↓' : '↑'}{' '}
      {percent ?? Math.abs(delta.count)}
    </span>
  )
}

function MobileCompare({
  compareKeys,
  currentVersion,
  previousVersion,
}: {
  compareKeys: HistoryMetricKey[]
  currentVersion: ScanVersion
  previousVersion: ScanVersion
}) {
  const { t } = useI18n()
  const changed: HistoryMetricKey[] = []
  const unchanged: HistoryMetricKey[] = []
  for (const key of compareKeys) {
    const current = getMetricValue(currentVersion, key)
    const previous = getMetricValue(previousVersion, key)
    if (current === previous) unchanged.push(key)
    else changed.push(key)
  }

  return (
    <section className="rounded-xl border border-border bg-card p-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-[12.5px] font-semibold">
          <Activity className="h-3.5 w-3.5 text-muted-foreground" />
          {t.vulnScan.history.scanChange}
        </div>
        <span className="text-[10px] text-muted-foreground">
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

      {changed.length === 0 ? (
        <p className="py-3 text-[11px] text-muted-foreground">
          {t.vulnScan.history.summaryEmpty}
        </p>
      ) : (
        <div className="mt-1">
          {changed.map((key) => {
            const meta = HISTORY_METRICS[key]
            const previous = getMetricValue(previousVersion, key)
            const current = getMetricValue(currentVersion, key)
            const delta = getMetricDelta(current, previous)
            const max = Math.max(previous, current, 1)
            return (
              <div key={key} className="border-b border-dashed border-border/60 py-2 last:border-0">
                <div className="flex items-center gap-1.5">
                  <span
                    className="h-1.5 w-1.5 rounded-sm"
                    style={{ backgroundColor: meta.color }}
                  />
                  <span className="text-[11.5px] text-foreground/80">
                    {t.vulnScan.history.metrics[key]}
                  </span>
                  <span className="ml-auto flex items-center gap-1 text-[10.5px] tabular-nums text-muted-foreground">
                    <span>{previous}</span>
                    <ArrowRight className="h-2.5 w-2.5 text-muted-foreground/50" />
                    <b className="text-[11.5px] font-semibold text-foreground">{current}</b>
                    <MobileDeltaPill
                      delta={delta}
                      isVulnerability={Boolean(meta.isVulnerability)}
                    />
                  </span>
                </div>
                <div className="relative mt-1.5 h-1 overflow-hidden rounded-full bg-muted">
                  <div
                    className="absolute inset-y-0 left-0 rounded-full bg-muted-foreground/20"
                    style={{ width: `${(previous / max) * 100}%` }}
                  />
                  <div
                    className="absolute inset-y-0 left-0 rounded-full"
                    style={{
                      width: `${(current / max) * 100}%`,
                      backgroundColor: meta.color,
                    }}
                  />
                </div>
              </div>
            )
          })}
        </div>
      )}

      {unchanged.length > 0 ? (
        <div className="mt-2 flex flex-wrap items-center gap-x-1.5 gap-y-1 border-t border-dashed border-border/70 pt-2 text-[10px] text-muted-foreground">
          <Info className="h-3 w-3" />
          {unchanged.map((key, index) => (
            <span key={key}>
              {index > 0 ? <span className="mr-1.5 text-muted-foreground/40">·</span> : null}
              {t.vulnScan.history.metrics[key]}{' '}
              <b className="font-semibold text-foreground/80">
                {getMetricValue(currentVersion, key)}
              </b>
            </span>
          ))}
          <span className="ml-1">{t.vulnScan.history.unchanged}</span>
        </div>
      ) : null}
    </section>
  )
}

function MobileSeverity({
  findingsTab,
  onViewFindings,
  previousVulnTotal,
  severityTotal,
  version,
  vulnTotal,
}: {
  findingsTab: string | null
  onViewFindings?: () => void
  previousVulnTotal: number | null
  severityTotal: number
  version: ScanVersion
  vulnTotal: number
}) {
  const { t } = useI18n()
  const counts = SEVERITY_ROWS.map((row) => ({
    ...row,
    count: version[row.key] || 0,
  }))
  const total = severityTotal > 0 ? severityTotal : 0
  const allLow =
    total > 0 &&
    (version.criticalCount || 0) === 0 &&
    (version.highCount || 0) === 0 &&
    (version.mediumCount || 0) === 0 &&
    (version.infoCount || 0) === 0
  const mediumHigh =
    (version.criticalCount || 0) + (version.highCount || 0) + (version.mediumCount || 0)
  const vulnDelta = previousVulnTotal === null ? 0 : vulnTotal - previousVulnTotal

  return (
    <section className="rounded-xl border border-border bg-card p-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-[12.5px] font-semibold">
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
        <div className="flex flex-col items-center justify-center gap-2 py-5 text-center">
          <span className="grid h-11 w-11 place-items-center rounded-full bg-emerald-500/10 text-emerald-700 dark:text-emerald-300">
            <ShieldCheck className="h-5 w-5" />
          </span>
          <span className="text-[13px] font-semibold">{t.vulnScan.history.noFindings}</span>
          <span className="max-w-[250px] text-[10.5px] leading-relaxed text-muted-foreground">
            {t.vulnScan.history.noFindingsHint}
          </span>
        </div>
      ) : (
        <>
          <div className="mt-2 flex items-end gap-1.5">
            <b className="text-[28px] font-semibold leading-none tracking-tight tabular-nums">
              {total}
            </b>
            <span className="pb-0.5 text-[10.5px] text-muted-foreground">
              {allLow ? t.vulnScan.history.lowVulns : t.vulnScan.history.vulnsUnit}
            </span>
          </div>
          <div className="mt-2 flex h-2 overflow-hidden rounded-full bg-muted">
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
          <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1.5">
            {counts.map((row) => (
              <span
                key={row.key}
                className="inline-flex items-center gap-1 text-[10px] text-muted-foreground"
              >
                <span
                  className="h-1.5 w-1.5 rounded-sm"
                  style={{ backgroundColor: row.color }}
                />
                {t.vulnScan.severity[row.labelKey]}
                <b className="font-semibold text-foreground">{row.count}</b>
              </span>
            ))}
          </div>
          <div className="mt-2 flex items-center justify-between gap-2 border-t border-dashed border-border/70 pt-2 text-[10px] text-muted-foreground">
            <span>
              {mediumHigh === 0
                ? t.vulnScan.history.noMediumHigh
                : t.vulnScan.history.mediumHighCount.replace(
                    '{count}',
                    String(mediumHigh),
                  )}
            </span>
            {findingsTab && vulnTotal > 0 && onViewFindings ? (
              <button
                type="button"
                className="inline-flex shrink-0 items-center gap-0.5 text-[10.5px] font-medium text-primary"
                onClick={onViewFindings}
              >
                {t.vulnScan.history.viewFindings}
                <ArrowUpRight className="h-3 w-3" />
              </button>
            ) : null}
          </div>
        </>
      )}
    </section>
  )
}

function MobileSummary({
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
    const order: HistoryMetricKey[] = [
      'webVulnerability',
      'port',
      'fingerprint',
      'subdomain',
      'jsVulnerability',
      'directory',
      'vulnerability',
    ]
    const available = order.filter((key) => metricKeys.includes(key))
    const changed: HistoryMetricKey[] = []
    const unchanged: HistoryMetricKey[] = []
    for (const key of available) {
      const current = getMetricValue(currentVersion, key)
      const previous = getMetricValue(previousVersion, key)
      if (current === previous) unchanged.push(key)
      else changed.push(key)
    }
    return [...changed, ...unchanged].slice(0, 3).map((key) => {
      const meta = HISTORY_METRICS[key]
      const current = getMetricValue(currentVersion, key)
      const previous = getMetricValue(previousVersion, key)
      const delta = getMetricDelta(current, previous)
      const label = t.vulnScan.history.metrics[key]
      const text =
        delta.direction === 'flat'
          ? t.vulnScan.history.summaryUnchanged
              .replace('{label}', label)
              .replace('{value}', String(current))
          : (delta.direction === 'down'
              ? t.vulnScan.history.summaryDecrease
              : t.vulnScan.history.summaryIncrease
            )
              .replace('{label}', label)
              .replace('{from}', String(previous))
              .replace('{to}', String(current))
              .replace('{count}', String(Math.abs(delta.count)))
      return { key, meta, delta, text }
    })
  }, [currentVersion, metricKeys, previousVersion, t])

  const complete =
    isCompletedVersion(currentVersion) && isCompletedVersion(previousVersion)

  return (
    <section className="rounded-xl border border-border bg-card p-4">
      <div className="flex items-center gap-1.5 text-[12.5px] font-semibold">
        <Sparkles className="h-3.5 w-3.5 text-muted-foreground" />
        {t.vulnScan.history.changeSummary}
      </div>
      <div className="mt-1">
        {items.map((item) => {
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
              <p className="min-w-0 text-[11px] leading-relaxed text-foreground/80">
                {item.text}
              </p>
            </div>
          )
        })}
      </div>
      <div className="mt-1 flex items-center gap-1.5 border-t border-dashed border-border/70 pt-2 text-[9.5px] text-muted-foreground">
        <Info className="h-3 w-3 shrink-0" />
        <span>
          {complete
            ? t.vulnScan.history.compareComplete
            : t.vulnScan.history.compareIncomplete}
        </span>
      </div>
    </section>
  )
}

function MobileExecution({ version }: { version: ScanVersion }) {
  const { t, language } = useI18n()
  const duration = formatDuration(
    getVersionDurationMs(version),
    t.vulnScan.history.durationFormat,
  )
  return (
    <section className="rounded-xl border border-border bg-card p-4">
      <div className="flex items-center gap-1.5 text-[12.5px] font-semibold">
        <Clock3 className="h-3.5 w-3.5 text-muted-foreground" />
        {t.vulnScan.history.executionInfo}
      </div>
      <div className="mt-1">
        <MobileInfoLine
          label={t.vulnScan.history.startedAt}
          value={formatDateTime(version.createdAt, language, 'full')}
        />
        <MobileInfoLine
          label={t.vulnScan.history.completedAt}
          value={
            version.completedAt
              ? formatDateTime(version.completedAt, language, 'full')
              : '—'
          }
        />
        <MobileInfoLine label={t.vulnScan.history.duration} value={duration || '—'} />
        <MobileInfoLine
          label={t.vulnScan.history.resultCountLabel}
          value={version.resultCount != null ? String(version.resultCount) : '—'}
        />
        <MobileInfoLine
          label={t.vulnScan.history.progress}
          value={`${Math.min(100, Math.max(0, version.progress))}%`}
        />
      </div>
      <div className="mt-1 flex items-center gap-1.5 border-t border-dashed border-border/70 pt-2 text-[9.5px] text-muted-foreground">
        <Info className="h-3 w-3 shrink-0" />
        <span>{t.vulnScan.history.firstVersionFooter}</span>
      </div>
    </section>
  )
}

function MobileInfoLine({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3 border-b border-dashed border-border/60 py-2 text-[11px] last:border-0">
      <span className="text-muted-foreground">{label}</span>
      <span className="min-w-0 truncate text-right font-medium text-foreground/90">
        {value}
      </span>
    </div>
  )
}

