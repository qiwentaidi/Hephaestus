export type AuditMaterialSource = 'upload' | 'download' | 'repository' | 'directory'

export interface APKReport {
  name: string
  size: number
  sha256: string
  package: string
  version: string
  versionCode: string
  permissions: string[]
  configuration: { name: string; value: string }[]
  components: { type: string; name: string; exported: string; permission: string }[]
}

export function auditMaterialRequest(metadata: object, file?: File): RequestInit {
  if (!file) {
    return {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(metadata),
    }
  }
  const body = new FormData()
  body.set('metadata', JSON.stringify(metadata))
  body.set('file', file)
  return { method: 'POST', body }
}
