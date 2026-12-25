'use client'

import { forwardRef, Fragment, useEffect, useImperativeHandle, useRef, useState, type KeyboardEvent } from 'react'
import { ChevronLeft, ChevronRight, FileCode, FolderSearch, Globe, Goal, KeyRound, Layers, Network, Server, Wrench } from 'lucide-react'
import { referenceTargets } from '../reference-targets'
import { getScanTypeLabel } from '@/app/(main)/scan/vuln-scan/history/labels'
import { useI18n } from '@/lib/i18n'
import { listReferenceTasks, type ReferenceTask } from '@/lib/api/ai-asset-references'
import type { GoalModeAction } from '@/lib/ai-goal-mode'
import { mcpToolTitle, mcpToolSummary, type CallableMCPTool } from '@/lib/api/ai-mcp-tools'
import { formatWorkbenchText } from '@/lib/ai-workbench-i18n'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Command, CommandList, CommandItem } from '@/components/ui/command'
import { COMPOSER_COMMAND_GROUP_ORDER, COMPOSER_COMMAND_SUBMENUS, COMPOSER_CURATED_TOOL_NAMES, composerToolGroup, type ComposerCommandGroup } from '../composer-command-groups'

const taskIcons: Record<string, typeof Globe> = {
  webscan: Globe, combination: Layers, subdomain: Network, portscan: Server,
  dirscan: FolderSearch, jsscan: FileCode, crack: KeyRound,
}

