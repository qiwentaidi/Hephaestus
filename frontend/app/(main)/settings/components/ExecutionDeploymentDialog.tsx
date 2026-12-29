'use client'

import { useEffect, useState } from 'react'
import { Check, Copy, Loader2, RefreshCw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { copyToClipboard } from '@/lib/clipboard'
import {
  beginExecutionDeployment, getExecutionConfig, getExecutionDeploymentPlan,
  type ExecutionConfig, type ExecutionDeploymentPlan, type ExecutionMode,
} from '@/lib/api/execution'
import { refreshExecutor } from '@/lib/executor-update'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'

interface DeploymentProps {
  mode: ExecutionMode
  onConfigSaved: (config: ExecutionConfig) => void
  onClose: () => void
  resume?: ExecutionDeploymentPlan
}

export function ExecutionDeploymentDialog({ mode, onConfigSaved, onClose, resume }: DeploymentProps) {
  const { t } = useI18n()
  const i = t.executionEnvironment.deploy
  const [plan, setPlan] = useState(resume)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState('')
  const [revision, setRevision] = useState(0)
  const [initialMode] = useState(mode)
  const phase = plan?.phase
  const command = plan?.command

  useEffect(() => {
    let cancelled = false
    let timer: ReturnType<typeof setTimeout>
    const poll = async (generate: boolean) => {
      try {
        const next = generate ? await beginExecutionDeployment(initialMode) : await getExecutionDeploymentPlan(true)
        if (cancelled) return
        setPlan(next)
        setError('')
        if (next.phase === 'connected') {
          const updated = await getExecutionConfig()
          if (cancelled) return
          onConfigSaved(updated)
          void refreshExecutor(false, true)
          toast.success(i.connected)
          return
        }
        if (!next.phase || ['timeout', 'changed', 'failed'].includes(next.phase)) {
          setError(next.phase === 'timeout' ? i.timeout : i.failed)
          return
        }
      } catch (cause) {
        if (cancelled) return
        setError(cause instanceof Error && cause.message === 'busy' ? i.busy : cause instanceof Error && cause.message === 'permission' ? i.unavailablePermission : i.failed)
        if (generate) return
      }
      timer = setTimeout(() => void poll(false), 2200)
    }
    // Let Strict Mode dispose the first render before requesting a ticket.
    timer = setTimeout(() => void poll(revision > 0 || !resume?.phase), 0)
    return () => { cancelled = true; clearTimeout(timer) }
  }, [revision, initialMode, resume, onConfigSaved, i.connected, i.failed, i.busy, i.timeout, i.unavailablePermission])

  const steps = [i.waiting, i.installing, i.verifying, i.connected]
  const current = phase === 'connected' ? 3 : phase === 'verifying' ? 2 : phase === 'installing' ? 1 : 0
  const copy = async () => {
    if (!command) return
    const ok = await copyToClipboard(command)
    setCopied(ok)
    if (ok) toast.success(i.copied)
    else toast.error(i.copyFailed)
  }
  return (
    <Dialog open onOpenChange={open => { if (!open) onClose() }}>
      <DialogContent className="min-w-0 sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{i.dialogTitle}</DialogTitle>
          <DialogDescription>{plan?.container ? i.containerHint : i.dialogDescription}</DialogDescription>
        </DialogHeader>
        {command && <div className="min-w-0 space-y-2">
          <pre aria-label={i.commandLabel} tabIndex={0} className="max-h-40 select-all overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted p-3 text-xs leading-5"><code>{command}</code></pre>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs text-muted-foreground">{i.commandHint}</span>
            <Button size="sm" type="button" onClick={copy}>{copied ? <Check /> : <Copy />}{copied ? i.copied : i.copy}</Button>
          </div>
        </div>}
        <ol aria-live="polite" className="space-y-3 border-t pt-4 text-sm">
          {steps.map((label, index) => (
            <li key={label} className={'flex items-center gap-2 ' + (index > current ? 'text-muted-foreground' : '')}>
              {index < current || current === 3 ? <Check className="size-4 text-primary" />
                : index === current && !error ? <Loader2 className="size-4 animate-spin text-primary" />
                : <span className="mx-0.5 size-3 rounded-full border border-current opacity-40" />}
              {label}
            </li>
          ))}
        </ol>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter>
          {error && <Button type="button" variant="outline" onClick={() => { setPlan(undefined); setCopied(false); setError(''); setRevision(n => n + 1) }}><RefreshCw />{i.regenerate}</Button>}
          <Button type="button" variant="outline" onClick={onClose}>{i.close}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
