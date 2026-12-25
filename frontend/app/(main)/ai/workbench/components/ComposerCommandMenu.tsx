'use client'

import { forwardRef, useEffect, useImperativeHandle, useRef, useState, type KeyboardEvent } from 'react'
import { FileCode, FolderSearch, Globe, Goal, KeyRound, Layers, Network, Server, Wrench } from 'lucide-react'
import { referenceTargets } from '../reference-targets'
import { getScanTypeLabel } from '@/app/(main)/scan/vuln-scan/history/labels'
import { useI18n } from '@/lib/i18n'
import { listReferenceTasks, type ReferenceTask } from '@/lib/api/ai-asset-references'
import type { GoalModeAction } from '@/lib/ai-goal-mode'
import { mcpToolTitle, mcpToolSummary, type CallableMCPTool } from '@/lib/api/ai-mcp-tools'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Command, CommandList, CommandItem } from '@/components/ui/command'

const taskIcons: Record<string, typeof Globe> = {
  webscan: Globe, combination: Layers, subdomain: Network, portscan: Server,
  dirscan: FolderSearch, jsscan: FileCode, crack: KeyRound,
}

export type ComposerCommand = { kind: '@' | '/'; query: string; start: number; end: number }
export function composerCommandAt(value: string, cursor: number): ComposerCommand | null {
  const match = value.slice(0, cursor).match(/(?:^|\s)([@/])([^\s@/]*)$/)
  if (!match) return null
  return { kind: match[1] as '@' | '/', query: match[2], start: cursor - match[2].length - 1, end: cursor }
}
export type ComposerCommandMenuHandle = { handleKey: (event: KeyboardEvent<HTMLTextAreaElement>) => boolean }

