'use client'

import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { ChevronDown, ChevronUp, Search, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { FIND_CURRENT_HIGHLIGHT, FIND_MATCH_HIGHLIGHT, findMatchOffsets, isFindShortcut } from '@/lib/find-in-page'

export type FindInPageLabels = {
  label: string
  placeholder: string
  previous: string
  next: string
  close: string
  noResults: string
}

type FindInPageProps = {
  containerRef: RefObject<HTMLElement | null>
  labels: FindInPageLabels
}

type TextSegment = { node: Text; start: number; end: number }

const SKIPPED_TAGS = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'SVG', 'TEXTAREA', 'SELECT'])
const BLOCK_TAGS = new Set([
  'ADDRESS', 'ARTICLE', 'ASIDE', 'BLOCKQUOTE', 'DD', 'DETAILS', 'DIALOG', 'DIV', 'DL', 'DT', 'FIELDSET',
  'FIGCAPTION', 'FIGURE', 'FOOTER', 'FORM', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'HEADER', 'HR', 'LI',
  'MAIN', 'NAV', 'OL', 'P', 'PRE', 'SECTION', 'TABLE', 'TBODY', 'TD', 'TFOOT', 'TH', 'THEAD', 'TR', 'UL',
])
const HIGHLIGHT_NAMES = [FIND_MATCH_HIGHLIGHT, FIND_CURRENT_HIGHLIGHT]
const BOUNDARY = '\u0000'
const MAX_SELECTION_PREFILL = 200
const SCROLL_MARGIN = 24

type HighlightWithAdd = Highlight & { add: (range: AbstractRange) => void }

function isSkipped(element: Element): boolean {
  return element.hasAttribute('data-find-ignore') || SKIPPED_TAGS.has(element.tagName)
}

function elementHasBox(element: Element, cache: Map<Element, boolean>): boolean {
  const cached = cache.get(element)
  if (cached !== undefined) return cached
  const style = window.getComputedStyle(element)
  let visible = style.display !== 'none' && style.contentVisibility !== 'hidden'
  if (visible && element.parentElement) visible = elementHasBox(element.parentElement, cache)
  cache.set(element, visible)
  return visible
}

function isRendered(element: HTMLElement, cache: Map<Element, boolean>, boxCache: Map<Element, boolean>): boolean {
  const cached = cache.get(element)
  if (cached !== undefined) return cached
  let visible = true
  const closedDetails = element.closest('details:not([open])')
  if (closedDetails && !element.closest('summary')) visible = false
  if (visible) {
    const style = window.getComputedStyle(element)
    visible = style.visibility !== 'hidden' && style.visibility !== 'collapse' && elementHasBox(element, boxCache)
  }
  cache.set(element, visible)
  return visible
}

function rangeFromOffsets(segments: TextSegment[], start: number, end: number): Range | null {
  let startSegment: TextSegment | undefined
  let endSegment: TextSegment | undefined
  for (const segment of segments) {
    if (!startSegment && start >= segment.start && start < segment.end) startSegment = segment
    if (end > segment.start && end <= segment.end) {
      endSegment = segment
      if (startSegment) break
    }
    if (segment.start > end) break
  }
  if (!startSegment || !endSegment) return null
  const range = document.createRange()
  range.setStart(startSegment.node, start - startSegment.start)
  range.setEnd(endSegment.node, end - endSegment.start)
  return range
}

/**
 * Collect rendered text as one searchable string while keeping block-level
 * boundaries. Matches can span inline nodes (for example <strong> or <code>)
 * but never two paragraphs, so rebuilding DOM ranges cannot cross blocks.
 */
