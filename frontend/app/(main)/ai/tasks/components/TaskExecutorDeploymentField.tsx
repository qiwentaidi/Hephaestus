'use client'

import { useEffect, useState } from 'react'
import { Laptop, Shield } from 'lucide-react'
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
    if (open) return
    let cancelled = false
    let timer: ReturnType<typeof setTimeout>
    const load = () => void Promise.all([
      getExecutionConfig(),
      getExecutionDeploymentPlan().catch(() => null),
    ]).then(([nextConfig, nextPlan]) => {
      if (cancelled) return
      setConfig(nextConfig)
      setPlan(nextPlan)
      if (nextPlan?.phase) timer = setTimeout(load, 3000)
    }).catch(() => {
      // The task form remains usable if execution settings cannot be loaded.
    })
    load()
    return () => {
      clearTimeout(timer)
      cancelled = true
    }
  }, [open])

  if (!config) return null

  const isolated = config.effectiveMode === 'isolated'
  const canDeploy = !config.executorUrl && !!plan?.available
  const deploymentMode: ExecutionMode = config.mode === 'local' ? 'auto' : config.mode
  const StateIcon = isolated ? Shield : Laptop
  const stateLabel = isolated
    ? config.executorUrl
      ? i18n.effective.isolated
      : i18n.effective.isolatedUnconfigured
    : i18n.effective.local
  const stateDescription = isolated ? i18n.modes.isolated.description : i18n.modes.local.description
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
            {plan?.phase ? i18n.deploy.progress : i18n.deploy.generate}
          </Button>
        )}
      </div>
      {plan?.available && open && (
        <ExecutionDeploymentDialog
          resume={plan}
          onClose={() => setOpen(false)}
          mode={deploymentMode}
          onConfigSaved={setConfig}
        />
      )}
      {!config.executorUrl && plan?.reason === 'permission' && (
        <p className="text-xs leading-relaxed text-muted-foreground">{i18n.deploy.unavailablePermission}</p>
      )}
    </div>
  )
}
