import type { Locale } from '@/lib/i18n/locales/zh'
import type { WebScanTask } from '../types'

export function getStatusLabels(t: Locale) {
  return {
    pending: t.vulnScan.statuses.pending,
    running: t.vulnScan.statuses.running,
    pausing: t.vulnScan.statuses.pausing,
    paused: t.vulnScan.statuses.paused,
    recovering: t.vulnScan.statuses.recovering,
    deleting: t.vulnScan.statuses.deleting,
    completed: t.vulnScan.statuses.completed,
    failed: t.vulnScan.statuses.failed,
    cancelled: t.vulnScan.statuses.cancelled,
  }
}

export function getScanTypeLabel(t: Locale, scanType?: string): string {
  switch (scanType) {
    case 'subdomain':
      return t.vulnScan.taskManagement.subdomain
    case 'webscan':
      return t.vulnScan.taskManagement.webscan
    case 'portscan':
      return t.vulnScan.taskManagement.portscan
    case 'crack':
      return t.vulnScan.taskManagement.crack
    case 'dirscan':
      return t.vulnScan.taskManagement.dirscan
    case 'jsscan':
      return t.vulnScan.taskManagement.jsscan
    case 'combination':
      return t.vulnScan.taskManagement.combination
    default:
      return scanType || '—'
  }
}

export function getTriggerLabel(t: Locale, task?: WebScanTask | null): string {
  if (task?.scheduleEnabled) return t.vulnScan.history.triggerSchedule
  if (task?.createdByAI) return t.vulnScan.history.triggerAI
  return t.vulnScan.history.triggerManual
}
