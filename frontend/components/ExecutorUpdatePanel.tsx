'use client'

import { useEffect, useState, type ReactNode } from 'react'
import { ArrowUpCircle, Check, Copy, ExternalLink, Loader2, RefreshCw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { startExecutorUpdate, type ExecutorUpdate } from '@/lib/api/execution'
import { copyToClipboard } from '@/lib/clipboard'
import { refreshExecutor, updating, useExecutorUpdate } from '@/lib/executor-update'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'

export function ExecutorUpdateDot() {
  const { info } = useExecutorUpdate()
  const { t } = useI18n()
  if (!info?.available || (!info.version && !info.legacy) || updating(info.job.phase)) return null
  return <span role="img" aria-label={t.executionEnvironment.updates.available} className="size-2 shrink-0 rounded-full bg-amber-500" />
}

function instructions(info: ExecutorUpdate) {
  if (!/^v[0-9]+\.[0-9]+\.[0-9]+$/.test(info.latest)) return ''
  const image = 'ghcr.io/qiwentaidi/hephaestus-executor:' + info.latest
  const native = info.deployment === 'native' || info.deployment === 'installed'
  if (info.deployment === 'compose' && !info.mode) {
    // The v4.0.8 shared server and manager expose identical health responses.
    // Select only a single running service from this Compose project.
    return [
      '(',
      'set -eu',
      'service=""',
      'for name in executor executor-manager; do',
      '  file=docker-compose.executor.yml',
      '  if [ "$name" = executor-manager ]; then file=docker-compose.executor-workers.yml; fi',
      '  [ -f "$file" ] || continue',
      '  id=$(docker compose -f docker-compose.yml -f "$file" ps -q "$name")',
      '  [ -n "$id" ] || continue',
      '  [ "$(printf "%s\\n" "$id" | wc -l)" -eq 1 ] || exit 1',
      '  [ -z "$service" ] || exit 1',
      '  service=$name; overlay=$file',
      'done',
      '[ -n "$service" ] || exit 1',
      'docker pull ' + image,
      'docker compose -f docker-compose.yml -f "$overlay" -f - up -d --no-deps --no-build --force-recreate --wait "$service" <<EOF',
      'services:',
      '  $service:',
      '    image: ' + image,
      '$(if [ "$service" = executor-manager ]; then echo "    environment: {HEPHAESTUS_EXECUTOR_WORKER_IMAGE: ' + image + '}"; fi)',
      'EOF',
      ')',
    ].join('\n')
  }
  if (native || info.deployment === 'compose') {
    const worker = native || info.mode === 'worker'
    const service = worker ? 'executor-manager' : 'executor'
    const overlay = worker ? 'docker-compose.executor-workers.yml' : 'docker-compose.executor.yml'
    const files = native ? '/etc/hephaestus-executor/docker-compose.yml' : 'docker-compose.yml -f ' + overlay
    const docker = native ? 'sudo docker' : 'docker'
    return [
      docker + ' pull ' + image + ' &&',
      docker + ' compose -f ' + files + ' -f - up -d --no-deps --no-build --force-recreate --wait ' + service + " <<'EXECUTOR_UPDATE'",
      'services:',
      '  ' + service + ':',
      '    image: ' + image,
      ...(worker ? ['    environment:', '      HEPHAESTUS_EXECUTOR_WORKER_IMAGE: ' + image] : []),
      'EXECUTOR_UPDATE',
    ].join('\n')
  }
  return 'docker pull ' + image
}

export function ExecutorUpdatePanel({ actions }: { actions?: ReactNode }) {
  const { t, language } = useI18n()
  const i = t.executionEnvironment.updates
  const { info, failed, checking } = useExecutorUpdate()
  const [manual, setManual] = useState(false)
  const [starting, setStarting] = useState(false)
  useEffect(() => { void refreshExecutor() }, [])
  useEffect(() => {
    if (!manual) return
    if (info?.connected && info.version && info.version === info.latest && info.workerMatches !== false) {
      const done = setTimeout(() => { setManual(false); toast.success(i.ready) }, 0)
      return () => clearTimeout(done)
    }
    const timer = setInterval(() => void refreshExecutor(), 5000)
    return () => clearInterval(timer)
  }, [manual, info, i.ready])

  if (!info?.configured && !failed && !actions) return null
  const check = <Button size="sm" variant="outline" disabled={checking} onClick={() => void refreshExecutor(true)}>
    <RefreshCw className={checking ? 'size-3.5 animate-spin' : 'size-3.5'} />{i.check}
  </Button>
  if (!info?.configured) return <div className="flex items-center gap-2 text-sm"><span className="mr-auto">{i.title} · {failed ? i.failed : t.executionEnvironment.loading}</span>{check}{actions}</div>

  const { version, latest, job, managed, available, connected } = info
  const phase = job.phase
  const busy = starting || updating(phase)
  const progress = { pulling: i.pulling, waiting: i.waiting, restarting: i.restarting, verifying: i.verifying }
  const error = phase === 'failed' && job.version === latest && (i[job.error as keyof typeof i] || i.apply_failed)
  const mode = info.mode === 'worker' ? i.worker : info.mode === 'shared' ? i.shared : ''
  const location = info.deployment === 'remote' ? i.remote : info.deployment === 'compose' ? 'Docker Compose' : i.host
  const command = instructions(info)
  const start = async () => {
    if (!managed) { setManual(true); return }
    setStarting(true)
    try {
      await startExecutorUpdate(latest)
      await refreshExecutor(false, true)
    } catch { toast.error(i.startFailed) }
    finally { setStarting(false) }
  }

  return (
    <section className="space-y-3 border-b border-border/70 pb-6 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-2 font-medium">{i.title}
          {connected && !busy && <span className="inline-flex items-center gap-1.5 text-xs font-normal text-muted-foreground"><span className="size-1.5 rounded-full bg-emerald-500" />{t.executionEnvironment.deploy.online}</span>}
        </h3>
        <div className="flex items-center gap-2">{check}{actions}</div>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="text-muted-foreground">{i.current}</span>
        <span className="font-mono font-medium">{version || (info.legacy ? i.legacy : i.unknown)}</span>
        <span className="border-l pl-3 text-muted-foreground">{[location, mode, info.arch].filter(Boolean).join(' · ')}</span>
        {!busy && !connected && <span className="text-destructive">{i.offline}</span>}
        {!busy && connected && version && latest && !available && !failed &&
          <span className="inline-flex items-center gap-1 text-xs text-muted-foreground"><Check className="size-3.5" />{info.pendingImage ? i.pendingImage : version === latest ? i.upToDate : i.newer}</span>}
      </div>
      {!busy && info.workerMatches === false && <p className="text-amber-600 dark:text-amber-400">{i.mismatch}</p>}
      {failed || !latest ? <p className="text-destructive">{i.failed}</p> :
        <p className="text-xs text-muted-foreground">{i.checked} {new Date(info.checked).toLocaleString(language === 'zh' ? 'zh-CN' : 'en-US')}</p>}
      {(available || busy) && latest && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-primary/25 bg-primary/5 p-4">
          <div className="flex flex-wrap items-center gap-2">
            {busy ? <Loader2 className="size-4 animate-spin text-primary" /> : <ArrowUpCircle className="size-4 text-primary" />}
            <span className="font-medium">{busy ? progress[phase as keyof typeof progress] || i.pulling : version ? i.available : i.upgradeTo} {job.version && busy ? job.version : latest}</span>
            <a href={'https://github.com/qiwentaidi/Hephaestus/releases/tag/' + latest} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground">{i.notes}<ExternalLink className="size-3" /></a>
          </div>
          {!busy && <Button size="sm" disabled={failed} onClick={() => void start()}>{managed ? info.active ? i.after : i.update : i.manual}</Button>}
        </div>
      )}
      {error && <p role="alert" className="text-destructive">{error}</p>}
      <Dialog open={manual} onOpenChange={setManual}>
        <DialogContent className="max-w-xl min-w-0">
          <DialogHeader>
            <DialogTitle>{i.title} · {latest}</DialogTitle>
            <DialogDescription>{i.guide} {info.deployment === 'compose' ? i.project : info.deployment !== 'native' ? i.external : ''}</DialogDescription>
          </DialogHeader>
          <pre className="max-h-[45vh] overflow-auto min-w-0 whitespace-pre-wrap break-all rounded-md bg-muted p-4 text-xs leading-5">{command}</pre>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="inline-flex items-center gap-2 text-xs text-muted-foreground"><Loader2 className="size-3.5 animate-spin" />{i.watch}</span>
            <Button size="sm" onClick={async () => (await copyToClipboard(command)) ? toast.success(i.copied) : toast.error(i.copyFailed)}><Copy className="size-4" />{i.copy}</Button>
          </div>
        </DialogContent>
      </Dialog>
    </section>
  )
}
