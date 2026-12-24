'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import DOMPurify from 'dompurify'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { AlertTriangle, Calendar, Check, Download, FileCode, Loader2, Package, Sparkles } from 'lucide-react'
import { getApiBaseURL, getToken } from '@/lib/api'
import { isDesktopRuntime } from '@/lib/desktop'
import {
  downloadDockerUpdate,
  fetchRunningUpdateTasks,
  formatRunningUpdateTasks,
  installDesktopUpdatePackage,
  persistStagedUpdateVersion,
  persistStagedUpdateAction,
  readStagedUpdateAction,
  readStagedUpdateVersion,
  reloadAfterServiceRestart,
  requestSystemUpdateRestart,
  subscribeStagedUpdateVersion,
  type RunningUpdateTaskSummary,
  type StagedUpdateAction,
} from '@/lib/system-update'
import { useI18n } from '@/lib/i18n'
import toast from 'react-hot-toast'

interface UpdateInfo {
  delivery?: 'docker'
  version: string
  releaseDate: string
  changelog: string
  downloadUrl: string
  mirrorUrl: string
}

type UpdateTarget = 'client' | 'config'

interface UpdateDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  clientCurrentVersion?: string
  clientUpdateInfo?: UpdateInfo | null
  configCurrentVersion?: string
  configUpdateInfo?: UpdateInfo | null
  onIgnoreVersion: (version: string) => void
  onUpdateComplete?: (target: UpdateTarget, version: string) => void
}

type UpdateSection = {
  target: UpdateTarget
  title: string
  currentVersion: string
  updateInfo: UpdateInfo
}

