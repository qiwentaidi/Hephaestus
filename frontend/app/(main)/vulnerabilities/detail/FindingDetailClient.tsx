'use client'

import Link from 'next/link'
import { useRouter, useSearchParams } from 'next/navigation'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ReportContent } from './ReportContent'
import styles from './report.module.css'
import ScanFindingDetailClient from './ScanFindingDetailClient'
import { ArrowUpRight, Check, ChevronDown, Copy, Download, FileText, Globe, Info, Loader2, Plus, RotateCcw, Sparkles } from 'lucide-react'
import { FindingHeader, FindingID, Meta, ReportTabs } from './FindingHeader'
import toast from 'react-hot-toast'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent } from '@/components/ui/tabs'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { copyToClipboard } from '@/lib/clipboard'
import { formatDateTime } from '@/lib/date'
import { findingDetailHref, findingReturnHref } from '@/lib/finding-detail'
import { findingAssets } from '@/lib/finding-assets'
import { findingRetestHref } from '@/lib/finding-retest'
import { saveReportBlob, type ReportExportFormat } from '@/lib/report-export'
import { useI18n } from '@/lib/i18n'
import { workbenchErrorMessage } from '@/lib/ai-workbench-i18n'
import { getFindingLabels } from '@/lib/finding-i18n'
import { cn } from '@/lib/utils'
import { buildFindingChainView, buildFindingLineageGraph } from '@/lib/exploration-graph'
import { exportAIWorkbenchFindingReports, getAIWorkbenchFinding, getAIWorkbenchFindingLineage, updateAIWorkbenchFindingStatus, type AIWorkbenchFindingLineage, type AIWorkbenchFindingReport, type AIWorkbenchFindingStatus } from '@/lib/api/ai-workbench'
import { ExplorationGraphView } from '../../ai/workbench/exploration/ExplorationClient'
import explorationStyles from '../../ai/workbench/exploration/exploration.module.css'
import { FindInPage, type FindInPageLabels } from '@/components/FindInPage'

