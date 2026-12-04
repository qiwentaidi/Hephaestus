'use client'

import { useMemo, type ReactNode } from 'react'
import { copyToClipboard } from '@/lib/clipboard'
import toast from '@/lib/toast'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { CalendarClock, Clock3, Copy, Hash, Info, Layers, ListChecks, Play } from 'lucide-react'
import { getStatusBadge } from '@/lib/status-badge'
import { useI18n } from '@/lib/i18n'
import type { WebScanTask } from '../../types'
import { formatDateTime, formatDuration } from '../format'
import { getStatusLabels, getScanTypeLabel, getTriggerLabel } from '../labels'
import {
  getListMetricKeys,
  getMetricKeys,
  getMetricValue,
  getVersionDurationMs,
  getVersionProgressTone,
} from '../metrics'
import type { ScanVersion } from '../types'

interface VersionListCardProps {
  activeVersion: number | null
  currentTask: WebScanTask | null
  latestVersion: number | null
  onSelect: (version: number) => void
  scanType?: string
  taskId: string
  versions: ScanVersion[]
}

interface ActivityEvent {
  at: string
  kind: 'start' | 'complete'
  status: string
  version: number
}

export function VersionListCard({
  activeVersion,
  currentTask,
  latestVersion,
  onSelect,
  scanType,
  taskId,
  versions,
}: VersionListCardProps) {
  const { t, language } = useI18n()
  const statusLabels = getStatusLabels(t)
  const typeLabel = getScanTypeLabel(t, currentTask?.scanType || scanType)
  const listMetricKeys = getListMetricKeys(scanType)
  const moduleKeys = getMetricKeys(scanType)

  const sortedVersions = useMemo(
    () => [...versions].sort((a, b) => a.version - b.version),
    [versions],
  )
  const taskCreatedAt = sortedVersions[0]?.createdAt || currentTask?.createdAt
  const handleCopyTaskId = async () => {
    const copied = await copyToClipboard(taskId)
    if (copied) toast.success(t.vulnScan.history.taskIdCopied)
  }

  const incompleteVersion = sortedVersions.find(
    (version) => version.status !== 'completed' || version.progress < 100,
  )

  const activity = useMemo<ActivityEvent[]>(() => {
    const events: ActivityEvent[] = []
    for (const version of sortedVersions) {
      if (version.createdAt) {
        events.push({
          at: version.createdAt,
          kind: 'start',
          status: version.status,
          version: version.version,
        })
      }
      if (version.completedAt) {
        events.push({
          at: version.completedAt,
          kind: 'complete',
          status: version.status,
          version: version.version,
        })
      }
    }
    return events
      .sort((a, b) => new Date(b.at).getTime() - new Date(a.at).getTime())
      .slice(0, 4)
  }, [sortedVersions])

  return (
    <Card className="flex min-h-0 flex-col gap-0 overflow-hidden p-0">
      <div className="flex items-center justify-between gap-2 border-b border-border/70 px-4 py-3">
        <div className="flex items-center gap-2">
          <span className="text-sm font-semibold">{t.vulnScan.history.versions}</span>
          <span className="inline-flex h-[18px] min-w-[18px] items-center justify-center rounded bg-muted px-1.5 text-[11px] font-medium text-muted-foreground">
            {versions.length}
          </span>
        </div>
        <span className="text-[11px] text-muted-foreground">{t.vulnScan.history.newestFirst}</span>
      </div>

      <div className="flex gap-2 overflow-x-auto p-3 xl:max-h-[336px] xl:flex-col xl:gap-1.5 xl:overflow-y-auto xl:pr-2">
        {sortedVersions.length === 0 ? (
          <div className="px-2 py-6 text-center text-xs text-muted-foreground">
            {t.vulnScan.history.noHistory}
          </div>
        ) : (
          sortedVersions
            .slice()
            .reverse()
            .map((version) => {
              const active = version.version === activeVersion
              const duration = formatDuration(
                getVersionDurationMs(version),
                t.vulnScan.history.durationFormat,
              )
              const progress = Math.min(100, Math.max(0, version.progress || 0))
              return (
                <button
                  key={version.version}
                  type="button"
                  aria-pressed={active}
                  onClick={() => onSelect(version.version)}
                  className={cn(
                    'relative w-[240px] shrink-0 overflow-hidden rounded-lg border p-3 text-left transition-colors xl:w-auto xl:shrink',
                    active
                      ? 'border-primary/30 bg-primary/[0.045]'
                      : 'border-transparent hover:border-border/60 hover:bg-muted/45',
                  )}
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="truncate text-[13px] font-semibold">
                      {t.vulnScan.history.scanNumber.replace('{n}', String(version.version))}
                    </span>
                    {version.version === latestVersion ? (
                      <Badge
                        variant="outline"
                        className="shrink-0 border-primary/25 bg-primary/10 px-1.5 py-0 text-[10px] text-primary"
                      >
                        {t.vulnScan.history.latest}
                      </Badge>
                    ) : null}
                    <span className="ml-auto shrink-0">
                      {getStatusBadge(version.status, statusLabels)}
                    </span>
                  </div>

                  <div className="mt-1.5 flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[11px] text-muted-foreground">
                    <Clock3 className="h-3 w-3 shrink-0" />
                    <span className="tabular-nums">
                      {formatDateTime(version.createdAt, language, 'short')}
                    </span>
                    {version.completedAt ? (
                      <>
                        <span className="text-muted-foreground/50">→</span>
                        <span className="tabular-nums">
                          {formatDateTime(version.completedAt, language, 'time')}
                        </span>
                      </>
                    ) : null}
                    {duration ? (
                      <>
                        <span className="text-muted-foreground/40">·</span>
                        <span>{duration}</span>
                      </>
                    ) : null}
                  </div>

                  <div className="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
                    {listMetricKeys.map((key, index) => (
                      <span key={key} className="inline-flex items-center gap-1">
                        {index > 0 ? (
                          <span className="mr-1 h-0.5 w-0.5 rounded-full bg-border" />
                        ) : null}
                        <span>{t.vulnScan.history.metrics[key]}</span>
                        <b className="font-semibold tabular-nums text-foreground/90">
                          {getMetricValue(version, key)}
                        </b>
                      </span>
                    ))}
                  </div>

                  <div className="mt-2 flex items-center gap-2">
                    <div className="h-1 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
                      <div
                        className={cn('h-full rounded-full', getVersionProgressTone(version))}
                        style={{ width: `${progress}%` }}
                      />
                    </div>
                    <span className="w-8 text-right text-[10px] tabular-nums text-muted-foreground">
                      {progress}%
                    </span>
                  </div>

                </button>
              )
            })
        )}
      </div>

      <div className="hidden flex-1 flex-col xl:flex">
        <div className="border-t border-border/60 px-4 py-3">
          <div className="mb-1.5 text-xs font-semibold">{t.vulnScan.history.taskInfo}</div>
          <div className="space-y-1">
            <InfoRow
              icon={<Layers className="h-3.5 w-3.5" />}
              label={t.vulnScan.history.taskType}
              value={typeLabel}
            />
            {currentTask ? (
              <>
                <InfoRow
                  icon={<Play className="h-3.5 w-3.5" />}
                  label={t.vulnScan.history.trigger}
                  value={getTriggerLabel(t, currentTask)}
                />
                <InfoRow
                  icon={<CalendarClock className="h-3.5 w-3.5" />}
                  label={t.vulnScan.history.schedule}
                  value={
                    currentTask.scheduleEnabled
                      ? t.vulnScan.history.scheduleEnabled
                      : t.vulnScan.history.scheduleDisabled
                  }
                />
                <InfoRow
                  icon={<Clock3 className="h-3.5 w-3.5" />}
                  label={t.vulnScan.history.createdAtLabel}
                  value={formatDateTime(taskCreatedAt, language, 'full')}
                />
                <InfoRow
                  icon={<Hash className="h-3.5 w-3.5" />}
                  label={t.vulnScan.history.taskIdLabel}
                  value={
                    <button
                      type="button"
                      onClick={handleCopyTaskId}
                      aria-label={t.vulnScan.history.copyTaskId}
                      className="inline-flex max-w-[150px] items-center gap-1 rounded font-mono text-[10.5px] font-normal text-muted-foreground transition-colors hover:text-foreground"
                    >
                      <span className="truncate">{taskId}</span>
                      <Copy className="h-3 w-3 shrink-0" />
                    </button>
                  }
                />
              </>
            ) : null}
          </div>
        </div>

        <div className="border-t border-border/60 px-4 py-3">
          <div className="mb-2 flex items-center gap-1.5 text-xs font-semibold">
            <ListChecks className="h-3.5 w-3.5 text-muted-foreground" />
            {t.vulnScan.history.modules}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {moduleKeys.map((key) => (
              <span
                key={key}
                className="inline-flex items-center rounded border border-border/60 bg-muted/50 px-1.5 py-0.5 text-[10.5px] text-muted-foreground"
              >
                {t.vulnScan.history.metrics[key]}
              </span>
            ))}
          </div>
        </div>

        {versions.length === 1 ? (
          <div className="border-t border-border/60 px-4 py-3">
            <div className="flex gap-2 rounded-md border border-border/60 bg-muted/40 p-2.5 text-[10.5px] leading-relaxed text-muted-foreground">
              <Info className="mt-0.5 h-3 w-3 shrink-0" />
              <span>{t.vulnScan.history.firstScanLeftNote}</span>
            </div>
          </div>
        ) : null}

        {incompleteVersion ? (
          <div className="border-t border-border/60 px-4 py-3">
            <div className="flex gap-2 rounded-md border border-border/60 bg-muted/40 p-2.5 text-[10.5px] leading-relaxed text-muted-foreground">
              <Info className="mt-0.5 h-3 w-3 shrink-0" />
              <span>
                {t.vulnScan.history.incompleteVersionNote
                  .replace('{n}', String(incompleteVersion.version))
                  .replace('{progress}', String(incompleteVersion.progress))}
              </span>
            </div>
          </div>
        ) : null}

        <div className="mt-auto border-t border-border/60 px-4 py-3">
          <div className="mb-1 text-xs font-semibold">{t.vulnScan.history.activity}</div>
          <div className="space-y-0.5">
            {activity.map((event) => (
              <div
                key={`${event.version}-${event.kind}-${event.at}`}
                className="flex items-center gap-2 py-1 text-[11px]"
              >
                <span
                  className={cn(
                    'h-[6px] w-[6px] shrink-0 rounded-full',
                    event.kind === 'complete'
                      ? event.status === 'failed'
                        ? 'bg-tone-red'
                        : event.status === 'cancelled'
                          ? 'bg-muted-foreground/40'
                          : 'bg-tone-green'
                      : event.status === 'cancelled'
                        ? 'bg-muted-foreground/40'
                        : 'bg-primary',
                  )}
                />
                <span className="min-w-0 truncate text-muted-foreground">
                  {(event.kind === 'complete'
                    ? event.status === 'failed'
                      ? t.vulnScan.history.activityFailed
                      : event.status === 'cancelled'
                        ? t.vulnScan.history.activityCancelled
                        : t.vulnScan.history.activityCompleted
                    : t.vulnScan.history.activityStarted
                  ).replace('{n}', String(event.version))}
                </span>
                <span className="ml-auto shrink-0 tabular-nums text-[10px] text-muted-foreground/80">
                  {formatDateTime(event.at, language, 'short')}
                </span>
              </div>
            ))}
          </div>
        </div>
      </div>
    </Card>
  )
}

function InfoRow({
  icon,
  label,
  value,
}: {
  icon: ReactNode
  label: string
  value: ReactNode
}) {
  return (
    <div className="flex items-center justify-between gap-3 py-1 text-[11.5px]">
      <span className="inline-flex shrink-0 items-center gap-1.5 text-muted-foreground">
        {icon}
        {label}
      </span>
      <span className="min-w-0 truncate text-right font-medium text-foreground/90">
        {value}
      </span>
    </div>
  )
}