function collectFindRanges(container: HTMLElement, query: string): Range[] {
  for (const detail of container.querySelectorAll<HTMLDetailsElement>('details:not([open])')) {
    if (!isSkipped(detail) && findMatchOffsets(detail.textContent || '', query).length > 0) detail.open = true
  }

  const segments: TextSegment[] = []
  const visibilityCache = new Map<Element, boolean>()
  const boxCache = new Map<Element, boolean>()
  let combined = ''
  const addBoundary = () => {
    if (combined && !combined.endsWith(BOUNDARY)) combined += BOUNDARY
  }
  const visit = (node: Node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const text = node.nodeValue
      if (!text) return
      const parent = node.parentElement
      if (!parent || isSkipped(parent) || !isRendered(parent, visibilityCache, boxCache)) return
      segments.push({ node: node as Text, start: combined.length, end: combined.length + text.length })
      combined += text
      return
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return
    const element = node as HTMLElement
    if (isSkipped(element) || !isRendered(element, visibilityCache, boxCache)) return
    const isBlock = BLOCK_TAGS.has(element.tagName)
    if (isBlock) addBoundary()
    for (let child = element.firstChild; child; child = child.nextSibling) visit(child)
    if (isBlock) addBoundary()
  }
  visit(container)
  if (!combined) return []

  const ranges: Range[] = []
  for (const match of findMatchOffsets(combined, query)) {
    const range = rangeFromOffsets(segments, match.start, match.end)
    if (range) ranges.push(range)
  }
  return ranges
}

function highlightRegistry(): Map<string, Highlight> | null {
  if (typeof CSS === 'undefined' || !CSS.highlights) return null
  return CSS.highlights as unknown as Map<string, Highlight>
}

function clearFindHighlights() {
  const registry = highlightRegistry()
  if (!registry) return
  for (const name of HIGHLIGHT_NAMES) registry.delete(name)
}

function paintFindHighlights(ranges: Range[], current: number): boolean {
  const registry = highlightRegistry()
  if (!registry || typeof Highlight === 'undefined') return false
  if (!ranges.length) {
    clearFindHighlights()
    return true
  }
  try {
    const all = new Highlight() as HighlightWithAdd
    for (const range of ranges) all.add(range)
    all.priority = 0
    const currentHighlight = new Highlight() as HighlightWithAdd
    if (ranges[current]) currentHighlight.add(ranges[current])
    currentHighlight.priority = 1
    registry.set(FIND_MATCH_HIGHLIGHT, all)
    if (ranges[current]) registry.set(FIND_CURRENT_HIGHLIGHT, currentHighlight)
    else registry.delete(FIND_CURRENT_HIGHLIGHT)
    return true
  } catch {
    return false
  }
}

function clearFallbackSelection(flag: { current: boolean }) {
  if (!flag.current) return
  window.getSelection()?.removeAllRanges()
  flag.current = false
}

function selectRangeAsFallback(range: Range | undefined, flag: { current: boolean }) {
  const selection = window.getSelection()
  if (!range || !selection) {
    clearFallbackSelection(flag)
    return
  }
  selection.removeAllRanges()
  selection.addRange(range)
  flag.current = true
}

function scrollableAncestors(range: Range): HTMLElement[] {
  const start = range.startContainer
  const startElement = start.nodeType === Node.ELEMENT_NODE ? (start as Element) : start.parentElement
  const ancestors: HTMLElement[] = []
  let node = startElement instanceof HTMLElement ? startElement : startElement?.parentElement ?? null
  while (node) {
    const style = window.getComputedStyle(node)
    if (/(auto|scroll)/.test(style.overflowY) || /(auto|scroll)/.test(style.overflowX)) ancestors.push(node)
    node = node.parentElement
  }
  return ancestors
}

function scrollRangeIntoView(range: Range) {
  const initial = range.getBoundingClientRect()
  if (!initial || (initial.width === 0 && initial.height === 0)) return
  const hosts = scrollableAncestors(range)
  for (const host of hosts) {
    const rect = range.getBoundingClientRect()
    const hostRect = host.getBoundingClientRect()
    const style = window.getComputedStyle(host)
    if (/(auto|scroll)/.test(style.overflowY) && (rect.top < hostRect.top + SCROLL_MARGIN || rect.bottom > hostRect.bottom - SCROLL_MARGIN)) {
      host.scrollTop += rect.top + rect.height / 2 - (hostRect.top + hostRect.height / 2)
    }
    if (/(auto|scroll)/.test(style.overflowX) && (rect.left < hostRect.left + SCROLL_MARGIN || rect.right > hostRect.right - SCROLL_MARGIN)) {
      host.scrollLeft += rect.left + rect.width / 2 - (hostRect.left + hostRect.width / 2)
    }
  }
  if (!hosts.length && (initial.top < 0 || initial.bottom > window.innerHeight)) {
    window.scrollBy({ top: initial.top + initial.height / 2 - window.innerHeight / 2, behavior: 'auto' })
  }
}