type CommandEntry = {
  id: string
  title: string
  description: string
  group: ComposerCommandGroup
  tool?: CallableMCPTool
  submenuId?: string
  submenuAnchor?: string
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
  const [showAllTools, setShowAllTools] = useState(false)
  const [submenuId, setSubmenuId] = useState<string | null>(null)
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
  const commands: CommandEntry[] = []
  if (command.kind === '/') {
    if (showGoal) commands.push({ id: 'goal', title: zh ? '目标' : 'Goal', description: mcpCopy.goalDescription, group: 'mode' })
    for (const tool of tools || []) {
      const title = mcpToolTitle(tool, labels) || tool.name
      const description = mcpToolSummary(tool, labels)
      if (!needle || needle === 'mcp' || `${title} ${description} ${tool.name} ${tool.displayName} ${tool.sourceName || ''}`.toLowerCase().includes(needle)) {
        commands.push({ id: `tool:${tool.name}`, title, description, group: composerToolGroup(tool), tool })
      }
    }
  }
  const submenuLabels: Record<string, string> = {
    attack_surface_create_jsscan_task: mcpCopy.jsscanSubmenu.newTask,
    attack_surface_get_jsscan_overview: mcpCopy.jsscanSubmenu.overview,
    attack_surface_search_jsscan_operations: mcpCopy.jsscanSubmenu.operations,
    attack_surface_search_jsscan_resources: mcpCopy.jsscanSubmenu.resources,
    attack_surface_search_jsscan_vulnerabilities: mcpCopy.jsscanSubmenu.vulnerabilities,
    attack_surface_get_jsscan_evidence: mcpCopy.jsscanSubmenu.evidence,
    attack_surface_export_jsscan_openapi: mcpCopy.jsscanSubmenu.openapi,
    api_doc_test_create_task: mcpCopy.apiDocSubmenu.create,
    api_doc_test_list_tasks: mcpCopy.apiDocSubmenu.listTasks,
    api_doc_test_get_task: mcpCopy.apiDocSubmenu.getTask,
    api_doc_test_list_results: mcpCopy.apiDocSubmenu.listResults,
    api_doc_test_get_result: mcpCopy.apiDocSubmenu.getResult,
    api_doc_test_retest_task: mcpCopy.apiDocSubmenu.retest,
  }
  const submenuDescriptions: Record<string, string> = {
    jsscan: mcpCopy.jsscanSubmenu.description,
    'api-doc-test': mcpCopy.apiDocSubmenu.description,
  }
  const submenuSpecs = COMPOSER_COMMAND_SUBMENUS.filter(spec => (tools ?? []).some(tool => tool.name === spec.anchorToolName))
  const submenuToolNames = new Set(submenuSpecs.flatMap(spec => spec.childToolNames))
  const activeSubmenu = command.kind === '/' && !needle && submenuId
    ? submenuSpecs.find(spec => spec.id === submenuId)
    : undefined
  const rootCommands = commands.filter(entry => !entry.tool || !submenuToolNames.has(entry.tool.name))
  const submenuParents: CommandEntry[] = submenuSpecs.flatMap(spec => {
    const anchor = commands.find(entry => entry.tool?.name === spec.anchorToolName)
    if (!anchor) return []
    return [{
      id: `submenu:${spec.id}`,
      title: anchor.title,
      description: submenuDescriptions[spec.id] ?? anchor.description,
      group: anchor.group,
      submenuId: spec.id,
      submenuAnchor: spec.anchorToolName,
    }]
  })
  let listedCommands = commands
  if (command.kind === '/') {
    if (activeSubmenu) {
      listedCommands = activeSubmenu.childToolNames.flatMap(name => {
        const entry = commands.find(item => item.tool?.name === name)
        return entry ? [{ ...entry, title: submenuLabels[name] ?? entry.title }] : []
      })
    } else if (!needle && !showAllTools) {
      listedCommands = [
        ...commands.filter(item => !item.tool),
        ...COMPOSER_CURATED_TOOL_NAMES.flatMap(name => {
          const parent = submenuParents.find(entry => entry.submenuAnchor === name)
          if (parent) return [parent]
          return commands.filter(item => item.tool?.name === name)
        }),
      ]
    } else if (!needle) {
      listedCommands = [...rootCommands, ...submenuParents]
    }
  }
  const orderedCommands = activeSubmenu
    ? listedCommands
    : [...listedCommands].sort(
      (a, b) => COMPOSER_COMMAND_GROUP_ORDER.indexOf(a.group) - COMPOSER_COMMAND_GROUP_ORDER.indexOf(b.group),
    )
  const toolsInMenu = orderedCommands.filter(item => item.tool).length
  const showBrowseAll = command.kind === '/' && !needle && !showAllTools && !activeSubmenu && (tools?.length ?? 0) > toolsInMenu
  const activeSubmenuParent = activeSubmenu ? submenuParents.find(entry => entry.submenuId === activeSubmenu.id) : undefined
  const commandGroups: { group: ComposerCommandGroup; items: { entry: CommandEntry; index: number }[] }[] = []
  orderedCommands.forEach((entry, itemIndex) => {
    const last = commandGroups[commandGroups.length - 1]
    if (last?.group === entry.group) last.items.push({ entry, index: itemIndex })
    else commandGroups.push({ group: entry.group, items: [{ entry, index: itemIndex }] })
  })
  const groupLabels: Record<ComposerCommandGroup, string> = {
    mode: mcpCopy.groupMode,
    scan: mcpCopy.groupScan,
    evidence: mcpCopy.groupEvidence,
    execution: mcpCopy.groupExecution,
    extension: mcpCopy.groupExtension,
    other: mcpCopy.groupOther,
  }
  const tasks = !loading && !result?.error ? result?.tasks || [] : []
  const count = command.kind === '/' ? orderedCommands.length + (showBrowseAll ? 1 : 0) : tasks.length
  const active = Math.min(index, Math.max(0, count - 1))
  const choose = (i: number) => {
    if (command.kind === '@') { if (tasks[i]) onTask(tasks[i]); return }
    if (showBrowseAll && i === orderedCommands.length) {
      setShowAllTools(true)
      setIndex(0)
      return
    }
    const entry = orderedCommands[i]
    if (entry?.submenuId) {
      setSubmenuId(entry.submenuId)
      setIndex(0)
      return
    }
    if (entry?.tool) onTool(entry.tool)
    else if (entry) onMode('start')
  }
  useEffect(() => {
    const container = list.current
    // `active` is the source of truth; querying aria-selected here can still
    // point at the previous row while cmdk applies the controlled value.
    const selected = container?.querySelector<HTMLElement>(`[data-command-index="${active}"]`)
    if (!container || !selected) return
    // Scroll only the list: scrollIntoView would also move the conversation.
    const listRect = container.getBoundingClientRect()
    const selectedRect = selected.getBoundingClientRect()
    if (selectedRect.top < listRect.top) container.scrollTop -= listRect.top - selectedRect.top
    else if (selectedRect.bottom > listRect.bottom) container.scrollTop += selectedRect.bottom - listRect.bottom
  }, [active, count])
  useEffect(() => { if (list.current) list.current.scrollTop = 0 }, [page, submenuId])
  useImperativeHandle(ref, () => ({ handleKey(event) {
    if (event.key === 'Escape') {
      event.preventDefault()
      if (activeSubmenu) { setSubmenuId(null); setIndex(0) }
      else onDismiss()
      return true
    }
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
    'data-command-index': i,
    onMouseDown: (event: React.MouseEvent) => event.preventDefault(),
    onMouseEnter: () => setIndex(i),
    onSelect: () => choose(i),
  })
  const rowStyle = 'w-full cursor-pointer gap-2.5 rounded-lg px-3 text-left text-sm data-[selected=true]:bg-[color-mix(in_oklab,var(--primary)_15%,var(--popover))] data-[selected=true]:text-foreground'
  const renderCommandRow = (entry: CommandEntry, itemIndex: number) => {
    const Icon = entry.submenuId ? FileCode : entry.tool ? Wrench : Goal
    return <CommandItem key={entry.id} data-tool-name={entry.tool?.name} data-command-submenu={entry.submenuId} {...rowProps(itemIndex)}
      className={cn(rowStyle, 'h-9 py-0')}>
      <Icon aria-hidden="true" className="size-4 text-muted-foreground" />
      <span className="max-w-[45%] shrink-0 truncate font-medium" title={entry.tool && entry.tool.name !== entry.title ? entry.tool.name : entry.title}>{entry.title}</span>
      <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground" title={entry.description}>{entry.description}</span>
      {entry.submenuId ? <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" /> : null}
    </CommandItem>
  }
  return <div data-slot="composer-command-menu" className="overflow-hidden rounded-2xl border border-border bg-popover p-1.5 text-popover-foreground shadow-xl">
    <div className="flex items-center justify-between gap-2 px-3 py-1.5 text-xs text-muted-foreground">
      {activeSubmenu ? (
        <span className="flex min-w-0 items-center gap-1">
          <button
            type="button"
            aria-label={zh ? '返回上一级' : 'Back'}
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => { setSubmenuId(null); setIndex(0) }}
            className="inline-flex size-5 shrink-0 items-center justify-center rounded-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <ChevronLeft aria-hidden="true" className="size-3.5" />
          </button>
          <span className="truncate text-foreground">{activeSubmenuParent?.title}</span>
        </span>
      ) : (
        <span>{command.kind === '@' ? (zh ? '引用任务' : 'Reference task') : (zh ? '命令与工具' : 'Commands and tools')}</span>
      )}
      <span className="hidden shrink-0 sm:inline">{activeSubmenu ? (zh ? '↑ ↓ 选择　Enter 确认　Esc 返回' : '↑ ↓ Navigate · Enter Select · Esc Back') : (zh ? '↑ ↓ 选择　Enter 确认　Esc 关闭' : '↑ ↓ Navigate · Enter Select · Esc Close')}</span>
    </div>
    <Command shouldFilter={false} value={String(active)} onValueChange={(value) => { if (value !== '') setIndex(Number(value)) }} label={zh ? '输入命令' : 'Input commands'}>
    <CommandList id="ai-composer-command-list" ref={list} className="max-h-[min(26rem,46dvh)] overflow-y-auto overscroll-contain">
      {command.kind === '/' ? <>
        {activeSubmenu
          ? orderedCommands.map((entry, itemIndex) => renderCommandRow(entry, itemIndex))
          : commandGroups.map(({ group, items }) => (
            <Fragment key={group}>
              <div role="presentation" data-slot="composer-command-group" className="px-3 pb-1 pt-2 text-xs font-medium text-muted-foreground">{groupLabels[group]}</div>
              {items.map(({ entry, index: itemIndex }) => renderCommandRow(entry, itemIndex))}
            </Fragment>
          ))}
        {showBrowseAll && <CommandItem data-slot="composer-command-browse-all" {...rowProps(orderedCommands.length)} className={cn(rowStyle, 'h-9 py-0')}>
          <Layers aria-hidden="true" className="size-4 text-muted-foreground" />
          <span className="shrink-0 font-medium">{mcpCopy.browseAllTools}</span>
          <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{formatWorkbenchText(mcpCopy.browseAllToolsHint, { count: tools?.length ?? 0 })}</span>
          <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        </CommandItem>}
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
