'use client'

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import {
  AlertCircle,
  ArrowLeft,
  Clock3,
  Download,
  Eye,
  Globe,
  Layers,
  Loader2,
  RefreshCw,
  Server,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { fetchWithAuth } from '@/lib/api'
import { cn } from '@/lib/utils'
import { saveBlobAsFile } from '@/lib/download'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'
import type { WebScanTask } from '../types'
import { ScanType } from '../types'
import { formatDateTime, formatDuration } from './format'
import {
  getFindingsTab,
  getMetricValue,
  getVersionDurationMs,
  type HistoryMetricKey,
} from './metrics'
import { getStatusLabels } from './labels'
import { MobileVersionReport } from './components/MobileVersionReport'
import { VersionDetailCard } from './components/VersionDetailCard'
import { VersionListCard } from './components/VersionListCard'
import type { ScanVersion, VersionHistoryResponse } from './types'

const CSV_METRIC_KEYS: HistoryMetricKey[] = [
  'fingerprint',
  'port',
  'directory',
  'subdomain',
  'webVulnerability',
  'jsVulnerability',
]

export default function ScanHistoryClient() {
  const { t, language } = useI18n()
  const router = useRouter()
  const searchParams = useSearchParams()
  const taskId = searchParams?.get('taskId') || ''

  const [versions, setVersions] = useState<ScanVersion[]>([])
  const [taskName, setTaskName] = useState('')
  const [scanType, setScanType] = useState('')
  const [currentTask, setCurrentTask] = useState<WebScanTask | null>(null)
  const [tasks, setTasks] = useState<WebScanTask[]>([])
  const [activeVersion, setActiveVersion] = useState<number | null>(null)
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState(false)
  const [rescanning, setRescanning] = useState(false)
  const [exporting, setExporting] = useState(false)
  const loadedTaskIdRef = useRef<string | null>(null)
  const loadRequestRef = useRef(0)

  const sortedVersions = useMemo(
    () => [...versions].sort((a, b) => a.version - b.version),
    [versions],
  )
  const latestVersion = sortedVersions.length
    ? sortedVersions[sortedVersions.length - 1]
    : null

  const active = useMemo(() => {
    if (sortedVersions.length === 0) return null
    return (
      sortedVersions.find((version) => version.version === activeVersion) ||
      sortedVersions[sortedVersions.length - 1]
    )
  }, [activeVersion, sortedVersions])

  const previousVersion = useMemo(() => {
    if (!active) return null
    const index = sortedVersions.findIndex((version) => version.version === active.version)
    return index > 0 ? sortedVersions[index - 1] : null
  }, [active, sortedVersions])

  const loadHistory = useCallback(async () => {
    if (!taskId) return
    const requestId = ++loadRequestRef.current
    if (loadedTaskIdRef.current !== taskId) {
      loadedTaskIdRef.current = taskId
      setVersions([])
      setTaskName('')
      setScanType('')
      setCurrentTask(null)
      setActiveVersion(null)
    }
    setLoading(true)
    setLoadError(false)

    try {
      const [historyResponse, taskResponse] = await Promise.all([
        fetchWithAuth(`/api/v1/webscan/task/${taskId}/versions/history`),
        fetchWithAuth(`/api/v1/webscan/task/${taskId}`),
      ])

      if (!historyResponse.ok) {
        throw new Error(`HTTP ${historyResponse.status}`)
      }

      const historyPayload = await historyResponse.json()
      if (!historyPayload.success || !historyPayload.data) {
        throw new Error(historyPayload.error || 'invalid history payload')
      }

      if (requestId !== loadRequestRef.current) return

      const data = historyPayload.data as VersionHistoryResponse
      const nextVersions = data.versions || []
      setTaskName(data.taskName || data.taskId)
      setScanType(data.scanType || '')
      setVersions(nextVersions)
      setActiveVersion((current) => {
        if (current !== null && nextVersions.some((version) => version.version === current)) {
          return current
        }
        return nextVersions.length
          ? Math.max(...nextVersions.map((version) => version.version))
          : null
      })

      if (taskResponse.ok) {
        try {
          const taskPayload = await taskResponse.json()
          if (requestId !== loadRequestRef.current) return
          if (taskPayload.success && taskPayload.data) {
            setCurrentTask(taskPayload.data as WebScanTask)
          }
        } catch {
          if (requestId === loadRequestRef.current) setCurrentTask(null)
        }
      } else if (requestId === loadRequestRef.current) {
        setCurrentTask(null)
      }
    } catch (error) {
      if (requestId !== loadRequestRef.current) return
      console.error('加载扫描历史失败:', error)
      setLoadError(true)
    } finally {
      if (requestId === loadRequestRef.current) {
        setLoading(false)
      }
    }
  }, [taskId])

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- initial history load
    void loadHistory()
  }, [loadHistory])

  useEffect(() => {
    let cancelled = false
    const loadTasks = async () => {
      try {
        const response = await fetchWithAuth(`/api/v1/webscan/tasks?limit=50`)
        if (!response.ok) return
        const data = await response.json()
        if (!cancelled && data.success && data.data) {
          setTasks(data.data.tasks || [])
        }
      } catch (error) {
        console.error('Failed to load tasks:', error)
      }
    }

    void loadTasks()
    return () => {
      cancelled = true
    }
  }, [])

  const availableTasks = useMemo(
    () =>
      tasks
        .filter((task) => task.id !== taskId)
        .sort((a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime()),
    [tasks, taskId],
  )

  const statusLabels = getStatusLabels(t)
  const displayTaskName = currentTask?.taskName || taskName || taskId
  const findingsTab = getFindingsTab(scanType || currentTask?.scanType)
  const canRescan =
    !currentTask ||
    ['completed', 'failed', 'cancelled'].includes(currentTask.status)

  const handleTaskChange = (newTaskId: string) => {
    const params = new URLSearchParams()
    params.set('taskId', newTaskId)
    router.push(`/scan/vuln-scan/history?${params.toString()}`)
  }

  const openDetail = useCallback(
    (tab?: string) => {
      if (!active) return
      const params = new URLSearchParams()
      params.set('taskId', taskId)
      params.set('version', String(active.version))
      if (tab) params.set('tab', tab)
      router.push(`/scan/vuln-scan/detail?${params.toString()}`)
    },
    [active, router, taskId],
  )

  const handleRescan = async () => {
    if (!taskId || rescanning || !canRescan) return
    setRescanning(true)
    try {
      const response = await fetchWithAuth(`/api/v1/webscan/task/${taskId}/start`, {
        method: 'POST',
      })
      const data = await response.json().catch(() => ({}))
      if (!response.ok || !data.success) {
        throw new Error(data.error || '')
      }
      toast.success(t.vulnScan.messages.taskStarted)
      setActiveVersion(null)
      await loadHistory()
    } catch (error) {
      const message = error instanceof Error ? error.message : ''
      toast.error(
        message
          ? `${t.vulnScan.messages.startTaskFailed}: ${message}`
          : t.vulnScan.messages.startTaskFailed,
      )
    } finally {
      setRescanning(false)
    }
  }

  const handleExport = async () => {
    if (exporting || sortedVersions.length === 0) return
    setExporting(true)
    try {
      const statusText = (status: string) =>
        (statusLabels as Record<string, string | undefined>)[status] || status
      const headers = [
        t.vulnScan.history.versionLabel,
        t.vulnScan.history.statusLabel,
        t.vulnScan.history.startedAt,
        t.vulnScan.history.completedAt,
        t.vulnScan.history.duration,
        t.vulnScan.history.progress,
        t.vulnScan.history.resultCountLabel,
        ...CSV_METRIC_KEYS.map((key) => t.vulnScan.history.metrics[key]),
        t.vulnScan.severity.critical,
        t.vulnScan.severity.high,
        t.vulnScan.severity.medium,
        t.vulnScan.severity.low,
        t.vulnScan.severity.info,
      ]

      const rows = sortedVersions.map((version) => [
        version.version,
        statusText(version.status),
        formatDateTime(version.createdAt, language, 'full'),
        version.completedAt ? formatDateTime(version.completedAt, language, 'full') : '',
        formatDuration(
          getVersionDurationMs(version),
          t.vulnScan.history.durationFormat,
        ) || '',
        version.progress,
        version.resultCount ?? '',
        ...CSV_METRIC_KEYS.map((key) => getMetricValue(version, key)),
        version.criticalCount || 0,
        version.highCount || 0,
        version.mediumCount || 0,
        version.lowCount || 0,
        version.infoCount || 0,
      ])

      const escapeCell = (value: string | number) => {
        const text = String(value ?? '')
        return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
      }
      const csv = `\uFEFF${[headers, ...rows]
        .map((row) => row.map(escapeCell).join(','))
        .join('\r\n')}`
      const safeName = (taskName || taskId).replace(/[\\/:*?"<>|\s]+/g, '-')
      const filename = `${safeName}-scan-history.csv`
      const result = await saveBlobAsFile(
        new Blob([csv], { type: 'text/csv;charset=utf-8;' }),
        filename,
      )
      if (result === 'saved') {
        toast.success(t.vulnScan.history.exportSuccess)
      }
    } catch (error) {
      console.error('导出扫描记录失败:', error)
      toast.error(t.vulnScan.history.exportFailed)
    } finally {
      setExporting(false)
    }
  }

  if (!taskId) {
    return (
      <div className="p-6 text-sm text-muted-foreground">
        {t.vulnScan.taskDetail.invalidTaskId}
      </div>
    )
  }

  return (
    <div className="flex h-full min-w-0 flex-col">
      <header className="border-b border-border bg-card">
        <div className="flex items-center gap-2 px-4 py-2 sm:px-6 xl:py-3">
          <Button
            variant="ghost"
            size="sm"
            aria-label={t.vulnScan.backToList}
            className="h-8 shrink-0 gap-1.5 px-2"
            onClick={() => router.push('/scan/vuln-scan')}
          >
            <ArrowLeft className="h-4 w-4" />
            <span className="hidden sm:inline">{t.vulnScan.backToList}</span>
          </Button>
          <h1 className="sr-only">{displayTaskName}</h1>

          <div className="min-w-0 flex-1 xl:order-3 xl:w-[280px] xl:flex-none">
            <Select value={taskId} onValueChange={handleTaskChange}>
              <SelectTrigger
                aria-label={`${t.vulnScan.history.switchTask}: ${displayTaskName}`}
                className="h-9 w-full min-w-0 [&>span]:min-w-0 [&>span]:truncate"
              >
                <SelectValue>{displayTaskName}</SelectValue>
              </SelectTrigger>
              <SelectContent className="min-w-[280px]">
                <SelectItem value={taskId} disabled>
                  {t.vulnScan.taskDetail.currentTask}: {displayTaskName}
                </SelectItem>
                {availableTasks.map((task) => (
                  <SelectItem key={task.id} value={task.id}>
                    <div className="flex items-center gap-2">
                      {task.scanType === ScanType.Combination ? (
                        <Layers className="h-3 w-3" />
                      ) : task.scanType === ScanType.WebScan ? (
                        <Globe className="h-3 w-3" />
                      ) : (
                        <Server className="h-3 w-3" />
                      )}
                      <span>
                        {task.taskName || task.id} (
                        {(statusLabels as Record<string, string>)[task.status] ||
                          task.status}
                        )
                      </span>
                    </div>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <Button
            variant="outline"
            size="icon"
            aria-label={t.vulnScan.history.exportRecords}
            className="h-9 w-9 shrink-0 xl:hidden"
            disabled={exporting || sortedVersions.length === 0}
            onClick={handleExport}
          >
            {exporting ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Download className="h-4 w-4" />
            )}
          </Button>

          <div className="hidden xl:order-2 xl:ml-auto xl:flex xl:items-center xl:gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={exporting || sortedVersions.length === 0}
              onClick={handleExport}
            >
              {exporting ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Download className="h-4 w-4" />
              )}
              {t.vulnScan.history.exportRecords}
            </Button>
            <Button
              size="sm"
              disabled={rescanning || !canRescan}
              title={canRescan ? undefined : t.vulnScan.history.reScanDisabled}
              onClick={handleRescan}
            >
              <RefreshCw className={cnSpinner(rescanning)} />
              {t.vulnScan.history.reScan}
            </Button>
          </div>
        </div>
      </header>

      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto">
        <div className="px-4 py-3 xl:hidden">
          {loading && sortedVersions.length === 0 ? (
            <div className="flex flex-col gap-3">
              <div className="h-[220px] animate-pulse rounded-xl border border-border bg-muted/20" />
              <div className="h-[250px] animate-pulse rounded-xl border border-border bg-muted/20" />
              <div className="h-[140px] animate-pulse rounded-xl border border-border bg-muted/20" />
            </div>
          ) : loadError ? (
            <Card className="flex flex-col items-center justify-center gap-3 p-8">
              <AlertCircle className="h-6 w-6 text-muted-foreground" />
              <p className="text-sm text-muted-foreground">
                {t.vulnScan.history.loadFailed}
              </p>
              <Button variant="outline" size="sm" onClick={() => void loadHistory()}>
                {t.vulnScan.history.retry}
              </Button>
            </Card>
          ) : sortedVersions.length === 0 ? (
            <Card className="flex flex-col items-center justify-center gap-3 p-8">
              <Clock3 className="h-6 w-6 text-muted-foreground" />
              <p className="text-sm text-muted-foreground">{t.vulnScan.history.noHistory}</p>
              <Button size="sm" disabled={rescanning || !canRescan} onClick={handleRescan}>
                <RefreshCw className={cnSpinner(rescanning)} />
                {t.vulnScan.history.reScan}
              </Button>
            </Card>
          ) : (
            <>
              {sortedVersions.length > 1 ? (
                <div className="sticky top-0 z-10 -mx-4 mb-2 border-b border-border/60 bg-background/95 px-4 pb-2 pt-1 backdrop-blur">
                  <MobileVersionSwitcher
                    activeVersion={active?.version ?? null}
                    onSelect={setActiveVersion}
                    versions={sortedVersions}
                  />
                </div>
              ) : null}
              {active ? (
                <MobileVersionReport
                  isLatest={active.version === latestVersion?.version}
                  onViewFindings={
                    findingsTab ? () => openDetail(findingsTab) : undefined
                  }
                  previousVersion={previousVersion}
                  scanType={scanType || currentTask?.scanType}
                  version={active}
                />
              ) : null}
            </>
          )}
        </div>

        <div className="hidden p-6 xl:block">
          <div className="mx-auto flex min-h-full w-full max-w-[1680px] flex-col">
            {loading && sortedVersions.length === 0 ? (
              <div className="grid flex-1 grid-cols-1 gap-4 xl:grid-cols-[300px_minmax(0,1fr)] xl:gap-5">
                <Card className="h-[420px] animate-pulse bg-muted/30 p-0" />
                <Card className="h-[720px] animate-pulse bg-muted/30 p-0" />
              </div>
            ) : loadError ? (
              <Card className="flex flex-col items-center justify-center gap-3 p-10">
                <AlertCircle className="h-6 w-6 text-muted-foreground" />
                <p className="text-sm text-muted-foreground">
                  {t.vulnScan.history.loadFailed}
                </p>
                <Button variant="outline" size="sm" onClick={() => void loadHistory()}>
                  {t.vulnScan.history.retry}
                </Button>
              </Card>
            ) : sortedVersions.length === 0 ? (
              <Card className="flex flex-1 flex-col items-center justify-center gap-3 p-10">
                <Clock3 className="h-6 w-6 text-muted-foreground" />
                <p className="text-sm text-muted-foreground">{t.vulnScan.history.noHistory}</p>
                <Button size="sm" disabled={rescanning || !canRescan} onClick={handleRescan}>
                  <RefreshCw className={cnSpinner(rescanning)} />
                  {t.vulnScan.history.reScan}
                </Button>
              </Card>
            ) : (
              <div className="grid min-h-0 flex-1 grid-cols-1 items-start gap-4 xl:grid-cols-[300px_minmax(0,1fr)] xl:gap-5">
                <VersionListCard
                  activeVersion={active?.version ?? null}
                  currentTask={currentTask}
                  latestVersion={latestVersion?.version ?? null}
                  onSelect={setActiveVersion}
                  scanType={scanType || currentTask?.scanType}
                  taskId={taskId}
                  versions={sortedVersions}
                />
                {active ? (
                  <VersionDetailCard
                    isLatest={active.version === latestVersion?.version}
                    onViewDetail={() => openDetail()}
                    onViewFindings={
                      findingsTab ? () => openDetail(findingsTab) : undefined
                    }
                    previousVersion={previousVersion}
                    scanType={scanType || currentTask?.scanType}
                    version={active}
                  />
                ) : null}
              </div>
            )}
          </div>
        </div>
      </div>

      {sortedVersions.length > 0 ? (
        <div className="flex shrink-0 gap-2 border-t border-border bg-card px-4 py-3 xl:hidden">
          <Button
            variant="outline"
            className="h-11 flex-1"
            disabled={rescanning || !canRescan}
            title={canRescan ? undefined : t.vulnScan.history.reScanDisabled}
            onClick={handleRescan}
          >
            <RefreshCw className={cnSpinner(rescanning)} />
            {t.vulnScan.history.reScan}
          </Button>
          <Button
            className="h-11 flex-[1.35]"
            disabled={!active}
            onClick={() => openDetail()}
          >
            <Eye className="h-4 w-4" />
            {t.vulnScan.history.viewDetail}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

function MobileVersionSwitcher({
  activeVersion,
  onSelect,
  versions,
}: {
  activeVersion: number | null
  onSelect: (version: number) => void
  versions: ScanVersion[]
}) {
  const { t } = useI18n()
  const statusLabels = getStatusLabels(t)
  if (versions.length <= 1) return null

  if (versions.length > 3) {
    const current =
      versions.find((version) => version.version === activeVersion) ||
      versions[versions.length - 1]
    return (
      <div>
        <Select
          value={String(current.version)}
          onValueChange={(value) => onSelect(Number(value))}
        >
          <SelectTrigger
            aria-label={t.vulnScan.history.versions}
            className="h-9 w-full min-w-0 [&>span]:min-w-0 [&>span]:truncate"
          >
            <SelectValue>
              {t.vulnScan.history.scanNumber.replace('{n}', String(current.version))}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {[...versions].reverse().map((version) => (
              <SelectItem key={version.version} value={String(version.version)}>
                <div className="flex items-center gap-2">
                  <span>
                    {t.vulnScan.history.scanNumber.replace(
                      '{n}',
                      String(version.version),
                    )}
                  </span>
                  <span className="text-[11px] text-muted-foreground">
                    {(statusLabels as Record<string, string>)[version.status] ||
                      version.status}
                  </span>
                </div>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    )
  }

  return (
    <div className="flex gap-[3px] rounded-[10px] bg-muted p-[3px]">
      {[...versions].reverse().map((version) => {
        const active = version.version === activeVersion
        const dot =
          version.status === 'completed'
            ? 'bg-tone-green'
            : version.status === 'failed'
              ? 'bg-tone-red'
              : version.status === 'paused'
                ? 'bg-tone-amber'
                : version.status === 'cancelled'
                  ? 'bg-muted-foreground/40'
                  : 'bg-primary'
        return (
          <button
            key={version.version}
            type="button"
            aria-pressed={active}
            onClick={() => onSelect(version.version)}
            className={cn(
              'flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg text-xs transition-colors',
              active
                ? 'bg-card font-semibold text-foreground shadow-sm'
                : 'text-muted-foreground',
            )}
          >
            <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', dot)} />
            <span>
              {t.vulnScan.history.scanNumber.replace('{n}', String(version.version))}
            </span>
            <span className="text-[10px] font-normal text-muted-foreground">
              {(statusLabels as Record<string, string>)[version.status] || version.status}
            </span>
          </button>
        )
      })}
    </div>
  )
}

function cnSpinner(spinning: boolean) {
  return cn('h-4 w-4', spinning && 'animate-spin')
}
