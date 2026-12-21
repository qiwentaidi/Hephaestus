'use client'

import { useCallback, useEffect, useMemo, useState } from 'react'
import Link from 'next/link'
import { useRouter } from 'next/navigation'
import {
  Bookmark,
  Bot,
  CheckCircle2,
  ExternalLink,
  Workflow,
} from 'lucide-react'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Spinner } from '@/components/ui/spinner'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { buildCombinationPresetCards } from '@/app/(main)/scan/vuln-scan/components/combinationPresetUi'
import { fetchWithAuth } from '@/lib/api'
import { getProxyUrl } from '@/lib/proxy'
import {
  listAllAIWorkbenchPenTestProjects,
  type AIWorkbenchProject,
} from '@/lib/api/ai-workbench'
import type { AssetLedgerEntity, AssetLedgerEntityCategory } from '@/lib/api/unified-assets'
import {
  deriveAITargets,
  deriveCombinationTargets,
  summarizeSkippedReasons,
  type AssetScanSkipReason,
} from '@/lib/asset-scan'
import {
  ASSET_SCAN_COMBINATION_DRAFT_KEY,
  buildPresetCombinationDraft,
  buildTemplateCombinationDraft,
  combinationTemplateInputTypeFromNodes,
  type CombinationDraftInput,
  type CombinationTargetInputType,
} from '@/lib/combination-presets'
import { useI18n } from '@/lib/i18n'
import toast from '@/lib/toast'
import { cn } from '@/lib/utils'
import { TaskCreateDialog } from '../../ai/tasks/components/TaskCreateDialog'

const PRESET_PREFIX = 'preset:'
const SAVED_PREFIX = 'saved:'

type ScanMode = 'combination' | 'ai'

interface CombinationTemplate {
  id: string
  name: string
  description?: string
  config?: unknown
}

type CreatedResult = { taskId: string; name: string }

function formatText(template: string, values: Record<string, string | number>) {
  return Object.entries(values).reduce(
    (text, [key, value]) => text.replaceAll(`{${key}}`, String(value)),
    template,
  )
}

function defaultPresetId(category: AssetLedgerEntityCategory) {
  switch (category) {
    case 'website':
      return 'web-deep-scan'
    case 'ip':
    case 'port':
      return 'host-discovery'
    default:
      return 'asset-discovery'
  }
}

async function loadScanTemplates(taskType: string): Promise<any[]> {
  const response = await fetchWithAuth(`/api/v1/config/scan-templates?taskType=${encodeURIComponent(taskType)}`)
  const body = await response.json().catch(() => null)
  if (!response.ok || !body?.success) {
    throw new Error(body?.error || `HTTP ${response.status}`)
  }
  return Array.isArray(body.data) ? body.data : []
}

function countNodeStages(nodes: Array<{ stageIndex?: number }>): number {
  if (!nodes.length) return 0
  const stages = nodes.map((node) => Math.max(0, Number(node.stageIndex) || 0))
  return Math.max(...stages) - Math.min(...stages) + 1
}

function TemplateCard({
  title,
  description,
  icon: Icon,
  tone,
  selected,
  disabled,
  badge,
  footnote,
  onSelect,
}: {
  title: string
  description: string
  icon: typeof Bookmark
  tone: string
  selected: boolean
  disabled?: boolean
  badge: string | number
  footnote: string
  onSelect: () => void
}) {
  return (
    <button
      type="button"
      aria-pressed={selected}
      disabled={disabled}
      onClick={onSelect}
      className={cn(
        'flex min-w-0 flex-col gap-2 rounded-lg border bg-card p-3 text-left transition-colors',
        selected ? 'border-primary bg-primary/5' : 'border-border',
        !disabled && 'hover:border-primary/50',
        disabled && 'cursor-not-allowed opacity-60',
        !disabled && !selected && badge === 0 && 'opacity-70',
      )}
    >
      <div className="flex min-w-0 items-start gap-2">
        <span className={cn('mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-md bg-muted/60', tone)}>
          <Icon className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-center justify-between gap-2">
            <span className="truncate text-sm font-medium">{title}</span>
            <Badge variant={selected ? 'default' : 'outline'} className="shrink-0 text-[11px] tabular-nums">
              {badge}
            </Badge>
          </div>
          <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{description}</p>
        </div>
      </div>
      <span className="line-clamp-1 text-[11px] text-muted-foreground" title={footnote}>{footnote}</span>
    </button>
  )
}

