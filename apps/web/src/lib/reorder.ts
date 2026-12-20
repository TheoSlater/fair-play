/**
 * Reordering your own requests. You can only move your tracks among the
 * places your tracks already hold, matching the server (reorder_requests in
 * Fair Play API): everyone else's rows stay exactly where they are.
 */
import type { QueueEntry } from "@/lib/api/types"

/** `queue` with `person`'s entries rearranged into `order` (their ids), others untouched. */
export function placeMine(queue: QueueEntry[], person: string, order: number[]): QueueEntry[] {
  const byId = new Map(queue.filter((e) => e.person === person).map((e) => [e.id, e]))
  const mine = order.map((id) => byId.get(id)).filter((e): e is QueueEntry => e !== undefined)
  if (order.length !== byId.size || new Set(order).size !== byId.size || mine.length !== byId.size) return queue
  let next = 0
  return queue.map((entry) => (entry.person === person ? mine[next++] : entry))
}

export const myOrder = (queue: QueueEntry[], person: string): number[] =>
  queue.filter((e) => e.person === person).map((e) => e.id)

/** Motion proposes a free reorder while dragging; keep only the change in my own order. */
export function constrain(current: QueueEntry[], proposed: QueueEntry[], person: string): QueueEntry[] {
  return placeMine(current, person, myOrder(proposed, person))
}

/** Move one of my entries up (-1) or down (+1) among my own entries. */
export function moveMine(queue: QueueEntry[], person: string, id: number, step: -1 | 1): QueueEntry[] {
  const order = myOrder(queue, person)
  const from = order.indexOf(id)
  const to = from + step
  if (from < 0 || to < 0 || to >= order.length) return queue
  const next = order.slice()
  next.splice(from, 1)
  next.splice(to, 0, id)
  return placeMine(queue, person, next)
}

export const sameOrder = (a: QueueEntry[], b: QueueEntry[]): boolean =>
  a.length === b.length && a.every((entry, i) => entry.id === b[i].id)
