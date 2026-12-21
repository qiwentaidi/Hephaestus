'use client'

import Link from 'next/link'
import type { AIWorkbenchProject } from '@/lib/api/ai-workbench'
import { useI18n } from '@/lib/i18n'

export function matchingAIProjects(projects: AIWorkbenchProject[], name: string) {
  const normalized = name.trim()
  return normalized ? projects.filter(project => project.name.trim() === normalized) : []
}

export function AIProjectSelection({ projects, name }: { projects: AIWorkbenchProject[]; name: string }) {
  const { t } = useI18n()
  const matches = matchingAIProjects(projects, name)
  if (!matches.length) return null
  return <div role="alert" className="space-y-2 rounded-md border border-amber-500/30 bg-amber-500/5 p-3 text-sm text-muted-foreground">
    <p>{t.aiPlan.existingProjectHint}</p>
    {matches.map(project => <Link key={project.id} className="block underline underline-offset-4" href={`/ai/workbench/project?project=${encodeURIComponent(project.id)}&tab=plan`}>
      {t.aiPlan.openProject} · {project.name} · {project.id.slice(0, 8)}
    </Link>)}
  </div>
}