const copy = {
  zh: {
    back: '返回', title: '漏洞详情', overview: '概览', chain: '证据链', retestSession: '查看复测会话',
    summary: '摘要与影响', preconditions: '前置条件', steps: '复现步骤', evidence: '证据 / PoC', remediation: '修复建议', retest: '复测记录', aiRetest: 'AI 复测', retestResult: '复测结论', stillVulnerable: '仍存在风险', fixed: '已修复', inconclusive: '无法确认', noRetestHistory: '尚未记录 AI 复测结果。',
    moreRetestOptions: '更多复测方式', retestExisting: '原会话复测', retestExistingHint: '延续已有测试上下文', retestIndependent: '独立会话复测', retestIndependentHint: '在新会话中重新验证',
    retestInProgress: '复测中', retestEnded: '已结束', retestStartedAt: '开始于', retestLastActivity: '最近活动', retestInProgressNote: '复测会话正在验证此漏洞的修复状态', retestEndedNote: '复测会话已结束，尚未写回复测结论', retestOpenSession: '打开复测会话', retestConversationFallback: '复测会话',
    noRetest: '尚未记录复测结论。', close: '关闭', missingEvidence: '证据不完整，未保存原始证据。', empty: '尚未记录此项内容。', metadata: '漏洞信息', id: '漏洞 ID', severity: '严重等级', status: '处理状态', type: '漏洞类型', target: '涉及目标', project: '所属项目', conversation: '来源会话', discovered: '发现时间', updated: '更新时间', contents: '本页目录',
    copied: '已复制', copy: '复制', copyFailed: '复制失败', loading: '正在加载漏洞详情', failed: '无法加载漏洞详情', missingId: '链接中缺少漏洞 ID。', retry: '重试', statusSaved: '状态已更新',
    find: '在页面中查找', findPlaceholder: '查找', findPrevious: '上一个匹配', findNext: '下一个匹配', findClose: '关闭查找', findNoResults: '无结果',
    chainHint: '默认展示证据最完整的一条因果主链；其余相关意图与事实已折叠，需要时展开全部关联。原始工具执行保留在下方。', chainSteps: '主链 {count} 步', chainExpand: '展开全部关联（{count}）', chainCollapse: '只看主链', lineage: '探索链路', noLineage: '尚未记录结构化探索链路，可先查看漏洞报告中的原始证据。', legacyLineage: '当前仅有历史记录中的显式关联，未根据时间或标题推断缺失链路。', lineageError: '无法加载探索链路', lineageExcluded: '部分上游节点超出当前目标范围。', lineagePartial: '未找到以下上游节点。', facts: '关联事实', executions: '原始工具执行', relationships: '事实关系', noFacts: '尚未关联结构化事实，可先查看漏洞报告中的原始证据。', noExecutions: '尚未记录可追溯的执行引用。', source: '来源', open: '查看原始记录', arguments: '调用参数', result: '执行结果', error: '执行错误', unavailable: '部分引用无法读取', limited: '关联链较长，当前展示部分上游事实。', linkHint: '正文中记录的原始内容，按需展开查看。', unknown: '未记录', noImpact: '尚未记录影响说明，请查阅下方复现步骤与证据。',
  },
  en: {
    missingEvidence: 'Incomplete evidence. No original evidence was saved.', back: 'Back', title: 'Finding details', overview: 'Overview', chain: 'Evidence chain', retestSession: 'View retest conversation',
    summary: 'Summary & impact', preconditions: 'Preconditions', steps: 'Reproduction', evidence: 'Evidence / PoC', remediation: 'Remediation', retest: 'Retest notes', aiRetest: 'AI retest', retestResult: 'Retest result', stillVulnerable: 'Still vulnerable', fixed: 'Fixed', inconclusive: 'Inconclusive', noRetestHistory: 'No AI retest result recorded.',
    moreRetestOptions: 'More retest options', retestExisting: 'Retest in existing conversation', retestExistingHint: 'Continue with the existing test context', retestIndependent: 'Retest in new conversation', retestIndependentHint: 'Re-verify in a fresh conversation',
    retestInProgress: 'Retest in progress', retestEnded: 'Ended', retestStartedAt: 'Started', retestLastActivity: 'Last activity', retestInProgressNote: 'The retest conversation is checking whether this finding is fixed', retestEndedNote: 'The retest conversation ended without a recorded result', retestOpenSession: 'Open retest conversation', retestConversationFallback: 'Retest conversation',
    noRetest: 'No retest conclusion recorded.', close: 'Close', empty: 'No content recorded.', metadata: 'Finding information', id: 'Finding ID', severity: 'Severity', status: 'Status', type: 'Vulnerability type', target: 'Target', project: 'Project', conversation: 'Source conversation', discovered: 'Discovered', updated: 'Updated', contents: 'On this page',
    copied: 'Copied', copy: 'Copy', copyFailed: 'Copy failed', loading: 'Loading finding details', failed: 'Unable to load finding', missingId: 'The link has no finding ID.', retry: 'Retry', statusSaved: 'Status updated',
    find: 'Find in page', findPlaceholder: 'Find', findPrevious: 'Previous match', findNext: 'Next match', findClose: 'Close find', findNoResults: 'No results',
    chainHint: 'The default view is the single causal chain with the richest recorded evidence; other related intents and facts stay folded. Original tool executions remain below.', chainSteps: 'Chain · {count} steps', chainExpand: 'Show related records ({count})', chainCollapse: 'Back to chain', lineage: 'Exploration lineage', noLineage: 'No structured exploration lineage is recorded. See the original evidence in the report.', legacyLineage: 'Only explicit legacy references are shown; missing links are never inferred from time or titles.', lineageError: 'Unable to load exploration lineage', lineageExcluded: 'Some upstream nodes are outside the current target scope.', lineagePartial: 'Some upstream nodes are unavailable.', facts: 'Linked facts', executions: 'Original tool executions', relationships: 'Fact relationships', noFacts: 'No structured facts linked. See the original evidence in the report.', noExecutions: 'No traceable execution references recorded.', source: 'Source', open: 'View original record', arguments: 'Arguments', result: 'Result', error: 'Execution error', unavailable: 'Some references are unavailable', limited: 'This is a partial view of a long upstream chain.', linkHint: 'Original recorded content. Expand to inspect.', unknown: 'Not recorded', noImpact: 'No impact statement recorded. See reproduction and evidence below.',
  },
}
type Labels = typeof copy.zh
function normalizedStatus(value: string): AIWorkbenchFindingStatus { return (value === 'confirmed' ? 'in_progress' : value === 'accepted_risk' ? 'ignored' : value) as AIWorkbenchFindingStatus }
function CopyButton({ value, label, l }: { value: string; label?: string; l: Labels }) {
  const [copied, setCopied] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  useEffect(() => () => { if (timer.current) clearTimeout(timer.current) }, [])
  return <Button variant="ghost" size="sm" className="h-8 shrink-0 gap-1.5 text-xs text-muted-foreground" aria-label={label || l.copy} onClick={async () => {
    if (!await copyToClipboard(value)) { toast.error(l.copyFailed); return }
    setCopied(true); if (timer.current) clearTimeout(timer.current); timer.current = setTimeout(() => setCopied(false), 1800)
  }}>{copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}{copied ? l.copied : label || l.copy}</Button>
}

