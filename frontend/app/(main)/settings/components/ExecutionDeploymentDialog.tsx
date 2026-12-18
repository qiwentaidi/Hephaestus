'use client'

import { useEffect, useState } from 'react'
import { Check, CheckCircle2, Copy, Loader2, RefreshCw, TriangleAlert } from 'lucide-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { copyToClipboard } from '@/lib/clipboard'
import {
  saveExecutionConfig,
  testExecutionConfig,
  type ExecutionAuthMode,
  type ExecutionConfig,
  type ExecutionDeploymentPlan,
  type ExecutionMode,
} from '@/lib/api/execution'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'

type DeploymentStatus = 'idle' | 'waiting' | 'connected' | 'timeout'

interface ExecutionDeploymentDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  plan: ExecutionDeploymentPlan
  mode: ExecutionMode
  config: ExecutionConfig
  onConfigSaved: (config: ExecutionConfig) => void
}

export function ExecutionDeploymentDialog({
  open,
  onOpenChange,
  plan,
  mode,
  config,
  onConfigSaved,
}: ExecutionDeploymentDialogProps) {
  const { t } = useI18n()
  const i18n = t.executionEnvironment.deploy
  const command = plan.command ?? ''
  const executorUrl = plan.executorUrl ?? ''
  const executorAuth: ExecutionAuthMode = plan.executorAuth ?? 'socket-session'
  const configured = !!executorUrl && config.executorUrl === executorUrl && config.executorAuth === executorAuth

  const [saving, setSaving] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState('')
  const [status, setStatus] = useState<DeploymentStatus>('idle')
  const [retry, setRetry] = useState(0)
  const [armed, setArmed] = useState(configured)

  useEffect(() => {
    if (!open || !armed || !executorUrl) return
    let cancelled = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let attempts = 0

    const check = async () => {
      attempts += 1
      try {
        await testExecutionConfig({
          mode,
          executorUrl,
          executorAuth,
          executorToken: '',
        })
      } catch {
        if (cancelled) return
        if (attempts >= 40) {
          setStatus('timeout')
          return
        }
        setStatus('waiting')
        timer = setTimeout(() => void check(), 3000)
        return
      }

      if (cancelled) return
      if (configured) {
        setStatus('connected')
        return
      }

      // Only activate isolation after the executor actually answers. Saving
      // first would make the task form show "isolated" while the endpoint is
      // still unreachable and every AI command would fail.
      setSaving(true)
      try {
        const next = await saveExecutionConfig({
          mode,
          executorUrl,
          executorAuth,
          executorToken: '',
        })
        onConfigSaved(next)
        if (cancelled) return
        setStatus('connected')
        toast.success(i18n.connected)
      } catch (cause) {
        if (cancelled) return
        const message = `${i18n.saveFailed}: ${cause instanceof Error ? cause.message : ''}`
        setError(message)
        setStatus('timeout')
        toast.error(message)
      } finally {
        if (!cancelled) setSaving(false)
      }
    }
    void check()

    return () => {
      cancelled = true
      if (timer) clearTimeout(timer)
    }
  }, [open, armed, configured, executorUrl, executorAuth, mode, retry, onConfigSaved, i18n.connected, i18n.saveFailed])

  const handlePrimary = async () => {
    if (!command) return
    setError('')
    const ok = await copyToClipboard(command)
    setCopied(ok)
    if (ok) {
      toast.success(i18n.copied)
    } else {
      toast.error(i18n.copyFailed)
    }
    if (!armed) setArmed(true)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{i18n.dialogTitle}</DialogTitle>
          <DialogDescription>{i18n.dialogDescription}</DialogDescription>
        </DialogHeader>

        <div className="grid gap-2">
          <Label htmlFor="execution-deployment-command">{i18n.commandLabel}</Label>
          <pre
            id="execution-deployment-command"
            tabIndex={0}
            className="max-h-[min(45vh,28rem)] overflow-auto rounded-md border border-border/70 bg-muted/30 p-3 text-xs leading-relaxed break-normal whitespace-pre font-mono select-all"
          >
            <code>{command}</code>
          </pre>
          <p className="text-xs leading-relaxed text-muted-foreground">{i18n.commandHint}</p>
        </div>

        {(configured || armed) && (
          <div role="status" aria-live="polite" className="flex min-h-8 flex-wrap items-center gap-2 text-sm">
            {status === 'connected' ? (
              <CheckCircle2 className="size-4 shrink-0 text-primary" />
            ) : status === 'waiting' || status === 'idle' ? (
              <Loader2 className="size-4 shrink-0 animate-spin text-muted-foreground" />
            ) : (
              <TriangleAlert className="size-4 shrink-0 text-amber-600 dark:text-amber-400" />
            )}
            <span className={status === 'connected' ? 'text-primary' : 'text-muted-foreground'}>
              {status === 'connected' ? i18n.connected : status === 'timeout' ? i18n.timeout : i18n.waiting}
            </span>
            {status === 'timeout' && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => {
                  setStatus('waiting')
                  setRetry((value) => value + 1)
                }}
              >
                <RefreshCw className="size-3.5" />
                {i18n.recheck}
              </Button>
            )}
          </div>
        )}

        {error && (
          <Alert variant="destructive">
            <TriangleAlert />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
            {i18n.close}
          </Button>
          <Button type="button" onClick={() => void handlePrimary()} disabled={saving || !command || !executorUrl}>
            {saving ? (
              <Loader2 className="size-4 animate-spin" />
            ) : copied ? (
              <Check className="size-4" />
            ) : (
              <Copy className="size-4" />
            )}
            {copied ? i18n.copied : i18n.copy}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
