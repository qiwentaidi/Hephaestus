'use client'

import { useCallback, useEffect, useMemo, useState } from 'react'
import toast from 'react-hot-toast'
import { Copy, ListChecks, Loader2, RotateCcw, Search } from 'lucide-react'

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Sheet,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  listAgentTools,
  saveAgentTools,
  type AgentTool,
  type AgentToolRole,
  type AgentToolSource,
  type AgentToolVisibilityConfig,
} from '@/lib/api/agent-tools'
import { copyToClipboard } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import { cn } from '@/lib/utils'

// Tool visibility mirrors the prompt scenario tabs: each scenario owns its own
// three role rows. Pentest keeps the legacy shared keys.
const SCENARIO_ROLES: Record<string, readonly string[]> = {
  pentest: ['planner', 'worker', 'controller', 'pentest'],
  codeaudit: ['codeaudit_planner', 'codeaudit_worker', 'codeaudit_mainagent'],
  apkaudit: ['apkaudit_planner', 'apkaudit_worker', 'apkaudit_mainagent'],
}
type ScenarioKey = keyof typeof SCENARIO_ROLES
const SCENARIO_KEYS = Object.keys(SCENARIO_ROLES) as ScenarioKey[]

function scenarioForRole(role?: string): ScenarioKey | undefined {
  if (!role) return undefined
  return SCENARIO_KEYS.find((scene) => SCENARIO_ROLES[scene].includes(role))
}
const SOURCES: AgentToolSource[] = ['platform', 'system', 'mcp']

// A binding only means something when the tool is enabled globally and exists
// in this runtime; both failures are rendered as a disabled row.
function usable(tool: AgentTool) {
  return tool.enabled && tool.available !== false
}

function sameNames(a: string[], b: string[]) {
  if (a.length !== b.length) return false
  const set = new Set(a)
  return b.every((name) => set.has(name))
}

