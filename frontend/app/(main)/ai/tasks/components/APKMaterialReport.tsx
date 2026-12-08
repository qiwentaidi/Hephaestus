import type { APKReport } from '@/lib/api/audit-material'
import { useI18n } from '@/lib/i18n'

export function APKMaterialReport({ report }: { report: APKReport }) {
  const { t } = useI18n()
  const copy = t.aiPlan
  return <section className="min-w-0 space-y-3 rounded-lg border p-3" aria-live="polite">
    <h3 className="text-sm font-medium">{copy.apkResult}</h3>
    <p className="break-all text-sm font-medium">{report.package}</p>
    <p className="break-all text-xs text-muted-foreground">
      {report.name} · {(report.size / (1024 * 1024)).toFixed(2)} MiB
      {(report.version || report.versionCode) && ` · ${[report.version, report.versionCode].filter(Boolean).join(' / ')}`}
    </p>
    <p className="break-all font-mono text-xs">SHA-256 {report.sha256}</p>
    <p className="text-xs text-muted-foreground">{copy.apkEvidence} · AndroidManifest.xml</p>
    <dl className="space-y-1 text-xs">
      {report.configuration.map(({ name, value }) => (
        <div key={name} className="flex flex-wrap justify-between gap-2">
          <dt className="font-mono">{name}</dt><dd className="break-all">{value || copy.apkUndeclared}</dd>
        </div>
      ))}
    </dl>
    <details className="text-xs">
      <summary className="cursor-pointer font-medium">{copy.apkPermissions} ({report.permissions.length})</summary>
      <ul className="mt-2 space-y-1 break-all font-mono">
        {report.permissions.map((permission, index) => <li key={index}>{permission}</li>)}
      </ul>
    </details>
    <details className="text-xs">
      <summary className="cursor-pointer font-medium">{copy.apkComponents} ({report.components.length})</summary>
      <ul className="mt-2 space-y-2 break-all">
        {report.components.map((component, index) => <li key={index}>
          <div className="font-mono">{component.name}</div>
          <div className="text-muted-foreground">
            {component.type} · exported={component.exported || copy.apkUndeclared}
            {component.permission && ` · permission=${component.permission}`}
          </div>
        </li>)}
      </ul>
    </details>
  </section>
}
