'use client'

import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { ArrowUpRight, ChevronLeft, ChevronRight, Maximize2, Minimize2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { useI18n } from '@/lib/i18n'
import { cn } from '@/lib/utils'
import { ExecutionEvidence } from './ExecutionEvidence'
import { citationLayout, type Citation, type WebSource } from '../evidence-citations'
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { resolveSourceIcons } from '@/lib/api/ai-workbench'
import { getApiBaseURL } from '@/lib/env'

function Pager({ index, count, select }: { index: number; count: number; select: (index: number) => void }) {
  const zh = useI18n().language === 'zh'
  if (count < 2) return null
  return <div className="flex shrink-0 items-center gap-1 text-xs tabular-nums text-muted-foreground">
    <Button variant="ghost" size="icon" className="size-7" aria-label={zh ? '上一条证据' : 'Previous evidence'} disabled={!index} onClick={() => select(index - 1)}><ChevronLeft /></Button>
    {index + 1} / {count}
    <Button variant="ghost" size="icon" className="size-7" aria-label={zh ? '下一条证据' : 'Next evidence'} disabled={index === count - 1} onClick={() => select(index + 1)}><ChevronRight /></Button>
  </div>
}

function WebCitation({ source }: { source: WebSource }) {
  const { title, summary, host, href } = source
  const showLabel = title !== host && title !== href && !/^\d+$/.test(title)
  return <>
    {showLabel && title}
    <HoverCard openDelay={180} closeDelay={140}>
      <HoverCardTrigger asChild>
        <a href={href} target="_blank" rel="noopener noreferrer" aria-label={`${title} · ${host}`}
          className="mx-1 inline-block max-w-[min(15rem,70vw)] truncate rounded-full bg-muted px-2 align-middle text-[11px] font-medium leading-[19px] !text-muted-foreground !no-underline hover:bg-accent hover:!text-foreground focus-visible:ring-2 focus-visible:ring-ring">
          {host}
        </a>
      </HoverCardTrigger>
      <HoverCardContent side="bottom" align="start" collisionPadding={12} className="w-[280px] max-w-[calc(100vw-24px)] space-y-1 rounded-2xl p-4 text-sm leading-5 shadow-lg [overflow-wrap:anywhere]">
        <div className="line-clamp-2 font-medium">{title}</div>
        {summary && <p className="line-clamp-3 text-muted-foreground">{summary}</p>}
        <div className="truncate text-xs text-muted-foreground">{host}</div>
      </HoverCardContent>
    </HoverCard>
  </>
}

function SiteAvatar({ host, file }: { host: string; file?: string }) {
  return <Avatar className="size-5 border border-background bg-background">
    {file && /^[\w-][\w.-]*$/.test(file) && <AvatarImage src={`${getApiBaseURL()}/api/v1/webscan/favicon/${encodeURIComponent(file)}`} alt="" />}
    <AvatarFallback className="text-[10px] font-semibold uppercase text-muted-foreground">{host.replace(/^www\./, '')[0]}</AvatarFallback>
  </Avatar>
}

function WebSources({ links }: { links: WebSource[] }) {
  const zh = useI18n().language === 'zh'
  const sites = [...new Set(links.map(link => link.host))]
  const hosts = sites.slice(0, 100).join('\n')
  const [icons, setIcons] = useState<Record<string, string>>({})
  useEffect(() => {
    const controller = new AbortController()
    resolveSourceIcons(hosts.split('\n'), controller.signal).then(result => {
      if (!controller.signal.aborted) setIcons(result)
    }).catch(() => { /* The initials remain usable without local icons. */ })
    return () => controller.abort()
  }, [hosts])
  const label = zh ? '来源' : 'Sources'
  return <Popover>
    <PopoverTrigger asChild>
      <button type="button" className="my-1 inline-flex items-center gap-2 rounded-md py-1 text-xs text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring">
        <span aria-hidden="true" className="flex -space-x-1.5">
          {sites.slice(0, 3).map(host => <SiteAvatar key={host} host={host} file={icons[host]} />)}
          {sites.length > 3 && <span className="z-10 grid h-5 min-w-5 place-items-center rounded-full border border-background bg-muted px-1 text-[10px]">+{sites.length - 3}</span>}
        </span>
        {label}
      </button>
    </PopoverTrigger>
    <PopoverContent side="top" align="start" collisionPadding={12} aria-label={label} className="max-h-[min(380px,var(--radix-popover-content-available-height))] w-80 max-w-[calc(100vw-24px)] overflow-y-auto rounded-xl p-2">
      {links.map(link => <a key={link.href} href={link.href} target="_blank" rel="noopener noreferrer" className="flex items-center gap-3 rounded-lg p-2 hover:bg-accent focus-visible:bg-accent">
        <SiteAvatar host={link.host} file={icons[link.host]} />
        <span className="min-w-0 flex-1"><span className="block truncate text-sm">{link.title}</span><span className="block truncate text-xs text-muted-foreground">{link.host}</span></span>
        <ArrowUpRight className="size-4 text-muted-foreground" />
      </a>)}
    </PopoverContent>
  </Popover>
}

export function ReplyEvidence({ content, citations, sessionId, children }: {
  content: string
  citations?: Citation[]
  sessionId?: string
  children: (text: string, renderCitation: (index: number) => ReactNode) => ReactNode
}) {
  const { language } = useI18n()
  const zh = language === 'zh'
  const [active, setActive] = useState<{ ids: string[]; index: number } | null>(null)
  const [wide, setWide] = useState(false)
  const { markdown, slots, links } = useMemo(() =>
    citationLayout(content, citations ?? [], typeof window === 'undefined' ? '' : window.location.origin), [content, citations])
  return <>
    {children(markdown, i => {
      const slot = slots[i]
      if (!slot) return null
      if (slot.kind === 'web') return <WebCitation source={slot.source} />
      if (!sessionId) return slot.label
      return <button type="button" aria-haspopup="dialog" onClick={() => setActive({ ids: slot.ids, index: 0 })}
        className="inline cursor-pointer text-left text-inherit underline decoration-muted-foreground/60 underline-offset-[3px] hover:text-primary hover:decoration-current focus-visible:ring-2 focus-visible:ring-ring">
        {slot.label}
      </button>
    })}
    {links.length > 0 && <WebSources links={links} />}
    <Sheet open={!!active} onOpenChange={open => { if (!open) { setActive(null); setWide(false) } }}>
      <SheetContent aria-describedby={undefined} className={cn('w-full gap-0', wide ? 'sm:max-w-[92vw]' : 'sm:max-w-[540px]')}>
        <SheetHeader className="flex-row items-center gap-2 border-b py-3 pr-12">
          <SheetTitle className="mr-auto text-sm">{zh ? '证据详情' : 'Evidence'}</SheetTitle>
          <Pager index={active?.index ?? 0} count={active?.ids.length ?? 0} select={index => active && setActive({ ...active, index })} />
          <Button size="icon" variant="ghost" className="hidden size-7 sm:inline-flex" aria-label={wide ? (zh ? '还原' : 'Restore') : (zh ? '放大' : 'Expand')} onClick={() => setWide(!wide)}>
            {wide ? <Minimize2 /> : <Maximize2 />}
          </Button>
        </SheetHeader>
        {active && sessionId && <div key={active.ids[active.index]} className="min-h-0 overflow-y-auto p-4">
          <ExecutionEvidence conversationId={sessionId} executionId={active.ids[active.index]} language={language} autoLoad tabbed defaultTab="result" />
        </div>}
      </SheetContent>
    </Sheet>
  </>
}
