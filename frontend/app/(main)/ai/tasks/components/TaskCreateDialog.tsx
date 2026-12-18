'use client'

import { useEffect, useId, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NumberInput } from '@/components/ui/number-input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Checkbox } from '@/components/ui/checkbox'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetFooter } from '@/components/ui/sheet'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { useI18n } from '@/lib/i18n'
import { createAIBatchQueue, type AIBatchQueue } from '@/lib/api/ai-batch'
import { createAIPlanRun, isOrchestrationRunId, listAIPlanRunSummaries, ORCHESTRATION_RUN_PREFIX, type AIPlanRunDetail, type AIPlanRunListItem, type AIPlanRunSummary, type AIPlanScenario } from '@/lib/api/ai-plan'
import { fetchWithAuth } from '@/lib/api'
import { SelectTag, type SelectTagOption } from '@/components/ui/select-tag'
import { listAIWorkbenchModelOptions, listAllAIWorkbenchPenTestProjects, type AIWorkbenchModelOption, type AIWorkbenchProject } from '@/lib/api/ai-workbench'
import { parseBatchInstructions, type InstructionMode } from '@/lib/ai-batch-view'
import { cn } from '@/lib/utils'
import { AIProjectSelection, matchingAIProjects } from '@/components/ai-project-selection'
import { Crosshair, FileSearch, Info, LoaderCircle, MessageSquare, Smartphone, Workflow } from 'lucide-react'
import { isHTTPSMaterialURL, TaskObjectiveComposer, type TaskMaterial, type TaskTargetList } from './TaskObjectiveComposer'
import { TaskExecutorDeploymentField } from './TaskExecutorDeploymentField'

interface Props {
  projects: AIWorkbenchProject[]
  projectId?: string
  source?: AIBatchQueue
  planSource?: AIPlanRunListItem
  /** Deep link from the workbench guard: open on a tab without copy semantics. */
  initialMode?: 'batch' | 'plan'
  /** Read-only inheritance preselected from the workbench guard. */
  initialPlanSourceTaskIds?: string[]
  /** Asset-ledger handoff: preselected targets and the goal they should test. */
  initialTargets?: string[]
  initialProjectName?: string
  initialObjective?: string
  /** Render only the plan form (asset-ledger inline use), without the sheet chrome. */
  embedded?: boolean
  onClose: () => void
  onCreated: (queue: AIBatchQueue) => void
  onPlanCreated?: (detail: AIPlanRunDetail) => void
}
const GOAL_PLACEHOLDER = '{{.goal}}'
const MANUAL_TEMPLATE = '__manual__'

interface SavedAIDialogueTemplate {
  id: string
  name: string
  description?: string
  config?: { prompt?: string }
}

function modelValue(providerId?: string, model?: string) {
  return model ? `${providerId || ''}::${model}` : ''
}