export default function AgentToolVisibilitySheet({
  open,
  onOpenChange,
  initialRole,
  scenario: initialScenario,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  initialRole?: AgentToolRole
  scenario?: ScenarioKey
}) {
  const { t } = useI18n()
  const copy = t.agentPrompts
  const [config, setConfig] = useState<AgentToolVisibilityConfig | null>(null)
  const [scenario, setScenario] = useState<ScenarioKey>(scenarioForRole(initialRole) ?? initialScenario ?? 'pentest')
  const [role, setRole] = useState<string>(initialRole ?? 'planner')
  const [disabled, setDisabled] = useState<Record<string, string[]>>({})
  const [query, setQuery] = useState('')
  const [source, setSource] = useState<'all' | AgentToolSource>('all')
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [failed, setFailed] = useState(false)
  const [resetOpen, setResetOpen] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    setFailed(false)
    try {
      const value = await listAgentTools()
      setConfig(value)
      setDisabled({ ...value.visibility })
    } catch {
      setFailed(true)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (open) void load()
  }, [open, load])

  useEffect(() => {
    if (!open) return
    const scene = scenarioForRole(initialRole) ?? initialScenario ?? 'pentest'
    setScenario(scene)
    setRole(initialRole && SCENARIO_ROLES[scene].includes(initialRole) ? initialRole : SCENARIO_ROLES[scene][0])
  }, [open, initialRole, initialScenario])

  const tools = config?.scenarios?.[scenario] ?? config?.tools ?? []
  const disabledSet = useMemo(() => new Set(disabled[role] ?? []), [disabled, role])
  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase()
    return tools.filter((tool) => {
      if (source !== 'all' && tool.source !== source) return false
      if (!needle) return true
      return [tool.name, tool.title, tool.description, tool.serverName].filter(Boolean).join(' ').toLowerCase().includes(needle)
    })
  }, [tools, query, source])
  const grouped = useMemo(() => {
    return SOURCES.map((item) => ({ source: item, tools: filtered.filter((tool) => tool.source === item) })).filter((item) => item.tools.length > 0)
  }, [filtered])
  const mcpServerGroups = useMemo(() => {
    const map = new Map<string, AgentTool[]>()
    for (const tool of filtered) {
      if (tool.source !== 'mcp') continue
      const key = tool.serverName || tool.serverId || copy.toolSourceMCP
      const items = map.get(key)
      if (items) items.push(tool)
      else map.set(key, [tool])
    }
    return [...map.entries()].sort(([a], [b]) => a.localeCompare(b))
  }, [filtered, copy.toolSourceMCP])

  const toggle = (tool: AgentTool) => {
    if (!usable(tool)) return
    setDisabled((current) => {
      const next = new Set(current[role] ?? [])
      if (next.has(tool.name)) next.delete(tool.name)
      else next.add(tool.name)
      return { ...current, [role]: [...next] }
    })
  }

  const toggleMany = (items: AgentTool[], on: boolean) => {
    setDisabled((current) => {
      const next = new Set(current[role] ?? [])
      for (const tool of items) {
        if (!usable(tool)) continue
        if (on) next.delete(tool.name)
        else next.add(tool.name)
      }
      return { ...current, [role]: [...next] }
    })
  }

  const setAll = (on: boolean) => {
    setDisabled((current) => {
      const next = new Set(current[role] ?? [])
      for (const tool of tools) {
        if (!usable(tool)) continue
        if (on) next.delete(tool.name)
        else next.add(tool.name)
      }
      return { ...current, [role]: [...next] }
    })
  }

  const save = async () => {
    if (!config || saving) return
    setSaving(true)
    try {
      const visibility: Record<string, string[]> = {}
      for (const item of config.roles) visibility[item] = disabled[item] ?? []
      await saveAgentTools(visibility)
      toast.success(copy.toolSaved)
      onOpenChange(false)
    } catch {
      toast.error(copy.toolSaveFailed)
    } finally {
      setSaving(false)
    }
  }

  const defaultDisabled = config?.defaults?.[role]
  const canReset = !loading && !failed && !saving && !!defaultDisabled && !sameNames(disabled[role] ?? [], defaultDisabled)
  const roleLabel = (copy.roles as Record<string, { name: string } | undefined>)[role]?.name ?? role

  const resetRole = () => {
    if (!defaultDisabled) return
    setDisabled((current) => ({ ...current, [role]: [...defaultDisabled] }))
    setResetOpen(false)
    toast.success(copy.toolResetDone)
  }

  const sourceLabel = (value: AgentToolSource) => value === 'platform' ? copy.toolSourcePlatform : value === 'system' ? copy.toolSourceSystem : copy.toolSourceMCP

  const renderTool = (tool: AgentTool) => {
    const checked = !disabledSet.has(tool.name)
    const canUse = usable(tool)
    return (
      <label
        key={tool.name}
        className={cn(
          'flex cursor-pointer items-start gap-2 rounded-md border border-border/60 px-2.5 py-2',
          !canUse && 'cursor-not-allowed opacity-55',
          checked && canUse && 'border-primary/35 bg-primary/5',
        )}
      >
        <Checkbox
          className="mt-0.5"
          checked={checked}
          disabled={!canUse}
          onCheckedChange={() => toggle(tool)}
        />
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-center gap-1.5">
            <span className="truncate text-xs font-medium">{tool.title || tool.name}</span>
            <Badge variant="outline" className="h-4 rounded px-1 text-[9px] font-normal">{sourceLabel(tool.source)}</Badge>
            {!tool.enabled ? <Badge variant="outline" className="h-4 rounded border-amber-500/40 px-1 text-[9px] font-normal text-amber-700 dark:text-amber-300">{copy.toolDisabledGlobally}</Badge> : null}
            {tool.enabled && tool.available === false ? <Badge variant="outline" className="h-4 rounded border-amber-500/40 px-1 text-[9px] font-normal text-amber-700 dark:text-amber-300">{copy.toolUnavailable}</Badge> : null}
          </span>
          <span className="mt-0.5 flex items-center gap-1">
            <span className="min-w-0 flex-1 truncate font-mono text-[10px] text-muted-foreground">{tool.name}</span>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-5 w-5 shrink-0 text-muted-foreground"
              aria-label={copy.toolCopyName}
              title={copy.toolCopyName}
              onClick={(event) => {
                event.preventDefault()
                event.stopPropagation()
                void copyToClipboard(tool.name).then((ok) => {
                  if (ok) toast.success(copy.copied)
                  else toast.error(copy.copyFailed)
                })
              }}
            >
              <Copy className="h-3 w-3" aria-hidden="true" />
            </Button>
          </span>
          {tool.description ? <span className="mt-1 block line-clamp-2 text-[11px] leading-4 text-muted-foreground">{tool.description}</span> : null}
        </span>
      </label>
    )
  }

  return (
    <>
      <Sheet open={open} onOpenChange={(next) => {
        if (saving) return
        setResetOpen(false)
        onOpenChange(next)
      }}>
        <SheetContent className="flex w-full flex-col gap-0 p-0 sm:max-w-2xl">
          <SheetHeader className="border-b border-border/70 px-5 py-4">
            <SheetTitle className="flex items-center gap-2">
              <ListChecks className="h-4 w-4" />
              {copy.toolTitle}
            </SheetTitle>
          </SheetHeader>

          <div className="flex flex-wrap items-center gap-1.5 border-b border-border/70 px-5 py-2">
            {SCENARIO_KEYS.map((scene) => (
              <Button
                key={scene}
                type="button"
                size="sm"
                variant={scenario === scene ? 'secondary' : 'ghost'}
                className="h-7 px-2.5 text-[11px]"
                onClick={() => { setScenario(scene); setRole(SCENARIO_ROLES[scene][0]) }}
              >
                {(copy.scenarios as Record<string, string>)[scene]}
              </Button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-1.5 border-b border-border/70 px-5 py-3">
            {SCENARIO_ROLES[scenario].map((item) => {
              const hidden = new Set(disabled[item] ?? [])
              const available = tools.filter((tool) => usable(tool) && !hidden.has(tool.name)).length
              return (
                <Button
                  key={item}
                  type="button"
                  size="sm"
                  variant={role === item ? 'default' : 'outline'}
                  className="h-7 px-2.5 text-[11px]"
                  onClick={() => setRole(item)}
                >
                  {(copy.roles as Record<string, { name: string } | undefined>)[item]?.name ?? item}
                  <span className={cn('ml-1.5 tabular-nums text-[10px]', role === item ? 'opacity-80' : 'text-muted-foreground')}>
                    {available}
                  </span>
                </Button>
              )
            })}
            <span className="ml-auto text-[11px] text-muted-foreground">
              {copy.toolHiddenCount.replace('{n}', String(tools.filter((tool) => usable(tool) && disabledSet.has(tool.name)).length))}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2 px-5 py-3">
            <div className="relative min-w-[200px] flex-1">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground/70" />
              <Input value={query} onChange={(event) => setQuery(event.target.value)} placeholder={copy.toolSearch} className="h-8 rounded-lg pl-8 text-xs" />
            </div>
            <div className="flex items-center gap-1">
              <Button type="button" size="sm" variant={source === 'all' ? 'default' : 'outline'} className="h-7 px-2 text-[11px]" onClick={() => setSource('all')}>{copy.toolAllSources}</Button>
              {SOURCES.map((item) => (
                <Button key={item} type="button" size="sm" variant={source === item ? 'default' : 'outline'} className="h-7 px-2 text-[11px]" onClick={() => setSource(item)}>{sourceLabel(item)}</Button>
              ))}
            </div>
            <div className="ml-auto flex items-center gap-1">
              <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-[11px]" onClick={() => setAll(true)}>{copy.toolSelectAll}</Button>
              <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-[11px]" onClick={() => setAll(false)}>{copy.toolClear}</Button>
            </div>
          </div>

          <ScrollArea className="min-h-0 flex-1 px-5">
            {loading ? (
              <div className="flex min-h-[240px] items-center justify-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" />
                {copy.toolLoading}
              </div>
            ) : failed ? (
              <div className="flex min-h-[240px] flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
                <span>{copy.toolLoadFailed}</span>
                <Button size="sm" variant="outline" onClick={() => void load()}>{copy.retry}</Button>
              </div>
            ) : !filtered.length ? (
              <div className="flex min-h-[200px] items-center justify-center text-sm text-muted-foreground">{copy.toolEmpty}</div>
            ) : (
              <div className="space-y-4 pb-4">
                {grouped.map((group) => (
                  <section key={group.source}>
                    <div className="sticky top-0 z-10 flex items-center gap-2 bg-background/95 py-2 text-[11px] font-medium text-muted-foreground backdrop-blur">
                      <span>{sourceLabel(group.source)}</span>
                      <span className="tabular-nums opacity-70">{group.tools.length}</span>
                    </div>
                    {group.source === 'mcp' ? <div className="space-y-3">
                      {mcpServerGroups.map(([serverName, serverTools]) => {
                        const selectable = serverTools.filter(usable)
                        const enabledCount = selectable.filter((tool) => !disabledSet.has(tool.name)).length
                        const allOn = selectable.length > 0 && enabledCount === selectable.length
                        const state: boolean | 'indeterminate' = allOn ? true : enabledCount > 0 ? 'indeterminate' : false
                        return <div key={serverName} className="space-y-1">
                          <div className="flex items-center gap-2 rounded-md border border-border/50 bg-muted/25 px-2.5 py-1.5">
                            <Checkbox
                              checked={state}
                              disabled={!selectable.length}
                              aria-label={`${copy.toolSelectAll}: ${serverName}`}
                              onCheckedChange={(value) => toggleMany(serverTools, value === true)}
                            />
                            <span className="truncate text-[11px] font-medium">{serverName}</span>
                            <span className="ml-auto tabular-nums text-[10px] text-muted-foreground">{enabledCount}/{serverTools.length}</span>
                          </div>
                          <div className="space-y-1 pl-1">{serverTools.map(renderTool)}</div>
                        </div>
                      })}
                    </div> : <div className="space-y-1">{group.tools.map(renderTool)}</div>}
                  </section>
                ))}
              </div>
            )}
          </ScrollArea>

          <SheetFooter className="border-t border-border/70 px-5 py-3 sm:flex-row sm:items-center sm:justify-end">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-8 gap-1.5 px-2 text-[11px] text-muted-foreground sm:mr-auto"
              disabled={!canReset}
              onClick={() => setResetOpen(true)}
            >
              <RotateCcw className="h-3.5 w-3.5" />
              {copy.toolReset}
            </Button>
            <Button variant="outline" size="sm" disabled={saving} onClick={() => onOpenChange(false)}>{copy.cancel}</Button>
            <Button size="sm" disabled={loading || failed || saving || !tools.length} onClick={() => void save()}>
              {saving ? <><Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />{copy.toolSaving}</> : copy.toolSave}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>

      <AlertDialog open={open && resetOpen} onOpenChange={(next) => { if (!saving) setResetOpen(next) }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{copy.toolResetTitle}</AlertDialogTitle>
            <AlertDialogDescription>{copy.toolResetDescription.replace('{role}', roleLabel)}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{copy.cancel}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(event) => {
                event.preventDefault()
                resetRole()
              }}
            >
              {copy.toolConfirmReset}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