export function UpdateDialog({
  open,
  onOpenChange,
  clientCurrentVersion,
  clientUpdateInfo,
  configCurrentVersion,
  configUpdateInfo,
  onIgnoreVersion,
  onUpdateComplete,
}: UpdateDialogProps) {
  const { t } = useI18n()
  const i18n = t.settings.systemUpdate
  const [activeTarget, setActiveTarget] = useState<UpdateTarget | null>(null)
  const [selectedTarget, setSelectedTarget] = useState<UpdateTarget>('client')
  const [downloadedVersions, setDownloadedVersions] = useState<Partial<Record<UpdateTarget, string>>>({})
  const [downloadProgress, setDownloadProgress] = useState(0)
  const [downloadedSize, setDownloadedSize] = useState(0)
  const [totalSize, setTotalSize] = useState(0)
  const [estimatedTimeLeft, setEstimatedTimeLeft] = useState(0)
  const [runningTasks, setRunningTasks] = useState<RunningUpdateTaskSummary | null>(null)
  const [restartAction, setRestartAction] = useState<StagedUpdateAction | null>(
    () => readStagedUpdateAction()
  )
  const [restarting, setRestarting] = useState(false)
  const downloadStartTimeRef = useRef(0)
  const activeTargetRef = useRef<UpdateTarget | null>(null)
  const downloadedVersionsRef = useRef<Partial<Record<UpdateTarget, string>>>({})

  const sections = useMemo<UpdateSection[]>(() => {
    const next: UpdateSection[] = []
    if (clientUpdateInfo) {
      next.push({
        target: 'client',
        title: i18n.clientName,
        currentVersion: clientCurrentVersion || '',
        updateInfo: clientUpdateInfo,
      })
    }
    if (configUpdateInfo) {
      next.push({
        target: 'config',
        title: i18n.configName,
        currentVersion: configCurrentVersion || 'v0.0.0',
        updateInfo: configUpdateInfo,
      })
    }
    return next
  }, [clientCurrentVersion, clientUpdateInfo, configCurrentVersion, configUpdateInfo, i18n.clientName, i18n.configName])

  const clientDownloadReady = Boolean(
    clientUpdateInfo && downloadedVersions.client === clientUpdateInfo.version
  )
  const preventDismiss = Boolean(activeTarget || clientDownloadReady)
  const visibleSection =
    sections.find((section) => section.target === selectedTarget) ?? sections[0]

  useEffect(() => {
    downloadedVersionsRef.current = downloadedVersions
  }, [downloadedVersions])

  // 与设置页共用“已下载完成”状态：任一处下载完成后，另一处也能直接重启。
  useEffect(() => {
    const applyStagedVersion = (staged: string | null) => {
      setRestartAction(staged ? readStagedUpdateAction() ?? 'restart' : null)
      setDownloadedVersions((current) => {
        if (!staged && !current.client) return current
        const next = { ...current }
        if (staged) {
          next.client = staged
        } else {
          delete next.client
        }
        downloadedVersionsRef.current = next
        return next
      })
    }

    applyStagedVersion(readStagedUpdateVersion())
    return subscribeStagedUpdateVersion(applyStagedVersion)
  }, [])

  // 打开弹窗时刷新运行中任务，避免使用上次下载时的旧快照。
  useEffect(() => {
    if (!open || !clientDownloadReady) return
    let cancelled = false
    void fetchRunningUpdateTasks().then((summary) => {
      if (!cancelled) setRunningTasks(summary)
    })
    return () => {
      cancelled = true
    }
  }, [open, clientDownloadReady])

  const ensureVersionPrefix = (version: string) => {
    if (!version) return i18n.none
    return version.startsWith('v') ? version : `v${version}`
  }

  const formatFileSize = (bytes: number) => {
    if (bytes < 1024) return `${bytes} B`
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(2)} KB`
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
  }

  const formatTime = (seconds: number) => {
    if (seconds < 60) return `${seconds}${i18n.progress.second}`
    const minutes = Math.floor(seconds / 60)
    const secs = seconds % 60
    return `${minutes}${i18n.progress.minute}${secs}${i18n.progress.second}`
  }

  const visibleDownloaded = Boolean(
    visibleSection && downloadedVersions[visibleSection.target] === visibleSection.updateInfo.version
  )
  const restartWarning = i18n.restartDialog.warning.replace(/^\s*⚠️\s*/, '')
  const dialogHeaderTitle = clientDownloadReady
    ? i18n.restartDialog.title
    : sections.length > 1
      ? i18n.dialogTitleMultiple.replace('{count}', String(sections.length))
      : i18n.dialogTitleWithVersion.replace(
          '{version}',
          ensureVersionPrefix(visibleSection?.updateInfo.version || '')
        )
  const dialogHeaderDescription = clientDownloadReady
    ? restarting
      ? i18n.autoRestarting
      : runningTasks && !runningTasks.known
        ? i18n.restartBlockedUnknown
        : runningTasks && runningTasks.total > 0
          ? i18n.restartBlocked.replace('{count}', String(runningTasks.total))
          : i18n.restartDialog.description
    : sections.length > 1
      ? i18n.dialogDescriptionMultiple
      : [
          visibleSection?.title,
          i18n.dialogDescriptionSingle.replace(
            '{current}',
            ensureVersionPrefix(visibleSection?.currentVersion || '')
          ),
          visibleSection?.updateInfo.delivery === 'docker' ? 'Docker' : null,
        ]
          .filter(Boolean)
          .join(' · ')

  const isDMGDownloadURL = (value: string) => {
    const url = value.trim()
    if (!url) return false

    try {
      return new URL(url).pathname.toLowerCase().endsWith('.dmg')
    } catch {
      return /\.dmg(?:$|[?#])/i.test(url)
    }
  }

  const escapeHTML = (value: string) =>
    value
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;')

  const renderInlineMarkdown = (value: string) => {
    let html = escapeHTML(value)
    html = html.replace(
      /!\[([^\]]*)\]\((https?:\/\/[^)\s]+)\)/g,
      '<img src="$2" alt="$1" />'
    )
    html = html.replace(
      /\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)/g,
      '<a href="$2" target="_blank" rel="noreferrer">$1</a>'
    )
    html = html.replace(/`([^`]+)`/g, '<code>$1</code>')
    html = html.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
    html = html.replace(/__([^_]+)__/g, '<strong>$1</strong>')
    html = html.replace(/\*([^*]+)\*/g, '<em>$1</em>')
    html = html.replace(/_([^_]+)_/g, '<em>$1</em>')
    return html
  }

  const renderMarkdownHTML = (markdown?: string) => {
    if (!markdown) return ''

    const lines = markdown.replace(/\r\n/g, '\n').split('\n')
    const html: string[] = []
    let paragraph: string[] = []
    let listType: 'ul' | 'ol' | null = null
    let codeBlock: string[] = []
    let inCodeBlock = false

    const flushParagraph = () => {
      if (!paragraph.length) return
      html.push(`<p>${renderInlineMarkdown(paragraph.join('<br />'))}</p>`)
      paragraph = []
    }

    const flushList = () => {
      if (!listType) return
      html.push(`</${listType}>`)
      listType = null
    }

    const flushCodeBlock = () => {
      if (!inCodeBlock) return
      html.push(`<pre><code>${escapeHTML(codeBlock.join('\n'))}</code></pre>`)
      codeBlock = []
      inCodeBlock = false
    }

    for (const rawLine of lines) {
      const line = rawLine.trimEnd()
      const trimmed = line.trim()

      if (trimmed.startsWith('```')) {
        flushParagraph()
        flushList()
        if (inCodeBlock) {
          flushCodeBlock()
        } else {
          inCodeBlock = true
          codeBlock = []
        }
        continue
      }

      if (inCodeBlock) {
        codeBlock.push(rawLine)
        continue
      }

      if (!trimmed) {
        flushParagraph()
        flushList()
        continue
      }

      const heading = trimmed.match(/^(#{1,3})\s+(.*)$/)
      if (heading) {
        flushParagraph()
        flushList()
        const level = heading[1].length
        html.push(`<h${level}>${renderInlineMarkdown(heading[2])}</h${level}>`)
        continue
      }

      const unordered = trimmed.match(/^[-*]\s+(.*)$/)
      if (unordered) {
        flushParagraph()
        if (listType !== 'ul') {
          flushList()
          listType = 'ul'
          html.push('<ul>')
        }
        html.push(`<li>${renderInlineMarkdown(unordered[1])}</li>`)
        continue
      }

      const ordered = trimmed.match(/^\d+\.\s+(.*)$/)
      if (ordered) {
        flushParagraph()
        if (listType !== 'ol') {
          flushList()
          listType = 'ol'
          html.push('<ol>')
        }
        html.push(`<li>${renderInlineMarkdown(ordered[1])}</li>`)
        continue
      }

      flushList()
      paragraph.push(trimmed)
    }

    flushParagraph()
    flushList()
    flushCodeBlock()

    return DOMPurify.sanitize(html.join(''), {
      USE_PROFILES: { html: true },
      ADD_ATTR: ['target', 'rel'],
    })
  }

  const markdownClassName =
    'min-w-0 text-sm text-foreground/85 [overflow-wrap:anywhere] ' +
    '[&_h1]:mb-2 [&_h1]:text-lg [&_h1]:font-semibold [&_h1]:text-foreground ' +
    '[&_h2]:mb-1.5 [&_h2]:mt-4 [&_h2]:text-[15px] [&_h2]:font-semibold [&_h2]:text-foreground ' +
    '[&_h3]:mb-1.5 [&_h3]:mt-5 [&_h3]:border-l-[3px] [&_h3]:border-primary [&_h3]:pl-2 [&_h3]:text-[13px] [&_h3]:font-semibold [&_h3]:text-primary ' +
    '[&>*:first-child]:mt-0 ' +
    '[&_p]:mb-2 [&_p]:leading-[1.7] last:[&_p]:mb-0 ' +
    '[&_ul]:m-0 [&_ul]:list-disc [&_ul]:space-y-1 [&_ul]:pl-5 ' +
    '[&_ol]:m-0 [&_ol]:list-decimal [&_ol]:space-y-1 [&_ol]:pl-5 ' +
    '[&_li]:leading-[1.7] marker:text-muted-foreground ' +
    '[&_strong]:font-semibold [&_strong]:text-foreground ' +
    '[&_code]:rounded [&_code]:bg-muted [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-[0.9em] [&_code]:text-foreground ' +
    '[&_pre]:mb-2 [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:border [&_pre]:border-border [&_pre]:bg-muted/40 [&_pre]:p-3 [&_pre]:text-sm [&_pre]:text-foreground ' +
    '[&_pre_code]:bg-transparent [&_pre_code]:p-0 ' +
    '[&_a]:text-primary [&_a]:underline [&_a]:underline-offset-4 ' +
    '[&_img]:max-w-full [&_img]:rounded '

  const resetProgress = () => {
    setDownloadProgress(0)
    setDownloadedSize(0)
    setTotalSize(0)
    setEstimatedTimeLeft(0)
  }

  const isDownloaded = (target: UpdateTarget, version: string) =>
    downloadedVersionsRef.current[target] === version

  const isDismissLocked = () =>
    Boolean(
      activeTargetRef.current ||
        (clientUpdateInfo && downloadedVersionsRef.current.client === clientUpdateInfo.version)
    )

  const executeRestart = async (action: StagedUpdateAction) => {
    if (restarting) return

    setRestarting(true)
    const toastId = toast.loading(i18n.autoRestarting)
    try {
      if (action === 'install') {
        await installDesktopUpdatePackage()
        toast.success(i18n.messages.openInstallerSuccess, { id: toastId })
        onOpenChange(false)
        return
      }

      const expectedVersion = downloadedVersionsRef.current.client ?? clientUpdateInfo?.version
      const docker = clientUpdateInfo?.delivery === 'docker'
      await requestSystemUpdateRestart(docker ? expectedVersion : undefined)
      if (!docker) onOpenChange(false)
      // 前端产物随后端二进制一起替换：等新进程真正接管服务后再整页刷新，
      // 否则刷到的仍是旧进程里的旧页面。
      await reloadAfterServiceRestart({
        expectedVersion,
        docker,
        timeoutMs: docker ? 360_000 : undefined,
        waitingMessage: i18n.waitingRestart,
        readyMessage: i18n.messages.reloadReady,
        timeoutMessage: i18n.messages.restartTimeout,
        toastId,
      })
    } catch (error: any) {
      persistStagedUpdateVersion(null)
      persistStagedUpdateAction(null)
      setDownloadedVersions((current) => {
        const next = { ...current }
        delete next.client
        downloadedVersionsRef.current = next
        return next
      })
      toast.error(`${i18n.messages.restartFailed}: ${error.message || i18n.unknown}`, { id: toastId })
    } finally {
      setRestarting(false)
    }
  }

  // 下载完成后：没有运行中任务就直接自动重启；有任务或状态未知则等待用户确认。
  const finishClientUpdate = async (action: StagedUpdateAction, version: string) => {
    setRestartAction(action)
    // 先记录完成方式，再记录版本，订阅方收到版本事件时就能读到正确的动作。
    persistStagedUpdateAction(action)
    persistStagedUpdateVersion(version)
    const summary = await fetchRunningUpdateTasks()
    setRunningTasks(summary)

    if (!summary.known) {
      toast(i18n.restartBlockedUnknown, { icon: '⚠️' })
      return
    }
    if (summary.total > 0) {
      toast(i18n.restartBlocked.replace('{count}', String(summary.total)), { icon: '⚠️' })
      return
    }

    await executeRestart(action)
  }

  const handleUpdate = async (section: UpdateSection) => {
    // 已经下载完成的更新包不能再次触发下载，否则会覆盖已下载并安装好的更新状态。
    if (activeTargetRef.current || isDownloaded(section.target, section.updateInfo.version)) return

    activeTargetRef.current = section.target
    setActiveTarget(section.target)
    if (section.target === 'client') {
      persistStagedUpdateVersion(null)
    }
    setDownloadedVersions((current) => {
      const next = { ...current }
      delete next[section.target]
      downloadedVersionsRef.current = next
      return next
    })
    downloadStartTimeRef.current = Date.now()
    resetProgress()

    if (section.target === 'client' && section.updateInfo.delivery === 'docker') {
      try {
        await downloadDockerUpdate(section.updateInfo.version, i18n.messages.downloadFailed)
      } catch (error) {
        toast.error(error instanceof Error ? error.message : i18n.messages.downloadFailed)
        return
      } finally {
        activeTargetRef.current = null
        setActiveTarget(null)
      }
      await finishClientUpdate('restart', section.updateInfo.version)
      return
    }

    const clientDownloadTarget =
      section.target === 'client' && (await isDesktopRuntime()) ? 'desktop' : 'client'

    // 顺序：镜像优先，失败再回退到主源；界面上不再展示来源名称。
    const downloadSources = [
      { url: section.updateInfo.mirrorUrl },
      { url: section.updateInfo.downloadUrl },
    ]

    for (const source of downloadSources) {
      if (!source.url) continue

      try {
        const apiBaseURL = getApiBaseURL()
        const token = getToken()
        const streamURL =
          section.target === 'config'
            ? `${apiBaseURL}/api/v1/system/update/config/download-stream?url=${encodeURIComponent(source.url)}&version=${encodeURIComponent(section.updateInfo.version)}&token=${token}`
            : `${apiBaseURL}/api/v1/system/update/download-stream?url=${encodeURIComponent(source.url)}&target=${clientDownloadTarget}&token=${token}`

        const eventSource = new EventSource(streamURL)

        await new Promise<void>((resolve, reject) => {
          eventSource.addEventListener('progress', (e) => {
            const data = JSON.parse(e.data)
            setDownloadProgress(data.progress)
            setDownloadedSize(data.downloaded)
            setTotalSize(data.total)

            const elapsed = (Date.now() - downloadStartTimeRef.current) / 1000
            if (data.downloaded > 0 && elapsed > 0) {
              const speed = data.downloaded / elapsed
              const remaining = data.total - data.downloaded
              setEstimatedTimeLeft(Math.ceil(remaining / speed))
            }
          })

          eventSource.addEventListener('installing', () => {
            setDownloadProgress(100)
          })

          eventSource.addEventListener('complete', () => {
            eventSource.close()
            resolve()
          })

          eventSource.addEventListener('error', (e: any) => {
            eventSource.close()
            const errorData = e.data ? JSON.parse(e.data) : {}
            reject(new Error(errorData.message || i18n.messages.downloadFailed))
          })

          eventSource.onerror = () => {
            eventSource.close()
            reject(new Error(i18n.messages.connectionInterrupted))
          }
        })

        const shouldAutoInstallDesktopDMG =
          section.target === 'client' && clientDownloadTarget === 'desktop' && isDMGDownloadURL(source.url)

        setDownloadedVersions((current) => {
          const next = { ...current, [section.target]: section.updateInfo.version }
          downloadedVersionsRef.current = next
          return next
        })
        if (section.target === 'config') {
          toast.success(i18n.messages.downloadConfigComplete)
          activeTargetRef.current = null
          setActiveTarget(null)
          onUpdateComplete?.(section.target, section.updateInfo.version)
          return
        }

        toast.success(i18n.messages.downloadComplete)
        activeTargetRef.current = null
        setActiveTarget(null)
        onUpdateComplete?.(section.target, section.updateInfo.version)

        await finishClientUpdate(
          shouldAutoInstallDesktopDMG ? 'install' : 'restart',
          section.updateInfo.version
        )
        return
      } catch (error: any) {
        if (source === downloadSources[downloadSources.length - 1]) {
          if (section.target === 'config') {
            toast.error(i18n.messages.allConfigSourcesFailed.replace('{message}', error.message))
          } else {
            toast.error(i18n.messages.allSourcesFailed.replace('{message}', error.message))
          }
        }
      }
    }

    activeTargetRef.current = null
    setActiveTarget(null)
    resetProgress()
  }

  const handlePostponeRestart = () => {
    if (restarting) return
    toast.success(i18n.restartPostponed)
    onOpenChange(false)
  }

  const handleIgnore = (version: string) => {
    onIgnoreVersion(version)
    toast.success(i18n.messages.ignoreSuccess)
  }

  const handleDialogOpenChange = (nextOpen: boolean) => {
    if (!nextOpen && isDismissLocked()) {
      return
    }
    onOpenChange(nextOpen)
  }

  const handleClose = () => {
    if (isDismissLocked()) {
      return
    }
    onOpenChange(false)
  }

  if (!visibleSection) return null

  const renderChangelog = (section: UpdateSection) => {
    const isActive = activeTarget === section.target
    const releaseDate = section.updateInfo.releaseDate?.trim()

    return (
      <div className="min-w-0 space-y-2">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-foreground">{i18n.changelogTitle}</h2>
          {releaseDate && (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
              <Calendar className="size-3.5" />
              {i18n.releasedOn.replace('{date}', releaseDate)}
            </span>
          )}
        </div>

        {section.updateInfo.changelog ? (
          <div className="max-h-[min(318px,45vh)] overflow-y-auto pr-2">
            <div
              className={markdownClassName}
              dangerouslySetInnerHTML={{
                __html: renderMarkdownHTML(section.updateInfo.changelog),
              }}
            />
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">{i18n.noChangelog}</p>
        )}

        {isActive && (
          <div className="space-y-2 rounded-lg border border-primary/25 bg-primary/5 p-3">
            <div className="flex items-center justify-between gap-2 text-sm">
              <span className="text-muted-foreground">
                {section.target === 'config' ? i18n.progress.applying : i18n.progress.downloading}
              </span>
              {section.updateInfo.delivery !== 'docker' && (
                <span className="font-semibold tabular-nums text-primary">{downloadProgress}%</span>
              )}
            </div>
            {totalSize > 0 && (
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <span>
                  {i18n.progress.sizeLabel}: {formatFileSize(downloadedSize)} / {formatFileSize(totalSize)}
                </span>
                {estimatedTimeLeft > 0 && (
                  <span>
                    {i18n.progress.remainingLabel}: {formatTime(estimatedTimeLeft)}
                  </span>
                )}
              </div>
            )}
            <div className="h-2 w-full rounded-full bg-secondary">
              <div
                className={section.updateInfo.delivery === 'docker'
                  ? 'h-2 w-full animate-pulse rounded-full bg-primary/40'
                  : 'h-2 rounded-full bg-primary transition-all duration-300'}
                style={section.updateInfo.delivery === 'docker' ? undefined : { width: `${downloadProgress}%` }}
              />
            </div>
          </div>
        )}
      </div>
    )
  }

  return (
    <Dialog open={open} onOpenChange={handleDialogOpenChange}>
      <DialogContent
        className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:w-[calc(100%-2rem)] sm:max-w-3xl"
        showCloseButton={!preventDismiss}
        onPointerDownOutside={(event) => event.preventDefault()}
        onInteractOutside={(event) => event.preventDefault()}
        onEscapeKeyDown={(event) => {
          if (isDismissLocked()) {
            event.preventDefault()
          }
        }}
      >
        <DialogHeader className="text-left">
          <div className="flex items-start gap-3 pr-8">
            <div className="flex size-10 shrink-0 items-center justify-center rounded-lg border border-primary/25 bg-primary/10 text-primary">
              {clientDownloadReady ? <Check className="size-5" /> : <Sparkles className="size-5" />}
            </div>
            <div className="min-w-0 flex-1">
              <DialogTitle className="text-xl leading-tight">{dialogHeaderTitle}</DialogTitle>
              <DialogDescription className="mt-1">{dialogHeaderDescription}</DialogDescription>
            </div>
          </div>
        </DialogHeader>

        {clientDownloadReady ? (
          <div className="space-y-3">
            <div className="flex items-start gap-3 rounded-xl border border-border bg-card p-4">
              <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
                <Package className="size-4" />
              </div>
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium text-foreground">{i18n.clientName}</span>
                  <Badge variant="outline">{i18n.downloaded}</Badge>
                  {clientUpdateInfo?.delivery === 'docker' && (
                    <Badge variant="secondary">Docker</Badge>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted-foreground">
                  <span>{ensureVersionPrefix(clientCurrentVersion || '')}</span>
                  <span aria-hidden="true">→</span>
                  <span className="font-medium text-primary">
                    {ensureVersionPrefix(clientUpdateInfo?.version || '')}
                  </span>
                  {clientUpdateInfo?.releaseDate && (
                    <span>· {clientUpdateInfo.releaseDate}</span>
                  )}
                </div>
              </div>
            </div>

            {runningTasks && (!runningTasks.known || runningTasks.total > 0) && (
              <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-600">
                <div className="flex items-center gap-2 font-medium">
                  <AlertTriangle className="size-3.5" />
                  <span>{restartWarning}</span>
                </div>
                {runningTasks.known && runningTasks.groups.length > 0 && (
                  <p className="mt-1 pl-5">
                    {formatRunningUpdateTasks(
                      runningTasks.groups,
                      i18n.taskGroups as Record<string, string>
                    )}
                  </p>
                )}
              </div>
            )}
          </div>
        ) : sections.length === 1 ? (
          renderChangelog(sections[0])
        ) : (
          <Tabs
            value={visibleSection.target}
            onValueChange={(value) => setSelectedTarget(value as UpdateTarget)}
            className="gap-4"
          >
            <TabsList className="grid h-auto w-full grid-cols-1 gap-2 rounded-xl border-0 bg-transparent p-0 sm:grid-cols-2">
              {sections.map((section) => (
                <TabsTrigger
                  key={section.target}
                  value={section.target}
                  disabled={Boolean(activeTarget)}
                  className="group h-auto min-h-0 min-w-0 flex-1 justify-start gap-2.5 whitespace-normal rounded-xl border border-border bg-transparent px-3 py-2.5 text-left text-muted-foreground hover:bg-accent hover:text-foreground data-[state=active]:border-primary/50 data-[state=active]:bg-primary/10 data-[state=active]:text-foreground data-[state=active]:shadow-none"
                >
                  <span className="flex size-7 shrink-0 items-center justify-center rounded-lg bg-foreground/5 text-muted-foreground transition-colors group-data-[state=active]:bg-primary/15 group-data-[state=active]:text-primary">
                    {section.target === 'client' ? (
                      <Package className="size-4" />
                    ) : (
                      <FileCode className="size-4" />
                    )}
                  </span>
                  <span className="min-w-0">
                    <span className="flex flex-wrap items-center gap-1.5 text-[13px] font-semibold leading-5">
                      {section.title}
                      {section.updateInfo.delivery === 'docker' && (
                        <Badge variant="secondary" className="h-4 px-1.5 py-0 text-[10px] font-medium">
                          Docker
                        </Badge>
                      )}
                    </span>
                    <span className="mt-0.5 flex flex-wrap items-center gap-1 text-xs leading-4 tabular-nums">
                      <span className="text-muted-foreground">
                        {ensureVersionPrefix(section.currentVersion)}
                      </span>
                      <span aria-hidden="true" className="text-muted-foreground">→</span>
                      <span className="font-semibold text-primary">
                        {ensureVersionPrefix(section.updateInfo.version)}
                      </span>
                    </span>
                  </span>
                </TabsTrigger>
              ))}
            </TabsList>

            {sections.map((section) => (
              <TabsContent key={section.target} value={section.target} className="mt-0">
                {renderChangelog(section)}
              </TabsContent>
            ))}
          </Tabs>
        )}

        <DialogFooter className="flex-row flex-wrap items-center justify-between gap-2 border-t border-border pt-4 sm:justify-between">
          {clientDownloadReady ? (
            <div className="ml-auto flex items-center gap-2">
              <Button variant="outline" onClick={handlePostponeRestart} disabled={restarting}>
                {i18n.restartDialog.later}
              </Button>
              <Button
                onClick={() => void executeRestart(restartAction ?? 'restart')}
                disabled={restarting}
              >
                {restarting && <Loader2 className="mr-2 size-4 animate-spin" />}
                {restarting ? i18n.restarting : i18n.restartDialog.now}
              </Button>
            </div>
          ) : (
            <>
              {visibleSection.target === 'client' && (
                <Button
                  variant="ghost"
                  className="px-2 text-muted-foreground hover:text-foreground"
                  onClick={() => handleIgnore(visibleSection.updateInfo.version)}
                  disabled={Boolean(activeTarget) || restarting}
                >
                  {i18n.ignoreVersion}
                </Button>
              )}
              <div className="ml-auto flex items-center gap-2">
                <Button variant="outline" onClick={handleClose} disabled={preventDismiss}>
                  {i18n.dialogLater}
                </Button>
                <Button
                  onClick={() => {
                    if (visibleDownloaded) return
                    void handleUpdate(visibleSection)
                  }}
                  disabled={Boolean(activeTarget) || visibleDownloaded || restarting}
                >
                  {activeTarget ? (
                    <Loader2 className="mr-2 size-4 animate-spin" />
                  ) : visibleDownloaded ? (
                    <Check className="mr-2 size-4" />
                  ) : (
                    <Download className="mr-2 size-4" />
                  )}
                  {activeTarget
                    ? i18n.actions.downloading
                    : visibleDownloaded
                      ? i18n.downloaded
                      : i18n.updateNow}
                </Button>
              </div>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
