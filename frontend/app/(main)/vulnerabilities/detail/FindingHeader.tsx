import type { ReactNode } from 'react'
import Link from 'next/link'
import { ArrowLeft, Copy, FileText, History, Link2 } from 'lucide-react'
import * as Tabs from '@radix-ui/react-tabs'
import toast from 'react-hot-toast'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { copyToClipboard } from '@/lib/clipboard'
import { findingSeverityBadgeClassName } from '@/lib/finding-badge'
import { getFindingLabels } from '@/lib/finding-i18n'
import { useI18n } from '@/lib/i18n'
import type { AIWorkbenchFindingStatus } from '@/lib/api/ai-workbench'
import styles from './report.module.css'

export const dispositions: AIWorkbenchFindingStatus[] = ['open', 'in_progress', 'fixed', 'false_positive', 'duplicate', 'ignored']

export function Meta({ label, children, wide }: { label: string; children: ReactNode; wide?: boolean }) {
  return <div className={wide ? styles.wide : undefined}>
    <dt className="text-xs text-muted-foreground">{label}</dt>
    <dd className="mt-1 min-w-0 text-sm font-medium leading-5 [overflow-wrap:anywhere]">{children}</dd>
  </div>
}

type Props = {
  back: string
  title: string
  severity?: string
  status: string
  saving: boolean
  onStatus: (value: string) => void
  badges?: ReactNode
  actions: ReactNode
  children: ReactNode
}

export function FindingHeader({ back, title, severity, status, saving, onStatus, badges, actions, children }: Props) {
  const { language, t } = useI18n()
  const zh = language === 'zh'
  const labels = getFindingLabels(t.vulnerabilityManagement)
  const statusLabel = zh ? '处理状态' : 'Status'
  return <header>
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Button asChild variant="ghost" size="sm" className="-ml-2">
        <Link href={back}><ArrowLeft />{back.startsWith('/vulnerabilities') ? (zh ? '漏洞中心' : 'Findings') : (zh ? '返回' : 'Back')}</Link>
      </Button>
      <div className="flex flex-wrap items-center gap-2">
        {actions}
      </div>
    </div>
    {children && <div className="mt-3 flex flex-wrap items-center gap-2">
        {severity && <Badge variant="outline" className={findingSeverityBadgeClassName(severity)}>{labels.severity[severity] || severity}</Badge>}
        {badges}
        <Select value={status} disabled={saving} onValueChange={onStatus}>
          <SelectTrigger aria-label={statusLabel} className="h-6 gap-1.5 px-2 py-0 text-xs font-medium data-[size=default]:h-6">
            <span className={styles.dot} data-status={status} /><SelectValue />
          </SelectTrigger>
          <SelectContent>{dispositions.map(value => <SelectItem key={value} value={value}>{labels.status[value]}</SelectItem>)}</SelectContent>
        </Select>
    </div>}
    <h1 className="mb-4 mt-2 text-2xl font-semibold leading-tight [overflow-wrap:anywhere] lg:text-[28px]">{title}</h1>
    {children && <dl className={styles.metadata}>{children}</dl>}
  </header>
}

async function copyValue(value: string, zh: boolean) {
  if (await copyToClipboard(value)) toast.success(zh ? '已复制' : 'Copied')
  else toast.error(zh ? '复制失败' : 'Copy failed')
}

export function CopyIconButton({ value, label }: { value: string; label: string }) {
  const zh = useI18n().language === 'zh'
  return <button type="button" aria-label={label} title={label}
    className="grid size-5 shrink-0 cursor-pointer place-items-center rounded text-muted-foreground hover:bg-muted hover:text-primary"
    onClick={() => copyValue(value, zh)}>
    <Copy className="size-3.5" />
  </button>
}

export function FindingID({ id }: { id: string }) {
  const zh = useI18n().language === 'zh'
  const label = zh ? '漏洞编号' : 'Finding ID'
  return <Meta label={label}>
    <div className="flex min-w-0 items-start gap-1.5">
      <span className="min-w-0 select-all break-all font-mono text-xs leading-5">{id}</span>
      <CopyIconButton value={id} label={zh ? '复制完整漏洞编号' : 'Copy full finding ID'} />
    </div>
  </Meta>
}

export function ReportTabs({ chain }: { chain?: boolean }) {
  const zh = useI18n().language === 'zh'
  return <Tabs.List className={styles.tabs}>
    <Tabs.Trigger value="overview"><FileText />{zh ? '漏洞报告' : 'Report'}</Tabs.Trigger>
    {chain && <Tabs.Trigger value="chain"><Link2 />{zh ? '证据链' : 'Evidence chain'}</Tabs.Trigger>}
    <Tabs.Trigger value="retest"><History />{zh ? '复测记录' : 'Retests'}</Tabs.Trigger>
  </Tabs.List>
}