function AffectedAssets({ assets, empty, viewAllLabel }: { assets: string[]; empty: string; viewAllLabel: string }) {
  if (!assets.length) return <>{empty}</>
  if (assets.length === 1) return <>{assets[0]}</>
  return <span className="flex min-w-0 max-w-full items-center gap-1.5">
    <span className="min-w-0 truncate" title={assets[0]}>{assets[0]}</span>
    <Tooltip>
      <TooltipTrigger asChild>
        <button type="button" aria-label={viewAllLabel} className="shrink-0 cursor-help rounded-md border border-border/70 bg-muted/40 px-1.5 py-0.5 text-xs font-normal leading-4 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground">+{assets.length - 1}</button>
      </TooltipTrigger>
      <TooltipContent side="top" className="max-w-md">
        <ul className="space-y-1">{assets.map(asset => <li key={asset} className="break-all font-mono text-[11px] leading-5">{asset}</li>)}</ul>
      </TooltipContent>
    </Tooltip>
  </span>
}

function Markdown({ value, l, projectId, returnHref }: { value: string; l: Labels; projectId?: string; returnHref?: string }) {
  return <ReportContent value={value} language={l === copy.zh ? 'zh' : 'en'} projectId={projectId} returnHref={returnHref} />
}

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return <section id={id} className="scroll-mt-6 rounded-2xl border border-border bg-card p-5 sm:p-6"><h2 className="mb-4 text-[15px] font-semibold">{title}</h2>{children}</section>
}