export const ComposerCommandMenu = forwardRef<ComposerCommandMenuHandle, {
  command: ComposerCommand
  onMode: (mode: GoalModeAction) => void
  onTask: (task: ReferenceTask) => void
  tools: CallableMCPTool[] | null
  toolError: string
  onTool: (tool: CallableMCPTool) => void
  onReloadTools: () => void
  onDismiss: () => void
}>(function ComposerCommandMenu({ command, onMode, onTask, tools, toolError, onTool, onReloadTools, onDismiss }, ref) {
  const { t, language } = useI18n()
  const zh = language === 'zh'
  const labels = t.mcpConnections.capabilityLabels
  const mcpCopy = t.mcpComposer
  const [index, setIndex] = useState(0)
  const [page, setPage] = useState(1)
  const [retry, setRetry] = useState(0)
  const key = `${command.query}:${page}:${retry}`
  const [result, setResult] = useState<{ key: string; tasks: ReferenceTask[]; total: number; error?: string } | null>(null)
  const list = useRef<HTMLDivElement>(null)
  const loading = command.kind === '@' && result?.key !== key
  useEffect(() => {
    if (command.kind !== '@') return
    const controller = new AbortController()
    const timer = setTimeout(() => {
      void listReferenceTasks(command.query, page, controller.signal).then((data) => {
        if (!controller.signal.aborted) setResult({ key, ...data })
      }).catch((error: Error) => { if (!controller.signal.aborted) setResult({ key, tasks: [], total: 0, error: error.message }) })
    }, 150)
    return () => { clearTimeout(timer); controller.abort() }
  }, [command.kind, command.query, page, key])
  const needle = command.query.toLowerCase()
  const showGoal = 'goal 目标 计划'.includes(needle)
  const commands: { title: string; tool?: CallableMCPTool }[] = []
  if (command.kind === '/') {
    if (showGoal) commands.push({ title: zh ? '目标' : 'Goal' })
    for (const tool of tools || []) {
      const title = mcpToolTitle(tool, labels) || tool.name
      if (!needle || needle === 'mcp' || `${title} ${mcpToolSummary(tool, labels)} ${tool.name} ${tool.displayName} ${tool.sourceName || ''}`.toLowerCase().includes(needle)) {
        commands.push({ title, tool })
      }
    }
  }
  const tasks = !loading && !result?.error ? result?.tasks || [] : []
  const count = command.kind === '/' ? commands.length : tasks.length
  const active = Math.min(index, Math.max(0, count - 1))
  const choose = (i: number) => {
    if (command.kind === '@') { if (tasks[i]) onTask(tasks[i]); return }
    const entry = commands[i]
    if (entry?.tool) onTool(entry.tool)
    else if (entry) onMode('start')
  }
  useEffect(() => {
    const container = list.current
    const selected = container?.querySelector<HTMLElement>('[aria-selected="true"]')
    if (!container || !selected) return
    const sticky = container.querySelector<HTMLElement>('[data-composer-command-sticky]')
    if (sticky === selected) {
      container.scrollTop = 0
      return
    }
    // Scroll only the list: scrollIntoView also moves the conversation and
    // ignores the sticky goal row, leaving the selection hidden behind it.
    const listRect = container.getBoundingClientRect()
    const selectedRect = selected.getBoundingClientRect()
    const stickyHeight = sticky?.getBoundingClientRect().height ?? 0
    if (selectedRect.top < listRect.top + stickyHeight) {
      container.scrollTop -= listRect.top + stickyHeight - selectedRect.top
    } else if (selectedRect.bottom > listRect.bottom) {
      container.scrollTop += selectedRect.bottom - listRect.bottom
    }
  }, [active, count])
  useEffect(() => { if (list.current) list.current.scrollTop = 0 }, [page])
  useImperativeHandle(ref, () => ({ handleKey(event) {
    if (event.key === 'Escape') { event.preventDefault(); onDismiss(); return true }
    if (['ArrowUp', 'ArrowDown', 'Enter', 'Tab'].includes(event.key)) {
      event.preventDefault()
      if (event.key === 'Enter' || event.key === 'Tab') { if (count) choose(active) }
      else if (count) setIndex((active + (event.key === 'ArrowDown' ? 1 : -1) + count) % count)
      return true
    }
    return false
  } }))
  const rowProps = (i: number) => ({
    value: String(i),
    onMouseDown: (event: React.MouseEvent) => event.preventDefault(),
    onMouseEnter: () => setIndex(i),
    onSelect: () => choose(i),
  })
  const rowStyle = 'w-full cursor-pointer gap-2.5 rounded-lg px-3 text-left text-sm data-[selected=true]:bg-[color-mix(in_oklab,var(--primary)_15%,var(--popover))] data-[selected=true]:text-foreground'
  return <div data-slot="composer-command-menu" className="overflow-hidden rounded-2xl border border-border bg-popover p-1.5 text-popover-foreground shadow-xl">
    <div className="flex items-center justify-between px-3 py-1.5 text-xs text-muted-foreground">
      <span>{command.kind === '@' ? (zh ? '引用任务' : 'Reference task') : (zh ? '命令与工具' : 'Commands and tools')}</span>
      <span className="hidden sm:inline">{zh ? '↑ ↓ 选择　Enter 确认　Esc 关闭' : '↑ ↓ Navigate · Enter Select · Esc Close'}</span>
    </div>
    <Command shouldFilter={false} value={String(active)} onValueChange={(value) => { if (value !== '') setIndex(Number(value)) }} label={zh ? '输入命令' : 'Input commands'}>
    <CommandList id="ai-composer-command-list" ref={list} className="max-h-[min(20rem,38dvh)] overflow-y-auto overscroll-contain">
      {command.kind === '/' ? <>
        {commands.map(({ title, tool }, i) => {
          const Icon = tool ? Wrench : Goal
          return <CommandItem key={tool ? `tool:${tool.name}` : 'goal'} data-tool-name={tool?.name} data-composer-command-sticky={!tool ? '' : undefined} {...rowProps(i)}
            className={cn(rowStyle, 'h-9 py-0', !tool && 'sticky top-0 z-10 bg-popover')}>
            <Icon aria-hidden="true" className="size-4 text-muted-foreground" />
            <span className="truncate font-medium" title={tool && tool.name !== title ? tool.name : title}>{title}</span>
          </CommandItem>
        })}
        {toolError ? <div role="alert" className="px-3 py-3 text-sm">{mcpCopy.loadFailed}<p className="mt-1 text-xs text-muted-foreground">{toolError}</p><Button type="button" variant="ghost" size="sm" className="mt-2" onMouseDown={(event) => event.preventDefault()} onClick={onReloadTools}>{t.aiWorkbench.retry}</Button></div>
          : !tools ? <p role="status" className="px-3 py-3 text-sm text-muted-foreground">{mcpCopy.loading}</p>
          : !count ? <p className="px-3 py-3 text-sm text-muted-foreground">{tools.length ? mcpCopy.noMatches : mcpCopy.empty}</p> : null}
      </> : loading ? <p role="status" className="px-3 py-4 text-sm text-muted-foreground">{zh ? '正在读取任务…' : 'Loading tasks…'}</p> : result?.error ? <div role="alert" className="px-3 py-4 text-sm">{result.error}<Button type="button" variant="ghost" size="sm" className="ml-3" onMouseDown={(event) => event.preventDefault()} onClick={() => setRetry(retry + 1)}>{zh ? '重试' : 'Retry'}</Button></div> : !count ? <p className="px-3 py-4 text-sm text-muted-foreground">{zh ? '没有匹配项，继续输入搜索或按 Esc 关闭' : 'No matches. Keep typing or press Esc.'}</p> : tasks.map((task, i) => {
        const Icon = taskIcons[task.scanType] || Layers
        const { preview, count: targetCount } = referenceTargets(task.targets, language)
        return <CommandItem key={`${task.id}:${task.version}`} {...rowProps(i)} className={cn(rowStyle, 'py-2')}>
          <Icon aria-hidden="true" className="size-4 text-muted-foreground" />
          <span className="min-w-0 flex-1">
            <span className="block truncate font-medium">{task.name || task.id}</span>
            <span className="flex gap-1 text-xs text-muted-foreground">
              <span className="truncate" title={preview}>{preview || task.id}</span>
              {targetCount && <span className="shrink-0">{targetCount}</span>}
            </span>
          </span>
          <span className="shrink-0 text-xs text-muted-foreground">{getScanTypeLabel(t, task.scanType)}</span>
        </CommandItem>
      })}
    </CommandList></Command>
    {command.kind === '@' && result && result.total > 20 ? <div className="flex justify-between px-3 py-2 text-xs text-muted-foreground"><Button type="button" variant="ghost" size="sm" disabled={page === 1 || loading} onMouseDown={(event) => event.preventDefault()} onClick={() => { setPage(page - 1); setIndex(0) }}>{zh ? '上一页' : 'Previous'}</Button><span>{page} / {Math.ceil(result.total / 20)}</span><Button type="button" variant="ghost" size="sm" disabled={page * 20 >= result.total || loading} onMouseDown={(event) => event.preventDefault()} onClick={() => { setPage(page + 1); setIndex(0) }}>{zh ? '下一页' : 'Next'}</Button></div> : null}
  </div>
})