export function AssetScanDialog({
  open,
  onOpenChange,
  entities,
  activeCategory,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  entities: AssetLedgerEntity[]
  activeCategory: AssetLedgerEntityCategory
  onCreated?: () => void
}) {
  const router = useRouter()
  const { t, language } = useI18n()
  const text = t.assetScan
  const locale = language === 'zh' ? 'zh-CN' : 'en-US'

  const [mode, setMode] = useState<ScanMode>('combination')
  const [combinationTemplates, setCombinationTemplates] = useState<CombinationTemplate[]>([])
  const [loadingCombinationTemplates, setLoadingCombinationTemplates] = useState(true)
  const [combinationTemplateId, setCombinationTemplateId] = useState(
    () => `${PRESET_PREFIX}${defaultPresetId(activeCategory)}`,
  )
  const [taskNameOverride, setTaskNameOverride] = useState<string | null>(null)
  const [projects, setProjects] = useState<AIWorkbenchProject[]>([])
  const [projectsFailed, setProjectsFailed] = useState(false)
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState('')
  const [created, setCreated] = useState<CreatedResult | null>(null)

  const timeLabel = useMemo(
    () => new Date().toLocaleString(locale, {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    }),
    [locale],
  )

  useEffect(() => {
    let cancelled = false
    listAllAIWorkbenchPenTestProjects().then(data => { if (!cancelled) setProjects(data) })
      .catch(() => { if (!cancelled) setProjectsFailed(true) })
    return () => { cancelled = true }
  }, [])

  useEffect(() => {
    let cancelled = false
    const load = async () => {
      const templates = await loadScanTemplates('combination').catch(() => [])
      if (cancelled) return

      setCombinationTemplates(
        templates
          .map((item: any) => ({
            id: String(item?.id || ''),
            name: String(item?.name || ''),
            description: typeof item?.description === 'string' ? item.description : '',
            config: item?.config,
          }))
          .filter((item) => item.id && item.name),
      )
      setLoadingCombinationTemplates(false)
    }
    void load()
    return () => {
      cancelled = true
    }
  }, [])


  const presetCards = useMemo(() => buildCombinationPresetCards(t, formatText), [t])

  const selectedPresetId = combinationTemplateId.startsWith(PRESET_PREFIX)
    ? combinationTemplateId.slice(PRESET_PREFIX.length)
    : ''
  const selectedPresetCard = presetCards.find((card) => card.id === selectedPresetId)
  const selectedSavedTemplate = combinationTemplateId.startsWith(SAVED_PREFIX)
    ? combinationTemplates.find((item) => item.id === combinationTemplateId.slice(SAVED_PREFIX.length))
    : undefined

  const presetMeta = useMemo(() => {
    const meta: Record<string, { inputType: CombinationTargetInputType | null; count: number }> = {}
    for (const card of presetCards) {
      const draft = buildPresetCombinationDraft(card.id, [], '')
      const inputType = draft ? combinationTemplateInputTypeFromNodes(draft.nodes) : null
      meta[card.id] = {
        inputType,
        count: inputType ? deriveCombinationTargets(entities, inputType).targets.length : 0,
      }
    }
    return meta
  }, [entities, presetCards])

  const savedTemplateCards = useMemo(
    () => combinationTemplates.map((template) => {
      const nodes = buildTemplateCombinationDraft(template.config, [], '')?.nodes || []
      const inputType = combinationTemplateInputTypeFromNodes(nodes)
      return {
        ...template,
        inputType,
        count: inputType ? deriveCombinationTargets(entities, inputType).targets.length : 0,
        stageCount: countNodeStages(nodes),
        moduleCount: nodes.length,
      }
    }),
    [combinationTemplates, entities],
  )

  const selectedTemplateNodes = useMemo(() => {
    if (selectedSavedTemplate) {
      return buildTemplateCombinationDraft(selectedSavedTemplate.config, [], '')?.nodes || []
    }
    if (selectedPresetId) {
      return buildPresetCombinationDraft(selectedPresetId, [], '')?.nodes || []
    }
    return []
  }, [selectedPresetId, selectedSavedTemplate])

  const combinationInputType = useMemo(
    () => combinationTemplateInputTypeFromNodes(selectedTemplateNodes),
    [selectedTemplateNodes],
  )

  const combinationStageCount = useMemo(() => {
    if (!selectedTemplateNodes.length) return 0
    const stages = selectedTemplateNodes.map((node) => node.stageIndex)
    return Math.max(...stages) - Math.min(...stages) + 1
  }, [selectedTemplateNodes])

  const combinationTargets = useMemo(() => {
    if (!combinationInputType) {
      return {
        targets: [] as string[],
        skipped: entities.map((entity) => ({ entity, reason: 'invalid-template' as AssetScanSkipReason })),
      }
    }
    return deriveCombinationTargets(entities, combinationInputType)
  }, [combinationInputType, entities])

  const skippedSummary = useMemo(
    () => summarizeSkippedReasons(combinationTargets.skipped),
    [combinationTargets.skipped],
  )

  const aiTargets = useMemo(() => deriveAITargets(entities), [entities])

  const templateLabel = mode === 'combination'
    ? selectedSavedTemplate?.name || selectedPresetCard?.title || text.combination.title
    : text.ai.title
  const defaultTaskName = formatText(text.taskName, {
    template: templateLabel,
    count: mode === 'combination' ? combinationTargets.targets.length : aiTargets.length,
    time: timeLabel,
  })
  const taskName = taskNameOverride ?? defaultTaskName
  const taskNameInvalid = !taskName.trim()

  const buildCombinationDraft = useCallback((targets: string[]): CombinationDraftInput | null => {
    const name = taskName.trim()
    if (selectedSavedTemplate) {
      return buildTemplateCombinationDraft(selectedSavedTemplate.config, targets, name)
    }
    if (selectedPresetId) {
      return buildPresetCombinationDraft(selectedPresetId, targets, name)
    }
    return null
  }, [selectedPresetId, selectedSavedTemplate, taskName])

  const createDisabled = creating
    || !taskName.trim()
    || !combinationInputType || !combinationTargets.targets.length

  const handleCreate = async () => {
    if (creating) return
    setError('')
    setCreating(true)
    try {
      if (taskNameInvalid) throw new Error(text.taskNameRequired)
      if (!combinationInputType) throw new Error(text.invalidTemplate)
      if (!combinationTargets.targets.length) throw new Error(text.combination.noTargets)
      const draft = buildCombinationDraft(combinationTargets.targets)
      if (!draft || !draft.nodes.length) throw new Error(text.invalidTemplate)
      const proxy = draft.proxy?.trim() || getProxyUrl()
      const payload = proxy ? { ...draft, proxy } : draft
      const response = await fetchWithAuth('/api/v1/webscan/combination/tasks', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      const body = await response.json().catch(() => null)
      if (!response.ok || !body?.success) {
        throw new Error(body?.error || text.createFailed)
      }
      const taskId = String(body.data?.parentTaskId || body.data?.combinationId || '')
      setCreated({ taskId, name: draft.name })
      toast.success(text.combination.created)
      onCreated?.()
    } catch (err) {
      setError(err instanceof Error ? err.message : text.createFailed)
    } finally {
      setCreating(false)
    }
  }

  const handleAdvanced = () => {
    if (taskNameInvalid) {
      setError(text.taskNameRequired)
      return
    }
    const draft = buildCombinationDraft(combinationTargets.targets)
    if (!draft) return
    try {
      window.sessionStorage.setItem(ASSET_SCAN_COMBINATION_DRAFT_KEY, JSON.stringify(draft))
    } catch {
      toast.error(text.createFailed)
      return
    }
    onOpenChange(false)
    router.push('/scan/vuln-scan/new?type=combination')
  }

  return (
    <Sheet open={open} onOpenChange={(next) => { if (!creating) onOpenChange(next) }}>
      <SheetContent side="right" className="flex h-dvh w-full flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl">
        <SheetHeader className="shrink-0 border-b px-6 py-5 pr-12">
          <SheetTitle>{text.title}</SheetTitle>
          <SheetDescription>
            {formatText(text.description, { count: entities.length })}
          </SheetDescription>
        </SheetHeader>

        <div className="min-h-0 flex-1 overflow-y-auto px-6 py-5">
          {created ? (
          <div className="flex flex-col items-center gap-3 py-6 text-center">
            <div className="flex size-12 items-center justify-center rounded-full bg-emerald-500/10">
              <CheckCircle2 className="size-6 text-emerald-600" />
            </div>
            <div>
              <p className="font-medium">
                {text.combination.created}
              </p>
              <p className="mt-1 break-all text-sm text-muted-foreground">{created.name}</p>
            </div>
            <div className="flex flex-wrap justify-center gap-2">
              {created.taskId ? (
                <Button asChild>
                  <Link href={`/scan/vuln-scan/detail?taskId=${encodeURIComponent(created.taskId)}`}>
                    <ExternalLink className="size-4" />
                    {text.combination.viewTask}
                  </Link>
                </Button>
              ) : null}
              <Button variant="outline" onClick={() => onOpenChange(false)}>{text.close}</Button>
            </div>
          </div>
        ) : (
          <>
            <Tabs value={mode} onValueChange={(value) => setMode(value as ScanMode)}>
              <TabsList className="grid h-auto w-full grid-cols-2 p-0.5">
                <TabsTrigger value="combination" className="gap-2 hover:border-border/40 hover:bg-muted/25">
                  <Workflow className="size-4" />
                  {text.modes.combination}
                </TabsTrigger>
                <TabsTrigger value="ai" className="gap-2 hover:border-border/40 hover:bg-muted/25">
                  <Bot className="size-4" />
                  {text.modes.ai}
                </TabsTrigger>
              </TabsList>

              {mode === 'combination' && <div className="mt-4 space-y-1.5">
                <Label htmlFor="asset-scan-task-name">{text.taskNameLabel}</Label>
                <Input
                  id="asset-scan-task-name"
                  value={taskName}
                  placeholder={text.taskNamePlaceholder}
                  required
                  aria-invalid={taskNameInvalid}
                  aria-describedby={taskNameInvalid ? 'asset-scan-task-name-error' : undefined}
                  onChange={(event) => setTaskNameOverride(event.target.value)}
                />
                {taskNameInvalid ? (
                  <p id="asset-scan-task-name-error" role="alert" className="text-sm text-destructive">
                    {text.taskNameRequired}
                  </p>
                ) : null}
              </div>}

              <TabsContent value="combination" className="mt-4 space-y-4">
                <div className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <Label>{text.combination.presets}</Label>
                    <span className="text-xs text-muted-foreground">
                      {formatText(text.combination.stageCount, { count: combinationStageCount })}
                    </span>
                  </div>
                  <div className="grid gap-2 sm:grid-cols-2">
                    {presetCards.map((card) => {
                      const selected = selectedPresetId === card.id
                      const count = presetMeta[card.id]?.count ?? 0
                      return (
                        <TemplateCard
                          key={card.id}
                          title={card.title}
                          description={card.description}
                          icon={card.icon}
                          tone={card.tone}
                          selected={selected}
                          badge={count}
                          footnote={formatText(text.combination.targetCount, { count })}
                          onSelect={() => setCombinationTemplateId(`${PRESET_PREFIX}${card.id}`)}
                        />
                      )
                    })}
                  </div>
                </div>

                <div className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <Label>{text.combination.savedTemplates}</Label>
                    {loadingCombinationTemplates ? (
                      <span className="text-xs text-muted-foreground">{text.combination.loadingTemplates}</span>
                    ) : null}
                  </div>
                  {savedTemplateCards.length ? (
                    <div className="grid gap-2 sm:grid-cols-2">
                      {savedTemplateCards.map((card) => {
                        const selected = selectedSavedTemplate?.id === card.id
                        return (
                          <TemplateCard
                            key={card.id}
                            title={card.name}
                            description={card.description || formatText(text.combination.savedTemplateSummary, {
                              stages: card.stageCount,
                              modules: card.moduleCount,
                            })}
                            icon={Bookmark}
                            tone="text-sky-500"
                            selected={selected}
                            disabled={!card.inputType}
                            badge={card.inputType ? card.count : '—'}
                            footnote={card.inputType
                              ? formatText(text.combination.targetCount, { count: card.count })
                              : text.invalidTemplate}
                            onSelect={() => setCombinationTemplateId(`${SAVED_PREFIX}${card.id}`)}
                          />
                        )
                      })}
                    </div>
                  ) : !loadingCombinationTemplates ? (
                    <div className="rounded-lg border border-dashed p-4 text-center text-sm text-muted-foreground">
                      {text.combination.noSavedTemplates}
                    </div>
                  ) : null}
                </div>

                <div className="flex flex-wrap items-center gap-2 text-xs">
                  <Badge variant="secondary">
                    {text.combination.targetType}: {text.targetTypes[combinationInputType || 'none']}
                  </Badge>
                  <span>{formatText(text.combination.matched, { count: combinationTargets.targets.length })}</span>
                  {combinationTargets.skipped.length ? (
                    <span className="text-muted-foreground">
                      {formatText(text.combination.skipped, { count: combinationTargets.skipped.length })}
                    </span>
                  ) : null}
                </div>

                {skippedSummary.length ? (
                  <div className="flex flex-wrap gap-1.5">
                    {skippedSummary.map((item) => (
                      <Badge key={item.reason} variant="outline" className="text-[11px] font-normal">
                        {text.skip[item.reason] || item.reason}: {item.count}
                      </Badge>
                    ))}
                  </div>
                ) : null}

                {combinationTargets.targets.length ? (
                  <div className="max-h-40 overflow-y-auto rounded-md border bg-muted/20 p-2 font-mono text-xs">
                    {combinationTargets.targets.slice(0, 100).map((target) => (
                      <div key={target} className="truncate" title={target}>{target}</div>
                    ))}
                    {combinationTargets.targets.length > 100 ? (
                      <div className="pt-1 text-muted-foreground">+{combinationTargets.targets.length - 100}</div>
                    ) : null}
                  </div>
                ) : (
                  <div className="rounded-md border border-dashed p-4 text-center text-sm text-muted-foreground">
                    {combinationInputType ? text.combination.noTargets : text.invalidTemplate}
                  </div>
                )}

              </TabsContent>

              <TabsContent value="ai" className="mt-4 space-y-4">
                {projectsFailed && <p role="alert" className="text-sm text-destructive">{t.aiPlan.projectsLoadFailed}</p>}
                <TaskCreateDialog
                  embedded
                  projects={projects}
                  initialTargets={aiTargets.map((target) => target.target)}
                  initialProjectName={taskName.trim()}
                  initialObjective={formatText(text.ai.defaultObjective, { count: aiTargets.length })}
                  onClose={() => {}}
                  onPlanCreated={(detail) => {
                    const projectId = detail.project?.id || detail.run.projectId
                    onOpenChange(false)
                    router.push(`/ai/workbench/project?project=${encodeURIComponent(projectId)}&tab=plan`)
                  }}
                />
              </TabsContent>
            </Tabs>

            {error ? (
              <Alert variant="destructive">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            ) : null}
          </>
        )}
        </div>

        {!created ? (
          <SheetFooter className="shrink-0 flex-row justify-end gap-2 border-t px-6 py-4">
            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={creating}>
              {t.common.cancel}
            </Button>
            {mode === 'combination' ? (
              <Button
                variant="outline"
                onClick={handleAdvanced}
                disabled={creating || taskNameInvalid || !combinationTargets.targets.length || !combinationInputType}
              >
                {text.combination.advanced}
              </Button>
            ) : null}
            {mode === 'combination' && (
              <Button onClick={() => void handleCreate()} disabled={createDisabled}>
                {creating ? <Spinner className="size-4" /> : null}
                {text.combination.create}
              </Button>
            )}
          </SheetFooter>
        ) : null}
      </SheetContent>
    </Sheet>
  )
}
