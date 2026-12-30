'use client'

import { useRouter } from 'next/navigation'
import { type ReactNode, useCallback, useEffect, useMemo, useState, type FocusEvent as ReactFocusEvent, type MouseEvent as ReactMouseEvent } from 'react'
import { createPortal } from 'react-dom'
import { useAIReferenceLinks } from '@/lib/ai-references'
import { findingDetailHref } from '@/lib/finding-detail'
import { useI18n } from '@/lib/i18n'
import { renderMarkdownHTML, type MarkdownReferenceLink, type MarkdownRenderOptions } from '@/lib/markdown'
import { projectExplorationHref } from '@/lib/project-exploration'
import { cn } from '@/lib/utils'

interface ReferenceTip {
  kind: 'finding' | 'fact'
  title: string
  x: number
  y: number
  placement: 'top' | 'bottom'
}

export interface MarkdownContentProps {
  content: string
  /** Project scope for resolving task-node references to project findings/facts. */
  projectId?: string
  /** Where "back" from a finding report should return while reading this content. */
  returnHref?: string
  renderCitation?: (index: number) => ReactNode
  options?: MarkdownRenderOptions
  className?: string
  messageQuote?: string
  onMouseEnter?: () => void
  onContentClick?: (event: ReactMouseEvent<HTMLDivElement>) => void
}

const referenceLinkClasses = [
  '[&_a[data-ai-ref]]:cursor-pointer [&_a[data-ai-ref]]:font-medium [&_a[data-ai-ref]]:text-primary',
  '[&_a[data-ai-ref]]:underline [&_a[data-ai-ref]]:decoration-1 [&_a[data-ai-ref]]:underline-offset-[3px]',
  'hover:[&_a[data-ai-ref]]:decoration-2',
].join(' ')

export function MarkdownContent({ renderCitation, content, projectId, returnHref, options, className, messageQuote, onMouseEnter, onContentClick }: MarkdownContentProps) {
  const router = useRouter()
  const { t } = useI18n()
  const l = t.aiWorkbench
  const resolved = useAIReferenceLinks(content, projectId)
  const references = useMemo(() => {
    const links: Record<string, MarkdownReferenceLink> = {}
    for (const [key, reference] of Object.entries(resolved)) {
      if (reference.status !== 'resolved') continue
      if (reference.kind === 'finding' && reference.findingId) {
        links[key] = { href: findingDetailHref(reference.findingId, returnHref), title: reference.title }
      } else if (reference.kind === 'fact' && reference.factKey && projectId) {
        links[key] = { href: projectExplorationHref(projectId, 'evidence', `fact:${reference.factKey}`), title: reference.title }
      }
    }
    return links
  }, [projectId, resolved, returnHref])
  const renderOptions = useMemo<MarkdownRenderOptions>(() => ({ ...options, references }), [options, references])
  const html = useMemo(() => renderMarkdownHTML(content, renderOptions), [content, renderOptions])
  // Keep the HTML node stable while React manages the interactive citation portals.
  const markup = useMemo(() => ({ __html: html }), [html])
  const [slots, setSlots] = useState<HTMLElement[]>([])
  const captureSlots = useCallback((root: HTMLDivElement | null) => {
    if (root) setSlots(html.includes('data-citation-slot') ? Array.from(root.querySelectorAll<HTMLElement>('[data-citation-slot]')) : [])
  }, [html])
  const [tip, setTip] = useState<ReferenceTip | null>(null)
  const hideTip = () => setTip(null)

  useEffect(() => {
    const hide = () => setTip(null)
    window.addEventListener('scroll', hide, true)
    window.addEventListener('resize', hide)
    return () => {
      window.removeEventListener('scroll', hide, true)
      window.removeEventListener('resize', hide)
    }
  }, [])

  const referenceAnchor = (target: EventTarget | null) => {
    if (!(target instanceof Element)) return null
    return target.closest<HTMLAnchorElement>('a[data-ai-ref]')
  }

  const showTip = (anchor: HTMLAnchorElement) => {
    const rect = anchor.getBoundingClientRect()
    if (!rect.width && !rect.height) return
    const kind = anchor.getAttribute('data-ai-ref-kind') === 'fact' ? 'fact' : 'finding'
    const title = (anchor.getAttribute('data-ai-ref-title') || anchor.textContent || '').trim()
    const width = Math.min(320, window.innerWidth - 24)
    const center = rect.left + rect.width / 2
    const left = Math.min(Math.max(12, center - width / 2), Math.max(12, window.innerWidth - width - 12))
    const spaceAbove = rect.top - 12
    const spaceBelow = window.innerHeight - rect.bottom - 12
    const placement = spaceAbove >= 140 || spaceAbove >= spaceBelow ? 'top' : 'bottom'
    setTip({ kind, title, x: left, y: placement === 'top' ? rect.top - 10 : rect.bottom + 10, placement })
  }

  const handleMouseOver = (event: ReactMouseEvent<HTMLDivElement>) => {
    const anchor = referenceAnchor(event.target)
    if (anchor) showTip(anchor)
  }
  const handleFocus = (event: ReactFocusEvent<HTMLDivElement>) => {
    const anchor = referenceAnchor(event.target)
    if (anchor) showTip(anchor)
  }
  const handleClick = (event: ReactMouseEvent<HTMLDivElement>) => {
    const anchor = referenceAnchor(event.target)
    if (anchor && event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) {
      const href = anchor.getAttribute('href')
      if (href) {
        event.preventDefault()
        hideTip()
        router.push(href)
      }
    }
    onContentClick?.(event)
  }

  const tooltip = tip && typeof document !== 'undefined' ? createPortal(
    <div
      role="tooltip"
      className="pointer-events-none fixed z-[100] w-[320px] max-w-[calc(100vw-24px)] rounded-[10px] border border-border bg-card px-3.5 py-3 text-xs leading-5 text-foreground shadow-xl"
      style={{ left: tip.x, top: tip.y, transform: tip.placement === 'top' ? 'translateY(-100%)' : undefined }}
    >
      <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
        <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', tip.kind === 'fact' ? 'bg-blue-500' : 'bg-destructive')} aria-hidden="true" />
        {tip.kind === 'fact' ? l.referenceFact : l.referenceFinding}
      </div>
      {tip.title ? <div className="mt-1 break-words text-[13px] font-medium leading-5 text-foreground">{tip.title}</div> : null}
      <div className="mt-1.5 text-[11px] text-muted-foreground">{tip.kind === 'fact' ? l.referenceLocateFact : l.referenceOpenFinding}</div>
    </div>,
    document.body,
  ) : null

  return <>
    <div
      data-ai-message-quote={messageQuote}
      className={cn(referenceLinkClasses, className)}
      onMouseEnter={onMouseEnter}
      onMouseOver={handleMouseOver}
      onMouseOut={hideTip}
      onFocus={handleFocus}
      onBlur={hideTip}
      onClick={handleClick}
      ref={renderCitation ? captureSlots : undefined}
      dangerouslySetInnerHTML={markup}
    />
    {renderCitation && slots.map(slot => createPortal(renderCitation(Number(slot.dataset.citationSlot)), slot, slot.dataset.citationSlot))}
    {tooltip}
  </>
}