function findScrollHost(element: Element): HTMLElement | null {
  let node = element.parentElement
  while (node) {
    if (/(auto|scroll)/.test(window.getComputedStyle(node).overflowY)) return node
    node = node.parentElement
  }
  return null
}

function measureBarTop(element: Element | null): number {
  if (!element) return 12
  const host = findScrollHost(element)
  const top = host ? host.getBoundingClientRect().top : 0
  return Math.max(8, Math.round(top) + 12)
}

export function FindInPage({ containerRef, labels }: FindInPageProps) {
  const [desktop, setDesktop] = useState(false)
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const [total, setTotal] = useState(0)
  const [searchedQuery, setSearchedQuery] = useState('')
  const [tick, setTick] = useState(0)
  const [barTop, setBarTop] = useState(12)
  const inputRef = useRef<HTMLInputElement>(null)
  const barRef = useRef<HTMLDivElement>(null)
  const matchesRef = useRef<Range[]>([])
  const activeRef = useRef(0)
  const previousQueryRef = useRef('')
  const fallbackSelectionRef = useRef(false)
  const restoreFocusRef = useRef<HTMLElement | null>(null)

  useEffect(() => {
    const root = document.documentElement
    const sync = () => setDesktop(root.classList.contains('heph-desktop'))
    sync()
    const observer = new MutationObserver(sync)
    observer.observe(root, { attributes: true, attributeFilter: ['class'] })
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    if (!open) return
    const frame = requestAnimationFrame(() => {
      inputRef.current?.focus()
      inputRef.current?.select()
    })
    return () => cancelAnimationFrame(frame)
  }, [open])

  useEffect(() => {
    if (!open) return
    const container = containerRef.current
    if (!container) return
    const host = findScrollHost(container)
    const update = () => {
      setBarTop(measureBarTop(container))
    }
    update()
    window.addEventListener('resize', update)
    const observer = host ? new ResizeObserver(update) : null
    if (host && observer) observer.observe(host)
    return () => {
      window.removeEventListener('resize', update)
      observer?.disconnect()
    }
  }, [open, containerRef])

  useEffect(() => {
    if (!desktop) return
    const handleKeyDown = (event: KeyboardEvent) => {
      if (!isFindShortcut(event)) return
      event.preventDefault()
      event.stopPropagation()
      if (!open) {
        const previous = document.activeElement
        if (!(previous instanceof HTMLElement) || !barRef.current?.contains(previous)) {
          restoreFocusRef.current = previous instanceof HTMLElement ? previous : null
        }
      }
      const container = containerRef.current
      setBarTop(measureBarTop(container))
      const selection = window.getSelection()
      const selected = selection && selection.rangeCount > 0 && selection.anchorNode && container?.contains(selection.anchorNode)
        ? selection.toString().trim()
        : ''
      if (selected && selected.length <= MAX_SELECTION_PREFILL && !/[\r\n]/.test(selected)) setQuery(selected)
      setOpen(true)
      requestAnimationFrame(() => {
        inputRef.current?.focus()
        inputRef.current?.select()
      })
    }
    window.addEventListener('keydown', handleKeyDown, { capture: true })
    return () => window.removeEventListener('keydown', handleKeyDown, { capture: true })
  }, [desktop, open, containerRef])

  useEffect(() => {
    if (!desktop || !open) return
    const container = containerRef.current
    if (!container) return
    let frame = 0
    const observer = new MutationObserver(() => {
      if (frame) return
      frame = requestAnimationFrame(() => {
        frame = 0
        setTick(value => value + 1)
      })
    })
    observer.observe(container, { childList: true, characterData: true, subtree: true })
    return () => {
      observer.disconnect()
      if (frame) cancelAnimationFrame(frame)
    }
  }, [desktop, open, containerRef])

  useEffect(() => {
    const container = containerRef.current
    if (!desktop || !open || !container || !query) {
      matchesRef.current = []
      activeRef.current = 0
      if (!query) previousQueryRef.current = ''
      clearFindHighlights()
      clearFallbackSelection(fallbackSelectionRef)
      setSearchedQuery('')
      setTotal(0)
      setActive(0)
      return
    }
    const ranges = collectFindRanges(container, query)
    matchesRef.current = ranges
    const queryChanged = previousQueryRef.current !== query
    previousQueryRef.current = query
    const next = queryChanged ? 0 : Math.min(activeRef.current, Math.max(0, ranges.length - 1))
    activeRef.current = next
    setTotal(ranges.length)
    setActive(next)
    setSearchedQuery(query)
    if (!paintFindHighlights(ranges, next)) {
      selectRangeAsFallback(ranges[next], fallbackSelectionRef)
    } else {
      clearFallbackSelection(fallbackSelectionRef)
    }
    if (ranges[next]) scrollRangeIntoView(ranges[next])
    return () => {
      clearFindHighlights()
      clearFallbackSelection(fallbackSelectionRef)
    }
  }, [desktop, open, query, tick, containerRef])

  const move = useCallback((delta: number) => {
    const ranges = matchesRef.current
    if (!ranges.length) return
    const next = (activeRef.current + delta + ranges.length) % ranges.length
    activeRef.current = next
    setActive(next)
    if (!paintFindHighlights(ranges, next)) selectRangeAsFallback(ranges[next], fallbackSelectionRef)
    else clearFallbackSelection(fallbackSelectionRef)
    if (ranges[next]) scrollRangeIntoView(ranges[next])
  }, [])

  const close = useCallback(() => {
    setOpen(false)
    const restore = restoreFocusRef.current
    restoreFocusRef.current = null
    if (restore?.isConnected) restore.focus({ preventScroll: true })
  }, [])

  if (!open || !desktop || typeof document === 'undefined') return null

  const countLabel = !query || searchedQuery !== query ? '' : total > 0 ? `${active + 1}/${total}` : labels.noResults
  return createPortal(
    <div
      ref={barRef}
      role="search"
      aria-label={labels.label}
      data-find-bar
      data-find-ignore
      className="fixed right-4 z-40 flex h-11 w-[min(420px,calc(100vw-1.5rem))] items-center gap-1 rounded-xl border border-border bg-popover/95 px-2 shadow-lg backdrop-blur-md"
      style={{ top: barTop }}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.preventDefault()
          event.stopPropagation()
          close()
        }
      }}
    >
      <Search aria-hidden="true" className="ml-1 h-4 w-4 shrink-0 text-muted-foreground" />
      <Input
        ref={inputRef}
        value={query}
        onChange={event => setQuery(event.target.value)}
        placeholder={labels.placeholder}
        aria-label={labels.label}
        autoComplete="off"
        spellCheck={false}
        className="h-8 min-w-0 flex-1 border-0 bg-transparent px-1 text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
        onKeyDown={(event) => {
          if (event.key === 'Enter') {
            event.preventDefault()
            move(event.shiftKey ? -1 : 1)
          }
        }}
      />
      <span role="status" aria-live="polite" className="min-w-[4.5rem] shrink-0 whitespace-nowrap text-right text-xs tabular-nums text-muted-foreground">{countLabel}</span>
      <div className="flex shrink-0 items-center gap-0.5">
        <Button type="button" variant="ghost" size="icon-sm" className="h-8 w-8" disabled={total === 0} aria-label={labels.previous} onMouseDown={event => event.preventDefault()} onClick={() => move(-1)}>
          <ChevronUp className="h-4 w-4" />
        </Button>
        <Button type="button" variant="ghost" size="icon-sm" className="h-8 w-8" disabled={total === 0} aria-label={labels.next} onMouseDown={event => event.preventDefault()} onClick={() => move(1)}>
          <ChevronDown className="h-4 w-4" />
        </Button>
        <Button type="button" variant="ghost" size="icon-sm" className="h-8 w-8" aria-label={labels.close} onMouseDown={event => event.preventDefault()} onClick={close}>
          <X className="h-4 w-4" />
        </Button>
      </div>
    </div>,
    document.body,
  )
}
