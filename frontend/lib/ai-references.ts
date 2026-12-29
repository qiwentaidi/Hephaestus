'use client'

import { useEffect, useMemo, useState } from 'react'
import { resolveAIWorkbenchReferences, type AIWorkbenchReferenceResolution } from '@/lib/api/ai-workbench'
import { extractAIReferenceCandidates, type AIReferenceCandidate } from './ai-reference-links'

export type AIReferenceState = Record<string, AIWorkbenchReferenceResolution>

interface CacheEntry {
  value: AIWorkbenchReferenceResolution
  expiresAt: number
}

interface PendingReference {
  projectId: string
  candidate: AIReferenceCandidate
  waiters: Array<(value: AIWorkbenchReferenceResolution) => void>
}

const positiveCacheTTL = 5 * 60 * 1000
const negativeCacheTTL = 30 * 1000
const maxReferencesPerRequest = 100
const cache = new Map<string, CacheEntry>()
const pending = new Map<string, PendingReference>()
const queuedByProject = new Map<string, Set<string>>()
let flushTimer: ReturnType<typeof setTimeout> | null = null

const cacheKey = (projectId: string, key: string) => `${projectId}|${key}`

function cached(projectId: string, key: string): AIWorkbenchReferenceResolution | undefined {
  const entry = cache.get(cacheKey(projectId, key))
  if (!entry) return undefined
  if (entry.expiresAt <= Date.now()) {
    cache.delete(cacheKey(projectId, key))
    return undefined
  }
  return entry.value
}

function notFound(kind: AIReferenceCandidate['kind'], value: string): AIWorkbenchReferenceResolution {
  return { kind, value, status: 'not_found' }
}

function remember(projectId: string, value: AIWorkbenchReferenceResolution) {
  // Failed lookups stay unresolved but are negative-cached briefly, so a newly
  // projected record becomes linkable without a full reload.
  const ttl = value.status === 'resolved' ? positiveCacheTTL : negativeCacheTTL
  cache.set(cacheKey(projectId, `${value.kind}:${value.value}`), { value, expiresAt: Date.now() + ttl })
}

function scheduleFlush() {
  if (flushTimer !== null) return
  flushTimer = setTimeout(() => {
    flushTimer = null
    const queued = new Map(queuedByProject)
    queuedByProject.clear()
    for (const [projectId, keys] of queued) {
      const items = [...keys].map(key => pending.get(key)).filter((item): item is PendingReference => Boolean(item))
      for (let offset = 0; offset < items.length; offset += maxReferencesPerRequest) {
        void sendBatch(projectId, items.slice(offset, offset + maxReferencesPerRequest))
      }
    }
  }, 20)
}

async function sendBatch(projectId: string, items: PendingReference[]) {
  if (!items.length) return
  const settle = (byKey: Map<string, AIWorkbenchReferenceResolution>, cacheResult: boolean) => {
    for (const item of items) {
      const key = cacheKey(projectId, item.candidate.key)
      pending.delete(key)
      const value = byKey.get(item.candidate.key) || notFound(item.candidate.kind, item.candidate.value)
      if (cacheResult) remember(projectId, value)
      for (const waiter of item.waiters) waiter(value)
    }
  }
  try {
    const results = await resolveAIWorkbenchReferences(projectId, items.map(item => ({ kind: item.candidate.kind, value: item.candidate.value })))
    const byKey = new Map<string, AIWorkbenchReferenceResolution>()
    for (const item of results) {
      if (typeof item?.kind === 'string' && typeof item?.value === 'string') byKey.set(`${item.kind}:${item.value}`, item)
    }
    settle(byKey, true)
  } catch {
    // Reference enrichment must never block reading the conclusion.
    settle(new Map(), false)
  }
}

function requested(projectId: string, candidate: AIReferenceCandidate): Promise<AIWorkbenchReferenceResolution> {
  const hit = cached(projectId, candidate.key)
  if (hit) return Promise.resolve(hit)
  const key = cacheKey(projectId, candidate.key)
  let item = pending.get(key)
  if (!item) {
    item = { projectId, candidate, waiters: [] }
    pending.set(key, item)
    let queued = queuedByProject.get(projectId)
    if (!queued) {
      queued = new Set()
      queuedByProject.set(projectId, queued)
    }
    queued.add(key)
    scheduleFlush()
  }
  return new Promise(resolve => item!.waiters.push(resolve))
}

export async function resolveAIReferences(projectId: string, candidates: AIReferenceCandidate[]): Promise<AIReferenceState> {
  const unique = new Map<string, AIReferenceCandidate>()
  for (const candidate of candidates) if (!unique.has(candidate.key)) unique.set(candidate.key, candidate)
  const entries = await Promise.all([...unique.values()].map(async candidate => {
    const value = await requested(projectId, candidate)
    return [candidate.key, value] as const
  }))
  return Object.fromEntries(entries)
}

function cachedState(projectId: string, candidates: AIReferenceCandidate[]): AIReferenceState {
  const out: AIReferenceState = {}
  for (const candidate of candidates) {
    const hit = cached(projectId, candidate.key)
    if (hit) out[candidate.key] = hit
  }
  return out
}

export function useAIReferenceLinks(content: string, projectId?: string): AIReferenceState {
  const candidates = useMemo(() => (projectId ? extractAIReferenceCandidates(content) : []), [content, projectId])
  const [resolvedState, setResolvedState] = useState<{ projectId?: string; map: AIReferenceState }>(() => ({
    projectId,
    map: projectId ? cachedState(projectId, candidates) : {},
  }))
  useEffect(() => {
    if (!projectId || !candidates.length) return
    let active = true
    void resolveAIReferences(projectId, candidates).then(next => {
      if (active) setResolvedState({ projectId, map: next })
    })
    return () => {
      active = false
    }
  }, [projectId, candidates])
  return projectId && resolvedState.projectId === projectId ? resolvedState.map : {}
}
