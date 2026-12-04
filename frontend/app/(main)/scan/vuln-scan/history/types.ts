export interface ScanVersion {
  version: number
  status: string
  progress: number
  createdAt: string
  completedAt?: string
  fingerprintCount: number
  portCount: number
  dirResultCount?: number
  subdomainCount?: number
  vulnCount: number
  webVulnCount?: number
  jsVulnCount?: number
  criticalCount: number
  highCount: number
  mediumCount: number
  lowCount: number
  infoCount: number
  resultCount?: number
}

export interface VersionHistoryResponse {
  taskId: string
  taskName: string
  scanType: string
  versions: ScanVersion[]
}
