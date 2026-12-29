'use client'

import { useCallback, useEffect, useState } from 'react'
import { Info, Laptop, Loader2, MoreHorizontal, RefreshCw, Save, Shield, Sparkles, TriangleAlert, Unlink } from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Label } from '@/components/ui/label'
import { ExecutorUpdatePanel } from '@/components/ExecutorUpdatePanel'
import {
  getExecutionConfig, getExecutionDeploymentPlan, saveExecutionMode, unbindExecution,
  type ExecutionConfig, type ExecutionDeploymentPlan, type ExecutionMode,
} from '@/lib/api/execution'
import { refreshExecutor, updating, useExecutorUpdate } from '@/lib/executor-update'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'
import { cn } from '@/lib/utils'
import { ExecutionDeploymentDialog } from './ExecutionDeploymentDialog'

const MODE_ICONS = { auto: Sparkles, isolated: Shield, local: Laptop } as const

export function ExecutionEnvironmentTab() {
  const { t } = useI18n()
  const i18n = t.executionEnvironment
  const i = i18n.deploy
  const { info } = useExecutorUpdate()
  const [config, setConfig] = useState<ExecutionConfig | null>(null)
  const [mode, setMode] = useState<ExecutionMode>('auto')
  const [plan, setPlan] = useState<ExecutionDeploymentPlan>()
  const [dialog, setDialog] = useState<'deploy' | 'unbind' | 'logs' | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [loadError, setLoadError] = useState('')
  const applyConfig = useCallback((next: ExecutionConfig) => {
    setConfig(next)
    setMode(next.mode)
  }, [])
  const load = useCallback(async () => {
    try {
      const [next, deployment] = await Promise.all([getExecutionConfig(), getExecutionDeploymentPlan()])
      applyConfig(next)
      setPlan(deployment)
      setLoadError('')
    } catch { setLoadError(i18n.loadFailed) }
    finally { setLoading(false) }
  }, [applyConfig, i18n.loadFailed])

  useEffect(() => {
    if (dialog) return
    const timer = setTimeout(() => void load(), 0)
    const poll = plan?.phase ? setInterval(() => void load(), 3000) : undefined
    return () => { clearTimeout(timer); clearInterval(poll) }
  }, [load, dialog, plan?.phase])

  const handleSave = async () => {
    setSaving(true)
    try {
      applyConfig(await saveExecutionMode(mode))
      toast.success(i18n.saveSuccess)
    } catch { toast.error(i18n.saveFailed) }
    finally { setSaving(false) }
  }
  const unbind = async () => {
    setSaving(true)
    try {
      applyConfig(await unbindExecution())
      setDialog(null)
      void refreshExecutor(false, true)
      toast.success(i.unbound)
    } catch (error) {
      toast.error(error instanceof Error && error.message === 'busy' ? i.busy : i18n.saveFailed)
    } finally { setSaving(false) }
  }

  if (loading) {
    return (
      <div className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" />
        {i18n.loading}
      </div>
    )
  }

  if (!config) {
    return (
      <div className="space-y-3">
        <Alert variant="destructive">
          <TriangleAlert />
          <AlertDescription>{loadError || i18n.loadFailed}</AlertDescription>
        </Alert>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          <RefreshCw className="size-4" />
          {i18n.retry}
        </Button>
      </div>
    )
  }

  const modeLocked = config.modeSource === 'env'
  const isLocal = config.effectiveMode === 'local'
  const isolatedMissing = config.effectiveMode === 'isolated' && !config.executorUrl
  const warningLocal = mode === 'local' || (isLocal && mode === 'auto')
  const warningIsolatedMissing = (mode === 'isolated' && !config.executorUrl) || (isolatedMissing && mode !== 'local')
  const effectiveLabel = isLocal
    ? i18n.effective.local
    : config.executorUrl
      ? i18n.effective.isolated
      : i18n.effective.isolatedUnconfigured
  const modes: Array<{ value: ExecutionMode; title: string; description?: string }> = [
    { value: 'auto', title: i18n.modes.auto.title, description: i18n.modes.auto.description },
    { value: 'isolated', title: i18n.modes.isolated.title, description: i18n.modes.isolated.description },
    { value: 'local', title: i18n.modes.local.title, description: i18n.modes.local.description },
  ]

  return (
    <div className="space-y-6">
      <section className="space-y-4 border-b border-border/70 pb-6">
        <div className="space-y-2">
          <Label>{i18n.modeLabel}</Label>
          <div role="radiogroup" aria-label={i18n.modeLabel} className="grid gap-3 md:grid-cols-3">
            {modes.map((option) => {
              const selected = mode === option.value
              const Icon = MODE_ICONS[option.value]
              return (
                <button
                  key={option.value}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  disabled={modeLocked || saving}
                  onClick={() => setMode(option.value)}
                  className={cn(
                    'flex min-h-28 flex-col items-start gap-2 rounded-lg border p-3 text-left transition-colors outline-none',
                    'focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50',
                    selected
                      ? 'border-primary bg-primary/5'
                      : 'border-border/70 bg-card hover:border-primary/40',
                    (modeLocked || saving) && 'cursor-not-allowed opacity-70',
                  )}
                >
                  <span className="flex items-center gap-2 text-sm font-medium">
                    <Icon className="size-4" />
                    {option.title}
                  </span>
                  {option.description && (
                    <span className="text-xs leading-relaxed text-muted-foreground">{option.description}</span>
                  )}
                </button>
              )
            })}
          </div>
        </div>

        {modeLocked && (
          <p className="flex items-start gap-2 text-xs leading-relaxed text-muted-foreground">
            <Info className="mt-0.5 size-3.5 shrink-0" />
            {i18n.modeEnvOverride}
          </p>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted-foreground">{i18n.current}</span>
          <Badge
            variant="outline"
            className={cn(
              isLocal || (config.effectiveMode === 'isolated' && !config.executorUrl)
                ? 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
                : 'border-primary/30 bg-primary/10 text-primary',
            )}
          >
            {effectiveLabel}
          </Badge>
        </div>

        {warningLocal && (
          <Alert className="border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300 [&>svg]:text-current">
            <TriangleAlert />
            <AlertTitle>{i18n.localWarningTitle}</AlertTitle>
            <AlertDescription className="text-amber-700/90 dark:text-amber-300/90">
              {i18n.localWarning}
            </AlertDescription>
          </Alert>
        )}

        {warningIsolatedMissing && (
          <Alert className="border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300 [&>svg]:text-current">
            <TriangleAlert />
            <AlertDescription className="text-amber-700/90 dark:text-amber-300/90">
              {i18n.isolatedUnconfiguredWarning}
            </AlertDescription>
          </Alert>
        )}
      </section>

      {config.executorUrl ? (
        <ExecutorUpdatePanel actions={
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline" size="icon" className="size-8" aria-label={i.actions}><MoreHorizontal /></Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => void refreshExecutor(false, true)}><RefreshCw />{i.recheck}</DropdownMenuItem>
              {plan?.available && <DropdownMenuItem disabled={updating(info?.job.phase)} onSelect={() => setDialog('deploy')}><Shield />{plan.phase ? i.progress : i.redeploy}</DropdownMenuItem>}
              <DropdownMenuItem onSelect={() => setDialog('logs')}><Info />{i.logs}</DropdownMenuItem>
              {!config.envOverride && !(modeLocked && config.mode === 'auto') && <DropdownMenuItem disabled={updating(info?.job.phase)} onSelect={() => setDialog('unbind')} className="text-destructive"><Unlink />{i.unbind}</DropdownMenuItem>}
            </DropdownMenuContent>
          </DropdownMenu>
        } />
      ) : (
        <section className="space-y-3">
          <h3 className="text-sm font-medium">{i18n.updates.title}</h3>
          <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed bg-muted/15 px-5 py-7 text-center">
            <Shield className="mb-1 size-7 text-muted-foreground" />
            <h4 className="font-medium">{i.empty}</h4>
            <p className="max-w-md text-sm leading-6 text-muted-foreground">
              {plan?.available ? i.summary : plan?.reason === 'environment' ? i18n.modeEnvOverride : plan?.reason === 'container' ? i.unavailableContainer : plan?.reason === 'permission' ? i.unavailablePermission : i.unavailableNotLinux}
            </p>
            {plan?.available && <Button className="mt-2" onClick={() => setDialog('deploy')}>{plan.phase ? i.progress : i.generate}</Button>}
          </div>
        </section>
      )}
      {!modeLocked && mode !== config.mode && !(mode === 'isolated' && !config.executorUrl) && (
        <div className="flex justify-end">
          <Button disabled={saving} onClick={handleSave}>
            {saving ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />}
            {saving ? i18n.saving : i18n.save}
          </Button>
        </div>
      )}
      {dialog === 'deploy' && <ExecutionDeploymentDialog resume={plan} mode={mode} onConfigSaved={applyConfig} onClose={() => setDialog(null)} />}
      {dialog === 'unbind' && <Dialog open onOpenChange={() => setDialog(null)}>
        <DialogContent><DialogHeader><DialogTitle>{i.unbind}</DialogTitle><DialogDescription>{i.unbindHint}</DialogDescription></DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDialog(null)}>{i.close}</Button>
            <Button variant="destructive" disabled={saving} onClick={unbind}>{i.unbind}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>}
      {dialog === 'logs' && <DeploymentHistory close={() => setDialog(null)} />}
    </div>
  )
}

function DeploymentHistory({ close }: { close: () => void }) {
  const { t } = useI18n()
  const i = t.executionEnvironment.deploy
  const [events, setEvents] = useState<ExecutionDeploymentPlan['events']>()
  useEffect(() => {
    const read = () => getExecutionDeploymentPlan(true).then(data => setEvents(data.events ?? [])).catch(() => setEvents([]))
    void read()
    const timer = setInterval(read, 3000)
    return () => clearInterval(timer)
  }, [])
  return (
    <Dialog open onOpenChange={close}>
      <DialogContent>
        <DialogHeader><DialogTitle>{i.logs}</DialogTitle><DialogDescription>{i.dialogTitle}</DialogDescription></DialogHeader>
        {events?.length === 0 && <p className="text-sm text-muted-foreground">{i.noLogs}</p>}
        <ol className="max-h-72 space-y-2 overflow-auto text-sm">
          {events?.map(({ phase, at }, index) => (
            <li key={index} className="flex flex-wrap gap-3">
              <time className="text-muted-foreground">{new Date(at).toLocaleString()}</time>
              {i[phase as keyof typeof i] ?? phase}
            </li>
          ))}
        </ol>
      </DialogContent>
    </Dialog>
  )
}
