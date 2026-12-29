'use client'

import { useSyncExternalStore } from 'react'
import { getExecutorUpdate, type ExecutorUpdate } from './api/execution'

const listeners = new Set<() => void>()
const initial = { info: null as ExecutorUpdate | null, failed: false, checking: false }
let state = initial
let request: Promise<void> | undefined
let timer: ReturnType<typeof setTimeout> | undefined
export const updating = (phase?: string) => !!phase && ['pulling', 'waiting', 'restarting', 'verifying'].includes(phase)

function publish(next: typeof state) {
  state = next
  listeners.forEach(notify => notify())
}

export function refreshExecutor(force = false, afterChange = false): Promise<void> {
  if (request) return force || afterChange ? request.then(() => refreshExecutor(force)) : request
  clearTimeout(timer)
  publish({ ...state, checking: force })
  request = getExecutorUpdate(force).then(info => publish({ info, failed: false, checking: false }))
    .catch(() => publish({ ...state, checking: false, failed: true }))
    .finally(() => {
      request = undefined
      if (listeners.size) {
        const retry = state.failed || state.info?.pendingImage || (state.info?.configured && !state.info.latest)
        const next = (state.info?.checked || Date.now()) + 12 * 3600000
        const interval = updating(state.info?.job.phase) ? 2500 : retry ? 60000 : Math.max(60000, Math.min(12 * 3600000, next - Date.now()))
        timer = setTimeout(() => void refreshExecutor(), interval)
      }
    })
  return request
}

function onFocus() { void refreshExecutor() }
function subscribe(notify: () => void) {
  listeners.add(notify)
  if (listeners.size === 1) {
    window.addEventListener('focus', onFocus)
    void refreshExecutor()
  }
  return () => {
    listeners.delete(notify)
    if (!listeners.size) {
      clearTimeout(timer)
      window.removeEventListener('focus', onFocus)
    }
  }
}
export function useExecutorUpdate() {
  return useSyncExternalStore(subscribe, () => state, () => initial)
}
