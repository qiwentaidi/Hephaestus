'use client'

import { ArrowRight, ArrowUpRight, Loader2, X } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { useI18n } from '@/lib/i18n'

// Creating a standalone session inside a project that is still orchestrating
// splits the operator's intent two ways: the controller already steers the run,
// while a fresh standalone session ignores its plan. Ask first, once, and route
// the answer explicitly. Terminal runs never reach this dialog.
export function NewSessionGuardDialog({ busy, onClose, onContinueInController, onCreateTask, onCreateStandalone }: {
  busy: boolean
  onClose: () => void
  onContinueInController: () => void
  onCreateTask: () => void
  onCreateStandalone: () => void
}) {
  const { t } = useI18n()
  const l = t.aiWorkbench
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !busy) onClose() }}>
      <DialogContent className="sm:max-w-md" showCloseButton={false}>
        <div className="flex items-center justify-between gap-3">
          <DialogTitle>{l.newSessionGuardTitle}</DialogTitle>
          <DialogClose asChild>
            <Button type="button" variant="ghost" size="icon" disabled={busy} aria-label={t.common.close} className="-mr-2 h-6 w-6 shrink-0 rounded-md text-muted-foreground hover:text-foreground">
              <X className="h-4 w-4" />
            </Button>
          </DialogClose>
        </div>
        <div className="space-y-2">
          <Button type="button" autoFocus disabled={busy} onClick={onContinueInController} className="h-auto w-full justify-between gap-3 whitespace-normal py-2.5 text-left">
            <span className="space-y-0.5">
              <span className="block text-sm font-medium">{l.newSessionGuardPrimary}</span>
              <span className="block text-xs font-normal opacity-85">{l.newSessionGuardPrimaryHint}</span>
            </span>
            {busy ? <Loader2 className="h-4 w-4 shrink-0 animate-spin" /> : <ArrowRight className="h-4 w-4 shrink-0" />}
          </Button>
          <Button type="button" variant="outline" disabled={busy} onClick={onCreateTask} className="h-auto w-full justify-between gap-3 whitespace-normal py-2.5 text-left">
            <span className="space-y-0.5">
              <span className="block text-sm font-medium">{l.newSessionGuardSecondary}</span>
              <span className="block text-xs font-normal text-muted-foreground">{l.newSessionGuardSecondaryHint}</span>
            </span>
            <ArrowUpRight className="h-4 w-4 shrink-0" />
          </Button>
          <Button type="button" variant="ghost" disabled={busy} onClick={onCreateStandalone} className="h-auto w-full justify-between gap-3 whitespace-normal py-2.5 text-left">
            <span className="space-y-0.5">
              <span className="block text-sm font-medium">{l.newSessionGuardTertiary}</span>
              <span className="block text-xs font-normal text-muted-foreground">{l.newSessionGuardTertiaryHint}</span>
            </span>
            <ArrowRight className="h-4 w-4 shrink-0 text-muted-foreground" />
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