function FindingFactsDrawer({ facts, l, onClose, projectId, returnHref }: { facts: AIWorkbenchFindingReport['facts']; l: Labels; onClose: () => void; projectId?: string; returnHref?: string }) {
  return <aside aria-label={l.facts} className={explorationStyles.details}>
    <div className="mb-5 flex items-center justify-between"><h2 className="text-base font-semibold">{l.facts}</h2><Button variant="ghost" size="icon" aria-label={l.close} onClick={onClose}>×</Button></div>
    {facts.length ? <ol className="space-y-5">{facts.map((fact, index) => <li key={fact.factKey} className="rounded-xl border border-border bg-muted/10 p-4"><div className="flex items-start gap-3"><span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-border text-xs text-muted-foreground">{index + 1}</span><div className="min-w-0"><h3 className="text-sm font-semibold leading-6">{fact.summary}</h3><div className="my-2 flex flex-wrap gap-2 text-xs text-muted-foreground"><Badge variant="outline" className="font-normal">{fact.confidence}</Badge><span>{formatDateTime(fact.createdAt)}</span></div><p className="break-all font-mono text-xs text-muted-foreground">{fact.factKey}</p>{fact.sourceConversationId && <Link href={`/ai/workbench?session=${encodeURIComponent(fact.sourceConversationId)}`} className="mt-2 inline-flex items-center gap-1 text-xs underline underline-offset-4">{l.conversation}<ArrowUpRight className="h-3 w-3" /></Link>}</div></div>{fact.body && <details className="mt-4 rounded-lg border p-3"><summary className="cursor-pointer text-sm">{l.open}</summary><div className="mt-3"><Markdown value={fact.body} l={l} projectId={projectId} returnHref={returnHref} /></div></details>}</li>)}</ol> : <p className="text-sm text-muted-foreground">{l.noFacts}</p>}
  </aside>
}

export default function FindingDetailClient() {
  const params = useSearchParams()
  const id = params.get('id') || ''
  if (params.get('source') === 'web' || params.get('source') === 'js') return <ScanFindingDetailClient key={params.toString()} />
  return <FindingDetailContent key={id} id={id} back={findingReturnHref(params.get('from'))} />
}

function FindingDetailContent({ id, back }: { id: string; back: string }) {
  const { language, t } = useI18n()
  const router = useRouter()
  const labels = getFindingLabels(t.vulnerabilityManagement)
  const l = copy[language]
  const findLabels = useMemo<FindInPageLabels>(() => ({
    label: l.find, placeholder: l.findPlaceholder, previous: l.findPrevious, next: l.findNext, close: l.findClose, noResults: l.findNoResults,
  }), [l])
  const [data, setData] = useState<AIWorkbenchFindingReport | null>(null)
  const canonicalID = data?.view.id || id
  const [loading, setLoading] = useState(Boolean(id))
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [tab, setTab] = useState('overview')
  const [lineage, setLineage] = useState<AIWorkbenchFindingLineage | null>(null)
  const [lineageError, setLineageError] = useState('')
  const [lineageSelected, setLineageSelected] = useState<string | null>(null)
  const [lineageReload, setLineageReload] = useState(0)
  const [chainExpanded, setChainExpanded] = useState(false)
  // Evidence chain: one causal path with the richest evidence, related records folded.
  const chainView = useMemo(() => lineage ? buildFindingChainView(lineage, canonicalID) : null, [lineage, canonicalID])
  const fullLineageGraph = useMemo(() => lineage ? buildFindingLineageGraph(lineage) : { nodes: [], edges: [] }, [lineage])
  const showFullLineage = chainExpanded || !chainView || chainView.fallback
  const lineageFindingSelected = lineageSelected === `finding:${canonicalID}`
  const relatedCount = chainView ? chainView.relatedVisible + chainView.relatedEvidence : 0
  const pageRef = useRef<HTMLDivElement>(null)
  const generation = useRef(0)
  const load = useCallback((signal?: AbortSignal) => {
    const request = ++generation.current
    if (!id) return Promise.resolve()
    return getAIWorkbenchFinding(id)
      .then(next => { if (!signal?.aborted && request === generation.current) setData(next) })
      .catch((e: unknown) => { if (!signal?.aborted && request === generation.current) { setData(null); setError(workbenchErrorMessage(e, t.aiWorkbench, l.failed)) } })
      .finally(() => { if (!signal?.aborted && request === generation.current) setLoading(false) })
  }, [id, l, t.aiWorkbench])
  useEffect(() => { const controller = new AbortController(); void load(controller.signal); return () => controller.abort() }, [load])
  useEffect(() => {
    if (tab !== 'chain' || !id) return
    const controller = new AbortController()
    void getAIWorkbenchFindingLineage(id)
      .then(next => { if (!controller.signal.aborted) setLineage(next) })
      .catch((e: unknown) => { if (!controller.signal.aborted) { setLineage(null); setLineageError(workbenchErrorMessage(e, t.aiWorkbench, l.lineageError)) } })
    return () => controller.abort()
  }, [id, l.lineageError, tab, t.aiWorkbench, lineageReload])
  const lineageLoading = tab === 'chain' && !lineage && !lineageError
  const resetLineage = () => {
    setLineage(null)
    setLineageError('')
    setLineageReload(value => value + 1)
  }
  const reload = () => { setLoading(true); setError(''); resetLineage(); void load() }
  const displayError = id ? error : l.missingId
  const changeStatus = async (status: string) => {
    setSaving(true)
    try { const next = await updateAIWorkbenchFindingStatus(id, status as AIWorkbenchFindingStatus); setData(previous => previous ? { ...previous, view: { ...previous.view, ...next } } : previous); toast.success(l.statusSaved) }
    catch (e) { toast.error(workbenchErrorMessage(e, t.aiWorkbench, l.failed)) } finally { setSaving(false) }
  }
  const exportFinding = async (format: ReportExportFormat) => {
    if (!data || exporting) return
    setExporting(true)
    const toastId = toast.loading(t.vulnerabilityManagement.exportingReport)
    try {
      const report = await exportAIWorkbenchFindingReports([canonicalID], data.view.name, format, 'detail')
      const state = await saveReportBlob(report.blob, report.filename, format)
      if (state === 'saved') toast.success(t.vulnerabilityManagement.reportExported, { id: toastId })
      else toast.dismiss(toastId)
    } catch (e) {
      toast.error(workbenchErrorMessage(e, t.aiWorkbench, t.vulnerabilityManagement.reportExportFailed), { id: toastId })
    } finally {
      setExporting(false)
    }
  }
  const f = data?.view
  const affectedAssets = findingAssets(f?.rawTarget, f?.url)
  const status = f ? normalizedStatus(f.status) : 'open'
  const sections = ['summary', 'preconditions', 'steps', 'evidence', 'remediation'] as const
  return <div ref={pageRef} className={styles.page}>
    <FindInPage containerRef={pageRef} labels={findLabels} />
    <FindingHeader back={back} title={f?.name || l.title} severity={f?.severity} status={status}
      saving={saving} onStatus={changeStatus}
      actions={<>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" disabled={!f || exporting}>
              {exporting ? <Loader2 className="animate-spin" /> : <Download />}
              {language === 'zh' ? '导出' : 'Export'}
              <ChevronDown />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-48">
            <DropdownMenuItem onSelect={() => void exportFinding('markdown')}>
              <FileText className="mr-2 h-4 w-4" />{t.vulnerabilityManagement.exportMarkdown}
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => void exportFinding('html')}>
              <Globe className="mr-2 h-4 w-4" />{t.vulnerabilityManagement.exportHTML}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <div role="group" aria-label={l.aiRetest} className="inline-flex items-stretch">
          <Button size="sm" className="relative rounded-r-none pr-2.5 focus-visible:z-10" disabled={!f} onClick={() => router.push(findingRetestHref(canonicalID))}><Sparkles />{l.aiRetest}</Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="sm" aria-label={l.moreRetestOptions} title={l.moreRetestOptions} className="relative rounded-l-none border-l border-primary-foreground/25 px-2.5 focus-visible:z-10" disabled={!f}><ChevronDown /></Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-64">
              <DropdownMenuItem className="items-start gap-2.5 py-2" onSelect={() => router.push(findingRetestHref(canonicalID))}>
                <RotateCcw className="mt-0.5" />
                <span className="flex min-w-0 flex-col gap-0.5 whitespace-normal">
                  <span className="text-sm font-medium">{l.retestExisting}</span>
                  <span className="text-xs font-normal leading-4 text-muted-foreground">{l.retestExistingHint}</span>
                </span>
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem className="items-start gap-2.5 py-2" onSelect={() => router.push(findingRetestHref(canonicalID, true))}>
                <Plus className="mt-0.5" />
                <span className="flex min-w-0 flex-col gap-0.5 whitespace-normal">
                  <span className="text-sm font-medium">{l.retestIndependent}</span>
                  <span className="text-xs font-normal leading-4 text-muted-foreground">{l.retestIndependentHint}</span>
                </span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </>}>
      {f && data && <>
        <Meta label={l.type}>{f.vulnerabilityType || l.unknown}</Meta>
        <Meta label={language === 'zh' ? '影响资产' : 'Affected asset'}><AffectedAssets assets={affectedAssets} empty={l.unknown} viewAllLabel={language === 'zh' ? `查看全部 ${affectedAssets.length} 个影响资产` : `View all ${affectedAssets.length} affected assets`} /></Meta>
        <Meta label={l.project}>{data.project.name}</Meta>
        <Meta label={l.discovered}>{formatDateTime(f.createdAt)}</Meta>
        <FindingID id={canonicalID} />
        <Meta label={l.updated}>{formatDateTime(f.updatedAt)}</Meta>
        <Meta label={l.conversation} wide>{data.conversation
          ? <Link className="inline-flex w-fit max-w-full items-center gap-1 text-primary hover:underline" title={data.conversation.title || data.conversation.id} href={`/ai/workbench?session=${encodeURIComponent(data.conversation.id)}`}>
              <span className="line-clamp-1 min-w-0">{data.conversation.title || data.conversation.id}</span><ArrowUpRight className="size-3.5 shrink-0" />
            </Link>
          : l.unknown}</Meta>
      </>}
    </FindingHeader>
    {loading && !data ? <div role="status" className="flex items-center justify-center gap-3 p-16 text-sm text-muted-foreground"><Loader2 className="h-5 w-5 animate-spin" />{l.loading}</div> : displayError ? <div role="alert" className="m-6 rounded-xl border bg-card p-8 text-center"><h2 className="font-semibold">{l.failed}</h2><p className="my-3 text-sm text-muted-foreground">{displayError}</p>{id && <Button variant="outline" onClick={reload}>{l.retry}</Button>}</div> : f && data && <Tabs value={tab} onValueChange={value => { if (value === 'chain') resetLineage(); setTab(value) }} className="gap-0">
      <ReportTabs chain />
      <main className="min-w-0">
          <TabsContent value="overview" className={cn("mt-0", styles.report)}>
            {sections.map(section => {
              const value = section === 'summary' ? f.impact : section === 'steps' ? f.reproductionSteps : section === 'remediation' ? f.remediation : f[section]
              return <section key={section} id={`finding-${section}`} className={styles.section}>
                <div className={styles.sectionHeader}><h2>{l[section]}</h2>{value?.trim() && <CopyButton value={value} label={language === 'zh' ? '复制本节' : 'Copy section'} l={l} />}</div>
                {value?.trim()
                  ? <ReportContent section={section} value={value} language={language} projectId={data.project.id} returnHref={back} />
                  : section === 'evidence'
                    ? <p className={styles.emptyEvidence}><Info className="size-4 shrink-0" />{l.missingEvidence}</p>
                    : <p className="text-sm leading-7 text-muted-foreground">{section === 'summary' ? l.noImpact : l.empty}</p>}
              </section>
            })}
            {!!data.dispositions?.length && <section className={styles.section}>
              <div className={styles.sectionHeader}><h2>{language === 'zh' ? '处置记录' : 'Disposition history'}</h2></div>
              <ol className="space-y-4">{data.dispositions.map(item => <li key={item.id} className="rounded-lg border border-border bg-muted/20 p-4">
                <p className="text-sm font-medium">{labels.status[normalizedStatus(item.previousStatus)] || item.previousStatus} → {labels.status[normalizedStatus(item.status)] || item.status}</p>
                <p className="mt-1 text-xs text-muted-foreground">{formatDateTime(item.createdAt)} · {item.actor || '—'}</p>
                {item.note && <p className="mt-3 whitespace-pre-wrap break-words text-sm">{item.note}</p>}
              </li>)}</ol>
            </section>}
          </TabsContent>
          <TabsContent value="retest" className={styles.report}>
            {f.retestNotes?.trim() && <section className={styles.section}>
              <div className={styles.sectionHeader}><h2>{l.retest}</h2><CopyButton value={f.retestNotes} l={l} /></div>
              <Markdown value={f.retestNotes} l={l} projectId={data.project.id} returnHref={back} />
            </section>}
            <div className="space-y-3">
              {(data.retestSessions ?? []).filter((item) => !item.completed).map((item) => {
                  const active = item.active
                  return <article key={item.id} className={cn('rounded-xl border p-4', active ? 'border-primary/45 bg-primary/[0.055]' : 'border-border bg-muted/10')}><div className="flex flex-wrap items-center justify-between gap-2"><Badge variant="outline" className={cn('gap-1.5', active ? 'border-primary/40 bg-primary/10 text-primary' : 'border-border bg-muted/40 text-muted-foreground')}>{active ? <Loader2 className="h-3 w-3 animate-spin" /> : null}{active ? l.retestInProgress : l.retestEnded}</Badge><span className="text-xs text-muted-foreground">{l.retestStartedAt} {formatDateTime(item.createdAt)}</span></div><p className="mt-3 whitespace-pre-wrap break-words text-sm leading-6">{item.conversationTitle || item.findingTitle || l.retestConversationFallback}</p><p className="mt-1 text-xs leading-6 text-muted-foreground">{active ? l.retestInProgressNote : l.retestEndedNote} · {l.retestLastActivity} {formatDateTime(item.conversationUpdatedAt)}</p><Link href={`/ai/workbench?session=${encodeURIComponent(item.conversationId)}`} className="mt-3 inline-flex h-8 items-center gap-1.5 rounded-md border border-primary/40 bg-primary/10 px-3 text-xs font-medium text-primary">{l.retestOpenSession}<ArrowUpRight className="h-3.5 w-3.5" /></Link></article>
                })}{data.retests?.length ? data.retests.map((item) => {
                  const resultLabel = item.result === 'still_vulnerable' ? l.stillVulnerable : item.result === 'fixed' ? l.fixed : l.inconclusive
                  const resultClass = item.result === 'fixed' ? 'border-green-500/30 bg-green-500/10 text-green-700 dark:text-green-300' : item.result === 'still_vulnerable' ? 'border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-300' : 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-200'
                  return <article key={item.id} className="rounded-xl border border-border bg-muted/10 p-4"><div className="flex flex-wrap items-center justify-between gap-2"><Badge variant="outline" className={resultClass}>{resultLabel}</Badge><time className="text-xs text-muted-foreground">{formatDateTime(item.createdAt)}</time></div><p className="mt-3 whitespace-pre-wrap break-words text-sm leading-6">{item.summary}</p>{item.conversationId && <Link href={`/ai/workbench?session=${encodeURIComponent(item.conversationId)}`} className="mt-2 inline-flex items-center gap-1 text-xs text-muted-foreground underline underline-offset-4">{l.retestSession}<ArrowUpRight className="h-3 w-3" /></Link>}{item.evidence && <details className="mt-3 rounded-lg border border-border/70 p-3"><summary className="cursor-pointer text-xs text-muted-foreground">{l.evidence}</summary><div className="mt-3"><Markdown value={item.evidence} l={l} projectId={data.project.id} returnHref={back} /></div></details>}</article>
                }) : !data.retestSessions?.some(item => !item.completed) && !f.retestNotes?.trim() && <p className="text-sm text-muted-foreground">{l.noRetestHistory}</p>}
            </div>
          </TabsContent>
          <TabsContent value="chain" className="mt-0 space-y-5">
            <p className="px-1 text-sm leading-6 text-muted-foreground">{l.chainHint}</p>
            {lineageError && <div role="alert" className="rounded-xl border border-amber-500/25 bg-amber-500/5 p-4 text-sm"><p>{lineageError}</p><Button variant="outline" size="sm" className="mt-3" onClick={resetLineage}>{l.retry}</Button></div>}
            {lineageLoading && !lineage && <div role="status" className="flex min-h-[420px] items-center justify-center rounded-2xl border border-border bg-card text-sm text-muted-foreground"><Loader2 className="mr-2 h-4 w-4 animate-spin" />{l.loading}</div>}
            {!lineageLoading && lineage && lineage.nodes.length > 0 && <>
              {lineage.mode === 'explicit_legacy' && <div className="rounded-xl border border-amber-500/25 bg-amber-500/5 p-4 text-sm text-muted-foreground">{l.legacyLineage}</div>}
              {(lineage.missingRefs?.length || lineage.excludedRefs?.length || lineage.truncated) ? <div className="rounded-xl border border-amber-500/25 bg-amber-500/5 p-4 text-sm">
                {lineage.truncated && <p>{l.limited}</p>}
                {!!lineage.excludedRefs?.length && <p>{l.lineageExcluded}</p>}
                {!!lineage.missingRefs?.length && <p>{l.lineagePartial}</p>}
                {lineage.missingRefs?.map(ref => <p key={ref} className="mt-2 break-all font-mono text-xs text-muted-foreground">{ref}</p>)}
              </div> : null}
              <section id="finding-lineage" className="overflow-hidden rounded-2xl border border-border bg-card">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-4">
                  <div className="flex flex-wrap items-baseline gap-3"><h2 className="text-[15px] font-semibold">{l.lineage}</h2>{chainView && !chainView.fallback && <span className="text-xs text-muted-foreground">{l.chainSteps.replace('{count}', String(chainView.chainLength))}</span>}</div>
                  {chainView && !chainView.fallback && <Button variant="outline" size="sm" onClick={() => setChainExpanded(value => !value)}>{showFullLineage ? l.chainCollapse : l.chainExpand.replace('{count}', String(relatedCount))}</Button>}
                </div>
                <div className="relative min-h-[560px]"><ExplorationGraphView upstreamGraph={fullLineageGraph} graph={showFullLineage ? fullLineageGraph : chainView!.graph} selected={lineageSelected} onSelect={setLineageSelected} returnHref={findingDetailHref(canonicalID, back)} showAllRelations showRelationToggle={chainExpanded} hideDetails={lineageFindingSelected} detailPanel={lineageFindingSelected ? <FindingFactsDrawer facts={data.facts} l={l} onClose={() => setLineageSelected(null)} projectId={data.project.id} returnHref={back} /> : undefined} showFactLegend={false} fitKey={showFullLineage ? 'full' : 'chain'} projectId={data.project.id} /></div>
              </section>
            </>}
            {!lineageLoading && lineage && lineage.nodes.length === 1 && lineage.mode === 'empty' && <p className="px-1 text-sm text-muted-foreground">{l.noLineage}</p>}
            {(data.missingEvidenceRefs.length > 0 || data.chainTruncated) && <div className="rounded-xl border border-amber-500/25 bg-amber-500/5 p-4 text-sm"><p>{data.chainTruncated ? l.limited : l.unavailable}</p>{data.missingEvidenceRefs.map(ref => <p key={ref} className="mt-2 break-all font-mono text-xs text-muted-foreground">{ref}</p>)}</div>}
          </TabsContent>
        </main>
    </Tabs>}
  </div>
}