export function TaskCreateDialog({ projects, source, planSource, initialMode, initialPlanSourceTaskIds, initialTargets, initialProjectName, initialObjective, embedded, onClose, onCreated, onPlanCreated }: Props) {
  const { t } = useI18n(); const l = t.aiBatch; const p = t.aiPlan; const id = useId()
  const sourcePlanModel = modelValue(planSource?.run.plannerProviderId, planSource?.run.plannerModel)
  const sourceWorkerModel = planSource?.run.workerModel ? modelValue(planSource.run.workerProviderId, planSource.run.workerModel) : sourcePlanModel
  const separatePlanModels = Boolean(planSource && sourceWorkerModel !== sourcePlanModel)
  const [taskMode, setTaskMode] = useState<'batch' | 'plan'>(embedded ? 'plan' : planSource ? 'plan' : initialMode || 'batch')
  const [name, setName] = useState(planSource ? `${planSource.project?.name || projects.find(project => project.id === planSource.run.projectId)?.name || l.unknownProject} ${l.copySuffix}` : source ? `${source.name} ${l.copySuffix}` : initialProjectName?.trim() || '')
  const [project, setProject] = useState(source?.projectId || '')
  const [mode, setMode] = useState<InstructionMode>(source?.items.length === 1 ? 'single' : 'batch')
  const [instructions, setInstructions] = useState(source?.items.length === 1 ? source.items[0].instruction : '')
  const [batchInput, setBatchInput] = useState('')
  const [batchTemplate, setBatchTemplate] = useState('')
  const [savedTemplates, setSavedTemplates] = useState<SavedAIDialogueTemplate[]>([])
  const [selectedTemplateId, setSelectedTemplateId] = useState('')
  const templateRef = useRef<HTMLTextAreaElement | null>(null)
  // Preserve multiline instructions when duplicating a batch.
  const [copiedRows, setCopiedRows] = useState(source && source.items.length > 1 ? source.items.map(item => item.instruction) : [])
  const [concurrency, setConcurrency] = useState(String(source?.concurrency || 1))
  const [batchModel, setBatchModel] = useState(source?.providerId && source?.model ? `${source.providerId}::${source.model}` : '__default__')
  const [executeNow, setExecuteNow] = useState(false)
  const [planObjective, setPlanObjective] = useState(planSource?.run.objective || initialObjective?.trim() || '')
  const [scenario, setScenario] = useState<AIPlanScenario>(planSource?.run.scenario || 'pentest')
  const [material, setMaterial] = useState<TaskMaterial | undefined>(() => {
    const location = planSource?.run.sourcePath?.trim()
    if (!location) return undefined
    return { source: isHTTPSMaterialURL(location) ? 'repository' : 'directory', location }
  })
  // 渗透测试允许上传目标清单：文件在浏览器里解析成 targets，随创建请求一起提交。
  const [targetList, setTargetList] = useState<TaskTargetList | undefined>(initialTargets?.length ? { fileName: p.selectedAssets, targets: initialTargets } : undefined)
  const codeaudit = scenario === 'codeaudit'
  const apk = scenario === 'apkaudit'
  const scenarios = {
    pentest: { label: p.scenarioPentest, icon: Crosshair, placeholder: p.objectivePlaceholder },
    codeaudit: { label: p.scenarioCodeaudit, icon: FileSearch, placeholder: p.sourceObjectivePlaceholder },
    apkaudit: { label: p.scenarioAPK, icon: Smartphone, placeholder: p.apkComposerPlaceholder },
  } satisfies Record<AIPlanScenario, { label: string; icon: typeof Crosshair; placeholder: string }>

  // 用户一旦自己改过目标，就不再被场景/材料预设覆盖。
  const objectiveDirty = useRef(Boolean(planSource?.run.objective || initialObjective?.trim()))
  const materialLabel = (next: TaskMaterial) => {
    if (next.source === 'upload') return next.file.name
    if (next.source !== 'download') return next.location
    try {
      const url = new URL(next.location)
      return `${url.host}${url.pathname}`
    } catch { return next.location }
  }
  // 每个场景的预设提示词：对 <材料> 进行 <动作>。材料未选择时返回空，由输入框占位提示。
  const presetObjective = (nextMaterial?: TaskMaterial, nextTargets?: TaskTargetList) => {
    if (scenario === 'pentest') {
      return nextTargets?.targets.length
        ? `对 ${nextTargets.fileName} 中的 ${nextTargets.targets.length} 个目标进行信息收集和渗透测试`
        : ''
    }
    if (!nextMaterial) return ''
    return scenario === 'codeaudit'
      ? `对 ${materialLabel(nextMaterial)} 进行代码审计`
      : `对 ${materialLabel(nextMaterial)} 进行漏洞检测`
  }

  const changeObjective = (value: string) => {
    objectiveDirty.current = true
    setPlanObjective(value)
    setError('')
  }

  const changeMaterial = (next?: TaskMaterial) => {
    setMaterial(next)
    if (!objectiveDirty.current) setPlanObjective(presetObjective(next, targetList))
    setError('')
  }

  const changeTargetList = (next?: TaskTargetList) => {
    setTargetList(next)
    if (!objectiveDirty.current) setPlanObjective(presetObjective(material, next))
    setError('')
  }

  const selectScenario = (value: AIPlanScenario) => {
    if (value === scenario) return
    setScenario(value)
    setTargetList(undefined)
    setMaterial(undefined)
    if (!objectiveDirty.current) setPlanObjective('')
    setError('')
  }
  // 智能编排 Worker 并发默认 4（上限 8）；仅影响新建编排任务，既有任务的
  // workers 存在 hephaestus_task_options 里，不会被这个默认值改动。
  const [planWorkers, setPlanWorkers] = useState(String(planSource?.run.maxWorkers ?? 4))
  const [planModels, setPlanModels] = useState<AIWorkbenchModelOption[]>([])
  const [planModel, setPlanModel] = useState(sourcePlanModel)
  const [planWorkerModel, setPlanWorkerModel] = useState(sourceWorkerModel)
  const [loadingPlanModels, setLoadingPlanModels] = useState(true)
  // 只读继承：来源任务的黑板（结论/发现/资产范围/覆盖度）会注入新任务的
  // 每一轮规划。复制编排任务默认把被复制的任务作为来源；legacy 运行没有
  // 原生任务，不能作为来源。
  const copiedPlanTaskId = planSource && isOrchestrationRunId(planSource.run.id) && !planSource.run.readOnly
    ? planSource.run.id.slice(ORCHESTRATION_RUN_PREFIX.length)
    : ''
  const [sourceTaskIds, setSourceTaskIds] = useState<string[]>(() => [...new Set(
    (copiedPlanTaskId ? [copiedPlanTaskId] : (initialPlanSourceTaskIds || [])).map((id) => id.trim()).filter(Boolean),
  )])
  const [sourceRuns, setSourceRuns] = useState<AIPlanRunSummary[]>([])
  const [sourceRunsLoaded, setSourceRunsLoaded] = useState(false)
  const sourceRunsLoading = taskMode === 'plan' && !sourceRunsLoaded
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    fetchWithAuth('/api/v1/config/scan-templates?taskType=ai_dialogue')
      .then(async response => {
        if (!response.ok) throw new Error('Failed to load AI dialogue templates')
        return response.json()
      })
      .then(data => {
        if (!cancelled && data.success && Array.isArray(data.data)) setSavedTemplates(data.data)
      })
      .catch(error => console.warn('Failed to load AI dialogue templates', error))
    return () => { cancelled = true }
  }, [])
  useEffect(() => {
    if (taskMode !== 'plan') return
    let cancelled = false
    listAIPlanRunSummaries()
      .then(items => {
        if (cancelled) return
        setSourceRuns(items)
        setSourceRunsLoaded(true)
      })
      .catch(error => {
        console.warn('Failed to load orchestration tasks', error)
        if (!cancelled) setSourceRunsLoaded(true)
      })
    return () => { cancelled = true }
  }, [taskMode])
  useEffect(() => {
    let cancelled = false
    listAIWorkbenchModelOptions()
      .then(data => {
        if (cancelled) return
        const usable = data.options.filter(option => option.enabled && option.configured)
        setPlanModels(usable)
        const preferred = usable.find(option => option.providerId === data.defaultProviderId && option.model === data.defaultModel) || usable[0]
        const preferredValue = preferred ? modelValue(preferred.providerId, preferred.model) : ''
        const resolveSelection = (current: string) => {
          if (!current) return preferredValue
          const [providerId, model] = current.split('::')
          if (providerId) return current
          // Older runs may omit the provider. Resolve only an unambiguous or
          // default-provider match; never silently replace an unavailable model.
          const matches = usable.filter(option => option.model === model)
          const match = matches.find(option => option.providerId === data.defaultProviderId) || (matches.length === 1 ? matches[0] : undefined)
          return match ? modelValue(match.providerId, match.model) : current
        }
        setPlanModel(resolveSelection)
        setPlanWorkerModel(resolveSelection)
      })
      .catch(error => { if (!cancelled) console.warn('Failed to load AI models', error) })
      .finally(() => { if (!cancelled) setLoadingPlanModels(false) })
    return () => { cancelled = true }
  }, [])
  const effectivePlanModel = planModel || (planModels[0] ? `${planModels[0].providerId}::${planModels[0].model}` : '')
  const effectiveWorkerModel = separatePlanModels ? planWorkerModel : effectivePlanModel
  const planModelAvailable = planModels.some(option => modelValue(option.providerId, option.model) === effectivePlanModel)
  const workerModelAvailable = planModels.some(option => modelValue(option.providerId, option.model) === effectiveWorkerModel)
  const submitDisabled = busy || (taskMode === 'plan' && (loadingPlanModels || !planModelAvailable || !workerModelAvailable))
  const effectiveBatchModel = batchModel === '__default__' ? '' : batchModel
  const sourceTaskOptions: SelectTagOption[] = sourceRuns
    .filter(item => isOrchestrationRunId(item.run.id) && !item.run.readOnly)
    .sort((a, b) => {
      const completed = Number(b.run.status === 'completed') - Number(a.run.status === 'completed')
      return completed || String(b.run.createdAt || '').localeCompare(String(a.run.createdAt || ''))
    })
    .map(item => {
      const taskNumber = item.run.id.slice(ORCHESTRATION_RUN_PREFIX.length)
      const status = (p.statuses as Record<string, string>)[item.run.status] || item.run.status
      const objective = (item.run.objective || '').trim()
      const summary = objective.length > 60 ? `${objective.slice(0, 60)}…` : objective
      return {
        value: taskNumber,
        label: `#${taskNumber} · ${item.project?.name || l.unknownProject} · ${status}${summary ? ` — ${summary}` : ''}`,
      }
    })
  const batchGoals = parseBatchInstructions(batchInput, 'batch')
  const renderedBatchRows = batchGoals.map(goal => batchTemplate.trim()
    ? batchTemplate.replaceAll(GOAL_PLACEHOLDER, goal).trim()
    : goal)
  const rows = mode === 'single' ? parseBatchInstructions(instructions, mode) : [...copiedRows.map(row => row.trim()).filter(Boolean), ...renderedBatchRows]
  const insertGoalPlaceholder = () => {
    const textarea = templateRef.current
    if (!textarea) return
    const start = textarea.selectionStart
    const end = textarea.selectionEnd
    const next = `${batchTemplate.slice(0, start)}${GOAL_PLACEHOLDER}${batchTemplate.slice(end)}`
    setBatchTemplate(next)
    requestAnimationFrame(() => {
      textarea.focus()
      const cursor = start + GOAL_PLACEHOLDER.length
      textarea.setSelectionRange(cursor, cursor)
    })
  }
  const selectSavedTemplate = (value: string) => {
    if (value === '__none__') {
      setSelectedTemplateId('')
      setBatchTemplate('')
      return
    }
    if (value === MANUAL_TEMPLATE) return
    const selected = savedTemplates.find(template => template.id === value)
    if (!selected) return
    setSelectedTemplateId(value)
    setBatchTemplate(selected.config?.prompt || '')
  }
  const save = async (event: React.FormEvent) => {
    event.preventDefault()
    if (busy) return
    if (taskMode === 'plan') {
      // 兼容旧习惯：移动端把下载链接直接写在目标框里，也当作材料而不是任务目标。
      let selectedMaterial = material
      let objectiveText = planObjective.trim()
      if (!selectedMaterial && apk && isHTTPSMaterialURL(objectiveText)) {
        selectedMaterial = { source: 'download', location: objectiveText }
        objectiveText = ''
      }
      if ((apk || codeaudit) && !selectedMaterial) {
        setError(p.materialRequired)
        return
      }
      const materialURL = selectedMaterial?.source === 'download' ? selectedMaterial.location : ''
      const upload = selectedMaterial?.source === 'upload' ? selectedMaterial.file : undefined
      const targets = !apk && !codeaudit && targetList?.targets.length ? targetList.targets : undefined
      const n = Number(planWorkers)
      const invalidPlan: '' | 'mobile' | 'codeaudit' | 'pentest' = !apk && !codeaudit && !planObjective.trim()
        ? 'pentest'
        : !effectivePlanModel || !Number.isInteger(n) || n < 1 || n > 8
          ? apk ? 'mobile' : codeaudit ? 'codeaudit' : 'pentest'
          : ''
      if (!name.trim()) {
        setError(p.projectNameRequired)
        return
      }
      if (invalidPlan) {
        setError(invalidPlan === 'mobile' ? p.createValidationMobile : invalidPlan === 'codeaudit' ? p.createValidationCodeaudit : p.createValidation)
        return
      }
      const sourcePath = selectedMaterial?.source === 'directory' || selectedMaterial?.source === 'repository' ? selectedMaterial.location : undefined
      if (!planModelAvailable || !workerModelAvailable) { setError(p.modelUnavailable); return }
      if (matchingAIProjects(projects, name).length) { setError(p.existingProjectHint); return }
      if (sourceTaskIds.length > 8) { setError(p.sourceTasksLimit); return }
      const [providerId, model] = effectivePlanModel.split('::')
      const [workerProviderId, workerModel] = effectiveWorkerModel.split('::')
      if (!providerId || !model) { setError(apk ? p.createValidationMobile : codeaudit ? p.createValidationCodeaudit : p.createValidation); return }
      setBusy(true); setError('')
      try {
        const latestProjects = await listAllAIWorkbenchPenTestProjects()
        if (matchingAIProjects(latestProjects, name).length) throw new Error(p.existingProjectHint)
        const detail = await createAIPlanRun({
          projectName: name.trim(),
          objective: objectiveText,
          scenario,
          sourceTaskIds,
          ...(targets ? { targets, scope: targets } : {}),
          ...(apk || codeaudit ? { materialURL, sourcePath } : {}),
          plannerProviderId: providerId,
          plannerModel: model,
          workerProviderId,
          workerModel,
          maxWorkers: n,
        }, apk || codeaudit ? upload : undefined)
        onPlanCreated?.(detail)
      } catch (e) { setError(e instanceof Error ? e.message : apk ? p.materialFailed : codeaudit ? p.createValidationCodeaudit : p.createValidation) }
      finally { setBusy(false) }
      return
    }
    const n = Number(concurrency)
    if (mode === 'batch' && batchTemplate.trim() && !batchTemplate.includes(GOAL_PLACEHOLDER)) { setError(l.templateMissingGoal); return }
    if (!name.trim() || !rows.length || !Number.isInteger(n) || n < 1 || n > 8) { setError(l.validation); return }
    if (rows.length > 1000 || rows.some(row => new TextEncoder().encode(row).length > 32000)) { setError(l.lengthLimit); return }
    setBusy(true); setError('')
    try {
      const [batchProviderId, batchModelName] = effectiveBatchModel ? effectiveBatchModel.split('::') : ['', '']
      const queue = await createAIBatchQueue({ name: name.trim(), projectId: project || undefined, instructions: rows, concurrency: n, executeNow, providerId: batchProviderId || source?.providerId || '', model: batchModelName || source?.model || '' })
      onCreated(queue)
    } catch (e) { setError(e instanceof Error ? e.message : l.error) }
    finally { setBusy(false) }
  }
  const formContent = <>
        {!embedded && <div className="grid grid-cols-2 gap-2" role="radiogroup" aria-label={l.title}>
          {([
            { mode: 'batch', label: l.batchTab, description: l.modeBatchHint, icon: MessageSquare },
            { mode: 'plan', label: p.tab, description: p.modeHint, icon: Workflow },
          ] as const).map(({ mode: value, label, description, icon: Icon }) => (
            <button
              key={value}
              type="button"
              role="radio"
              aria-label={label}
              aria-checked={taskMode === value}
              aria-describedby={`${id}-${value}-hint`}
              disabled={busy}
              className={cn(
                'flex items-start gap-2 rounded-md border px-3 py-2.5 text-left text-sm transition-colors focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-50',
                taskMode === value ? 'border-ring/60 bg-muted font-medium text-foreground' : 'border-border text-muted-foreground hover:bg-muted/50 hover:text-foreground',
              )}
              onClick={() => { setTaskMode(value); setError('') }}
            >
              <Icon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
              <span className="min-w-0">
                <span className="block">{label}</span>
                <span id={`${id}-${value}-hint`} className="mt-0.5 block text-xs font-normal leading-5 text-muted-foreground">
                  {description}
                </span>
              </span>
            </button>
          ))}
        </div>}
        {error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>}
        <div className="space-y-2"><Label htmlFor={`${id}-name`}>{taskMode === 'plan' ? p.newProjectName : l.name}</Label><Input id={`${id}-name`} autoFocus maxLength={200} value={name} onChange={e => setName(e.target.value)} disabled={busy} required /></div>
        <AIProjectSelection id={`${id}-project`} projects={projects} projectId={project} onChange={setProject} orchestration={taskMode === 'plan'} name={name} disabled={busy} showOrchestrationHint={false} />
        {taskMode === 'batch' ? <>
        <div className="space-y-3">
          <div className="flex gap-4 border-b" role="group" aria-label={l.instruction}>
            {(['batch', 'single'] as const).map(value => <button key={value} type="button" aria-pressed={mode === value} disabled={busy} className={cn('border-b-2 px-1 pb-2 text-sm focus-visible:outline-2 focus-visible:outline-primary', mode === value ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground')} onClick={() => setMode(value)}>{value === 'single' ? l.singleInstruction : l.batchInstructions}</button>)}
          </div>
          {mode === 'batch' && <div className="space-y-2">
            <Label htmlFor={`${id}-template`}>{l.templateLabel}</Label>
            <Select value={selectedTemplateId || (batchTemplate ? MANUAL_TEMPLATE : '__none__')} onValueChange={selectSavedTemplate} disabled={busy}>
              <SelectTrigger className="w-full"><SelectValue placeholder={l.chooseTemplate} /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__none__">{l.noTemplate}</SelectItem>
                {batchTemplate && <SelectItem value={MANUAL_TEMPLATE}>{l.customTemplate}</SelectItem>}
                {savedTemplates.map(template => <SelectItem key={template.id} value={template.id}>{template.name}</SelectItem>)}
              </SelectContent>
            </Select>
            <Textarea ref={templateRef} id={`${id}-template`} className="min-h-24 leading-6" value={batchTemplate} onChange={e => { setBatchTemplate(e.target.value); setSelectedTemplateId('') }} placeholder={l.templatePlaceholder} disabled={busy} />
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" size="sm" variant="outline" disabled={busy} onClick={insertGoalPlaceholder}>{l.insertGoal} <code className="ml-1">{GOAL_PLACEHOLDER}</code></Button>
            </div>
          </div>}
          <Label htmlFor={`${id}-instructions`}>{mode === 'batch' ? l.goalListLabel : l.instruction}</Label>
          <Textarea id={`${id}-instructions`} className="h-36 min-h-32 field-sizing-fixed leading-6" required={mode === 'single' || !copiedRows.length} value={mode === 'single' ? instructions : batchInput} onChange={e => mode === 'single' ? setInstructions(e.target.value) : setBatchInput(e.target.value)} placeholder={mode === 'batch' ? l.goalListPlaceholder : undefined} disabled={busy} />
          {mode === 'batch' && rows.length > 0 && <details open={copiedRows.length > 0 || undefined} className="rounded-md border p-3">
            <summary className="cursor-pointer text-sm">{l.preview} · {rows.length}</summary>
            <div className="mt-3 max-h-48 space-y-2 overflow-y-auto">
              {copiedRows.map((row, index) => <div key={index} className="flex items-start gap-2"><span className="pt-2 text-xs text-muted-foreground">{index + 1}</span><Textarea aria-label={`${l.instruction} ${index + 1}`} value={row} disabled={busy} onChange={e => setCopiedRows(prev => prev.map((value, i) => i === index ? e.target.value : value))} /><Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => setCopiedRows(prev => prev.filter((_, i) => i !== index))}>{t.common.delete}</Button></div>)}
              {renderedBatchRows.map((row, index) => <p key={index} className="break-words border-b py-2 text-sm">{copiedRows.length + index + 1}. {row}</p>)}
            </div>
          </details>}
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-2"><Label htmlFor={`${id}-batch-model`}>{p.model}</Label><Select value={batchModel} onValueChange={setBatchModel} disabled={busy || loadingPlanModels}><SelectTrigger id={`${id}-batch-model`} className="w-full"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="__default__">{l.defaultModel}</SelectItem>{planModels.map(option => <SelectItem key={`${option.providerId}::${option.model}`} value={`${option.providerId}::${option.model}`}>{option.providerName} · {option.model}</SelectItem>)}</SelectContent></Select></div>
          <div className="space-y-2"><Label htmlFor={`${id}-concurrency`}>{l.concurrency}</Label><NumberInput id={`${id}-concurrency`} min={1} max={8} step={1} value={concurrency} onChange={e => setConcurrency(e.target.value)} disabled={busy} required /></div>
        </div>
        <div className="flex items-center gap-2"><Checkbox id={`${id}-execute`} checked={executeNow} onCheckedChange={v => setExecuteNow(v === true)} disabled={busy} /><Label htmlFor={`${id}-execute`}>{l.executeNow}</Label></div>
        </> : <>
        <div className="space-y-2">
          <Label htmlFor={`${id}-scenario`}>{p.scenario}</Label>
          <Select value={scenario} onValueChange={(value) => selectScenario(value as AIPlanScenario)} disabled={busy}>
            <SelectTrigger id={`${id}-scenario`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {Object.entries(scenarios).map(([value, { label, icon: Icon }]) => (
                <SelectItem key={value} value={value}>
                  <Icon className="size-4" aria-hidden="true" />
                  {label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {apk && <Alert className="border-border/70 bg-muted/30 py-2.5" data-slot="apk-jadx-hint">
          <Info className="h-4 w-4 text-primary/70" />
          <AlertDescription className="text-xs leading-relaxed">{p.apkJadxHint}</AlertDescription>
        </Alert>}
        <TaskObjectiveComposer
          key={scenario}
          id={`${id}-plan-objective`}
          placeholder={scenarios[scenario].placeholder}
          required={scenario === 'pentest'}
          materialKind={apk ? 'apk' : codeaudit ? 'source' : undefined}
          value={planObjective}
          onChange={changeObjective}
          material={material}
          onMaterialChange={changeMaterial}
          targetList={apk || codeaudit ? undefined : targetList}
          onTargetListChange={apk || codeaudit ? undefined : changeTargetList}
          disabled={busy}
        />
        <div className="space-y-2">
          <Label>{p.sourceTasks}</Label>
          <SelectTag
            options={sourceTaskOptions}
            value={sourceTaskIds}
            onChange={next => setSourceTaskIds(next.slice(0, 8))}
            placeholder={sourceRunsLoading ? p.sourceTasksLoading : p.sourceTasksPlaceholder}
            searchPlaceholder={p.sourceTasksSearch}
            emptyText={p.sourceTasksEmpty}
            disabled={busy || sourceRunsLoading}
          />
        </div>
        <TaskExecutorDeploymentField />
        <>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-2"><Label htmlFor={`${id}-plan-model`}>{separatePlanModels ? p.plannerModel : p.model}</Label><Select value={effectivePlanModel} onValueChange={setPlanModel} disabled={busy || loadingPlanModels || !planModels.length}><SelectTrigger id={`${id}-plan-model`} className="w-full"><SelectValue placeholder={p.model} /></SelectTrigger><SelectContent>{effectivePlanModel && !planModelAvailable && <SelectItem value={effectivePlanModel} disabled>{effectivePlanModel.split('::')[1]} · {p.unavailableModel}</SelectItem>}{planModels.map(option => <SelectItem key={`${option.providerId}::${option.model}`} value={`${option.providerId}::${option.model}`}>{option.providerName} · {option.model}</SelectItem>)}</SelectContent></Select></div>
          {separatePlanModels && <div className="space-y-2"><Label htmlFor={`${id}-worker-model`}>{p.workerModel}</Label><Select value={effectiveWorkerModel} onValueChange={setPlanWorkerModel} disabled={busy || loadingPlanModels || !planModels.length}><SelectTrigger id={`${id}-worker-model`} className="w-full"><SelectValue placeholder={p.workerModel} /></SelectTrigger><SelectContent>{effectiveWorkerModel && !workerModelAvailable && <SelectItem value={effectiveWorkerModel} disabled>{effectiveWorkerModel.split('::')[1]} · {p.unavailableModel}</SelectItem>}{planModels.map(option => <SelectItem key={`${option.providerId}::${option.model}`} value={`${option.providerId}::${option.model}`}>{option.providerName} · {option.model}</SelectItem>)}</SelectContent></Select></div>}
          <div className="space-y-2"><Label htmlFor={`${id}-plan-workers`}>{p.maxWorkers}</Label><NumberInput id={`${id}-plan-workers`} min={1} max={8} step={1} value={planWorkers} onChange={e => setPlanWorkers(e.target.value)} disabled={busy} /></div>
        </div>
        {!loadingPlanModels && planModels.length > 0 && (!planModelAvailable || !workerModelAvailable) ? <Alert><AlertDescription>{p.modelUnavailable}</AlertDescription></Alert> : null}
        {!loadingPlanModels && !planModels.length ? <Alert variant="destructive"><AlertDescription>{p.noModels}</AlertDescription></Alert> : null}
        </>
        </>}
    {embedded && <div className="flex justify-end pt-1"><Button type="submit" aria-busy={busy} disabled={submitDisabled}>{busy && <LoaderCircle className="animate-spin" aria-hidden="true" />}{p.create}</Button></div>}
  </>

  if (embedded) {
    return <form id={id} onSubmit={save} className="space-y-5">{formContent}</form>
  }

  return <Sheet open onOpenChange={open => { if (!open && !busy) onClose() }}>
    <SheetContent side="right" className="h-dvh w-full gap-0 overflow-hidden p-0 sm:max-w-[680px]">
      <SheetHeader className="shrink-0 border-b px-6 py-5 pr-12"><SheetTitle>{source || planSource ? l.copyTask : taskMode === 'plan' ? p.newTask : l.newQueue}</SheetTitle></SheetHeader>
      <form id={id} onSubmit={save} className="min-h-0 flex-1 space-y-5 overflow-y-auto px-6 py-5">{formContent}</form>
      <SheetFooter className="shrink-0 flex-row justify-end border-t px-6 py-4">
        <Button variant="outline" disabled={busy} onClick={onClose}>{l.cancel}</Button>
        <Button
          type="submit"
          form={id}
          aria-busy={busy}
          disabled={busy || (taskMode === 'plan' && (loadingPlanModels || !planModelAvailable || !workerModelAvailable))}
        >
          {taskMode === 'plan' && busy && <LoaderCircle className="animate-spin" aria-hidden="true" />}
          {taskMode === 'plan' ? p.create : busy ? l.loading : executeNow ? l.createRun : l.save}
        </Button>
      </SheetFooter>
    </SheetContent>
  </Sheet>
}
