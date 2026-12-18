'use client'

import { useEffect, useState } from 'react'
import { Info, Laptop, Shield } from 'lucide-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { ExecutionDeploymentDialog } from '@/app/(main)/settings/components/ExecutionDeploymentDialog'
import {
  getExecutionConfig,
  getExecutionDeploymentPlan,
  type ExecutionConfig,
  type ExecutionDeploymentPlan,
  type ExecutionMode,
} from '@/lib/api/execution'
import { useI18n } from '@/lib/i18n'
import { cn } from '@/lib/utils'

export function TaskExecutorDeploymentField() {
  const { t } = useI18n()
  const i18n = t.executionEnvironment
  const [config, setConfig] = useState<ExecutionConfig | null>(null)
  const [plan, setPlan] = useState<ExecutionDeploymentPlan | null>(null)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    let cancelled = false
    void Promise.all([
      getExecutionConfig(),
      getExecutionDeploymentPlan().catch(() => null),
    ]).then(([nextConfig, nextPlan]) => {
      if (cancelled) return
      setConfig(nextConfig)
      setPlan(nextPlan)
    }).catch(() => {
      // The task form remains usable if execution settings cannot be loaded.
    })
    return () => {
      cancelled = true
    }
  }, [])

  if (!config) return null

  const isolated = config.effectiveMode === 'isolated'
  const generatedEndpoint = !!plan?.executorUrl &&
    config.executorUrl === plan.executorUrl &&
    config.executorAuth === plan.executorAuth
  const canDeploy = !config.envOverride && !config.executorUrl && !!plan?.available
  const canShowCommand = generatedEndpoint && config.effectiveMode === 'isolated'
  const deploymentMode: ExecutionMode = config.mode === 'local' ? 'auto' : config.mode
  const StateIcon = isolated ? Shield : Laptop
  const stateLabel = isolated
    ? config.executorUrl
      ? i18n.effective.isolated
      : i18n.effective.isolatedUnconfigured
    : i18n.effective.local
  const stateDescription = isolated ? i18n.modes.isolated.description : i18n.modes.local.description
  const unavailableMessage =
    plan?.reason === 'docker_unavailable'
      ? i18n.deploy.unavailableDocker
      : plan?.reason === 'container'
        ? i18n.deploy.unavailableContainer
        : plan?.reason === 'desktop'
          ? i18n.deploy.unavailableDesktop
          : plan?.reason === 'not_linux'
            ? i18n.deploy.unavailableNotLinux
            : i18n.deploy.unavailable

  return (
    <div className="space-y-2">
      <Label>{i18n.executorLabel}</Label>
      <div
        className={cn(
          'flex items-center gap-3 rounded-md border border-border/70 px-3 py-2.5',
          isolated ? 'bg-background' : 'bg-muted/20',
        )}
      >
        <span
          className={cn(
            'flex size-7 shrink-0 items-center justify-center rounded-md',
            isolated ? 'bg-primary/10 text-primary' : 'bg-muted text-muted-foreground',
          )}
        >
          <StateIcon className="size-4" aria-hidden="true" />
        </span>
        <div className="min-w-0 flex-1 space-y-0.5">
          <p className="text-sm font-medium">{stateLabel}</p>
          <p className="text-xs leading-relaxed text-muted-foreground">{stateDescription}</p>
        </div>
        {canDeploy && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 shrink-0 px-2.5 text-xs"
            disabled={open}
            onClick={() => setOpen(true)}
          >
            {i18n.deploy.generate}
          </Button>
        )}
        {!canDeploy && canShowCommand && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-7 shrink-0 px-2.5 text-xs text-primary hover:bg-primary/10 hover:text-primary"
            disabled={open}
            onClick={() => setOpen(true)}
          >
            {i18n.deploy.showCommand}
          </Button>
        )}
      </div>
      <Alert className="border-amber-500/30 bg-amber-500/10 py-2.5 text-amber-700 [&>svg]:text-current dark:text-amber-300">
        <Info className="size-4" />
        <AlertDescription className="text-xs leading-relaxed text-amber-700/90 dark:text-amber-300/90">
          {i18n.deploy.conditions}
        </AlertDescription>
      </Alert>
      {!config.executorUrl && !config.envOverride && plan && !plan.available &&
        plan.reason !== 'desktop' && plan.reason !== 'not_linux' && (
        <p className="flex items-start gap-1.5 text-xs leading-relaxed text-muted-foreground">
          <Info className="mt-0.5 size-3.5 shrink-0" />
          {unavailableMessage}
        </p>
      )}
      {plan?.available && open && (
        <ExecutionDeploymentDialog
          open={open}
          onOpenChange={setOpen}
          plan={plan}
          mode={deploymentMode}
          config={config}
          onConfigSaved={setConfig}
        />
      )}
    </div>
  )
}
