import {
  FileCode2,
  Fingerprint,
  FolderTree,
  GitBranch,
  Network,
  Shield,
  type LucideIcon,
} from 'lucide-react'
import type { ScanVersion } from './types'

export type HistoryMetricKey =
  | 'fingerprint'
  | 'port'
  | 'directory'
  | 'subdomain'
  | 'webVulnerability'
  | 'jsVulnerability'
  | 'vulnerability'

export interface HistoryMetricMeta {
  key: HistoryMetricKey
  icon: LucideIcon
  /** Bar / dot color used in comparison visuals. */
  color: string
  /** Vulnerability metrics get semantic delta colors. */
  isVulnerability?: boolean
}

export const HISTORY_METRICS: Record<HistoryMetricKey, HistoryMetricMeta> = {
  fingerprint: { key: 'fingerprint', icon: Fingerprint, color: '#3e63dd' },
  port: { key: 'port', icon: Network, color: '#2f9e63' },
  directory: { key: 'directory', icon: FolderTree, color: '#0891b2' },
  subdomain: { key: 'subdomain', icon: GitBranch, color: '#0d9488' },
  webVulnerability: {
    key: 'webVulnerability',
    icon: Shield,
    color: '#d9730d',
    isVulnerability: true,
  },
  jsVulnerability: {
    key: 'jsVulnerability',
    icon: FileCode2,
    color: '#7c3aed',
    isVulnerability: true,
  },
  vulnerability: { key: 'vulnerability', icon: Shield, color: '#d9730d', isVulnerability: true },
}

const SCAN_TYPE_METRICS: Record<string, HistoryMetricKey[]> = {
  combination: [
    'fingerprint',
    'port',
    'subdomain',
    'directory',
    'webVulnerability',
    'jsVulnerability',
  ],
  webscan: ['fingerprint', 'webVulnerability'],
  portscan: ['port'],
  crack: ['port', 'webVulnerability'],
  dirscan: ['directory'],
  subdomain: ['subdomain'],
  jsscan: ['jsVulnerability'],
}

/** Metrics shown in the version list summary, in priority order. */
const LIST_METRIC_PRIORITY: HistoryMetricKey[] = [
  'fingerprint',
  'port',
  'webVulnerability',
  'subdomain',
  'directory',
  'jsVulnerability',
  'vulnerability',
]

export function getMetricKeys(scanType?: string): HistoryMetricKey[] {
  const keys = scanType ? SCAN_TYPE_METRICS[scanType] : undefined
  if (keys?.length) return keys
  return ['fingerprint', 'port', 'vulnerability']
}

/** The detail KPI strip omits directory results and the legacy vuln alias. */
export function getKpiKeys(scanType?: string): HistoryMetricKey[] {
  const keys = getMetricKeys(scanType).filter(
    (key) => key !== 'directory' && key !== 'vulnerability',
  )
  return keys.length > 0 ? keys : getMetricKeys(scanType)
}

export function getListMetricKeys(scanType?: string): HistoryMetricKey[] {
  const available = new Set(getMetricKeys(scanType))
  const prioritized = LIST_METRIC_PRIORITY.filter((key) => available.has(key))
  return (prioritized.length > 0 ? prioritized : LIST_METRIC_PRIORITY).slice(0, 3)
}

export function getMetricValue(version: ScanVersion, key: HistoryMetricKey): number {
  switch (key) {
    case 'fingerprint':
      return version.fingerprintCount || 0
    case 'port':
      return version.portCount || 0
    case 'directory':
      return version.dirResultCount || 0
    case 'subdomain':
      return version.subdomainCount || 0
    case 'webVulnerability':
      return version.webVulnCount ?? version.vulnCount ?? 0
    case 'jsVulnerability':
      return version.jsVulnCount || 0
    case 'vulnerability':
      return version.vulnCount || 0
    default:
      return 0
  }
}

export interface MetricDelta {
  direction: 'up' | 'down' | 'flat'
  count: number
  /** Absolute percentage change; null when the previous value was zero. */
  percent: number | null
}

export function getMetricDelta(current: number, previous: number): MetricDelta {
  const count = current - previous
  if (count === 0) return { direction: 'flat', count: 0, percent: 0 }
  const percent = previous > 0 ? Math.abs((count / previous) * 100) : null
  return { direction: count > 0 ? 'up' : 'down', count, percent }
}

export function getVersionDurationMs(version: ScanVersion): number | null {
  if (!version.completedAt) return null
  const start = new Date(version.createdAt).getTime()
  const end = new Date(version.completedAt).getTime()
  if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) return null
  return end - start
}

export function getSeverityTotal(version: ScanVersion): number {
  return (
    (version.criticalCount || 0) +
    (version.highCount || 0) +
    (version.mediumCount || 0) +
    (version.lowCount || 0) +
    (version.infoCount || 0)
  )
}

/** Detail tab that lists findings for this scan type, or null when it has none. */
export function getFindingsTab(scanType?: string): string | null {
  switch (scanType) {
    case 'webscan':
    case 'combination':
    case 'crack':
      return 'vulnerability'
    case 'jsscan':
      return 'vulnerabilities'
    default:
      return null
  }
}

export function isCompletedVersion(version: ScanVersion): boolean {
  return version.status === 'completed' && version.progress >= 100
}

export function getVersionProgressTone(version: ScanVersion): string {
  if (version.status === 'completed') return 'bg-emerald-500'
  if (version.status === 'failed') return 'bg-red-500'
  if (version.status === 'running' || version.status === 'recovering') return 'bg-primary'
  return 'bg-amber-500'
}

export const SEVERITY_ROWS = [
  { key: 'criticalCount', labelKey: 'critical', color: 'var(--color-red-500)' },
  { key: 'highCount', labelKey: 'high', color: 'var(--color-orange-500)' },
  { key: 'mediumCount', labelKey: 'medium', color: 'var(--color-amber-500)' },
  { key: 'lowCount', labelKey: 'low', color: 'var(--color-blue-500)' },
  { key: 'infoCount', labelKey: 'info', color: 'var(--color-slate-500)' },
] as const

export type SeverityKey = (typeof SEVERITY_ROWS)[number]['key']
