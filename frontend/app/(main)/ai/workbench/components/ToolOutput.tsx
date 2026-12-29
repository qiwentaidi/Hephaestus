'use client'

import { useState } from 'react'
import { Code2, Copy, Maximize2, SquareTerminal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { useI18n } from '@/lib/i18n'
import { formatToolOutput } from '@/lib/ai-tool-outcome'

export function ToolOutput({ text, terminal, onCopy }: {
  text: string
  terminal: boolean
  onCopy: (content: string) => void
}) {
  const { t } = useI18n()
  const l = t.aiWorkbench
  const [expanded, setExpanded] = useState(false)
  const { content, json } = formatToolOutput(text)
  const title = terminal ? l.terminalOutput : json ? 'JSON' : l.toolOutput
  const Icon = terminal ? SquareTerminal : Code2
  const copy = <Button type="button" size="icon" variant="ghost" className="size-7" aria-label={l.copyOutput} title={l.copyOutput} onClick={() => onCopy(text)}>
    <Copy className="size-3.5" />
  </Button>
  const output = <pre tabIndex={0} aria-label={title} className="overflow-auto overscroll-contain whitespace-pre-wrap break-words [overflow-wrap:anywhere] p-3 font-mono text-xs leading-5 text-foreground"><code>{content}</code></pre>

  return <figure className="min-w-0 overflow-hidden rounded-lg border border-border/70 bg-muted/20">
    <figcaption className="flex items-center gap-2 border-b border-border/60 bg-muted/40 py-1 pl-3 pr-1 text-muted-foreground">
      <Icon className="size-3.5" />
      <span className="mr-auto">{title}</span>
      {copy}
      <Button type="button" size="icon" variant="ghost" className="size-7" title={l.expandOutput} aria-label={l.expandOutput} onClick={() => setExpanded(true)}>
        <Maximize2 className="size-3.5" />
      </Button>
    </figcaption>
    <div className="[&>pre]:max-h-52">{output}</div>
    <Dialog open={expanded} onOpenChange={setExpanded}>
      <DialogContent aria-describedby={undefined} className="flex max-h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl">
        <div className="flex items-center gap-2 border-b py-3 pl-4 pr-12">
          <Icon className="size-4 text-muted-foreground" />
          <DialogTitle className="mr-auto text-sm">{title}</DialogTitle>
          {copy}
        </div>
        {output}
      </DialogContent>
    </Dialog>
  </figure>
}
