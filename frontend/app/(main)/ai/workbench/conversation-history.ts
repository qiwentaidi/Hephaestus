import type { AIWorkbenchConversationTurn } from '@/lib/api/ai-workbench'

// New snapshots replace overlapping bodies, while already fetched history remains
// available. The authoritative index also orders same-timestamp rounds correctly.
export function mergeConversationTurns(
  cached: AIWorkbenchConversationTurn[],
  incoming: AIWorkbenchConversationTurn[],
  index: ReadonlyArray<{ id: string }>,
): AIWorkbenchConversationTurn[] {
  const byId = new Map(cached.map(turn => [turn.id, turn]))
  for (const turn of incoming) byId.set(turn.id, turn)
  if (index.length) return index.flatMap(entry => {
    const turn = byId.get(entry.id)
    return turn ? [turn] : []
  })
  return [...byId.values()]
}

export function readingTurnId(
  items: ReadonlyArray<{ index: number; start: number }>,
  rows: ReadonlyArray<{ key: string; kind: string }>,
  readingOffset: number,
  atBottom: boolean,
): string | null {
  const candidates = items.filter(item => rows[item.index]?.kind === 'turn' || rows[item.index]?.kind === 'legacy')
  if (!candidates.length) return null
  let current = candidates[0]
  for (const item of candidates) {
    if (!atBottom && item.start > readingOffset) break
    current = item
  }
  return rows[current.index].key
}

const optimisticTurnPrefix = 'optimistic-'

// A send appends an optimistic turn before the server has projected the user
// message. Snapshot replies carry the authoritative turn list, so replacing the
// local list verbatim would drop that question again — from the transcript and
// the rail — until the server side catches up. Keep the pending turn until a
// snapshot ends with a turn that is not the pre-send tail (the acknowledgement).
// This mirrors DSH's chat view, which keeps a submission echo (pendingSubmissions)
// until the durable user node carrying the same request id is observed.
export function preservePendingOptimisticTurn(
  previous: AIWorkbenchConversationTurn[],
  incoming: AIWorkbenchConversationTurn[],
): AIWorkbenchConversationTurn[] {
  const pending = previous.filter(turn => turn.id.startsWith(optimisticTurnPrefix))
  if (!pending.length) return incoming
  if (pending.some(turn => incoming.some(next => next.id === turn.id))) return incoming
  const tailBeforeSend = dropOptimisticTurns(previous).at(-1)?.id ?? null
  if (incoming.length && incoming[incoming.length - 1]?.id !== tailBeforeSend) return incoming
  return [...incoming, ...pending]
}

// A rejected or failed send must not leave its optimistic question behind.
export function dropOptimisticTurns(turns: AIWorkbenchConversationTurn[]): AIWorkbenchConversationTurn[] {
  return turns.filter(turn => !turn.id.startsWith(optimisticTurnPrefix))
}
