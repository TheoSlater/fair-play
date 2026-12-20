/**
 * App-wide prompts, callable from anywhere: `await prompt.confirm({...})`.
 *
 * Prompts queue: a second confirm while one is open waits its turn rather
 * than replacing it, so no caller's promise is ever left hanging. Every
 * promise settles exactly once: true when confirmed, false when cancelled,
 * dismissed, or when no <PromptHost> is mounted to ask.
 *
 * With `action`, the prompt stays open while the action runs, shows its
 * error and stays up for another try if it throws, and resolves true only
 * once the action has succeeded.
 */
import type { ReactNode } from "react"

export interface ConfirmOptions {
  title: string
  description?: ReactNode
  /** The confirm button's label. Say what happens: "Clear 4 tracks", not "OK". */
  confirm?: string
  cancel?: string
  /** Styles the confirm button as destructive. */
  destructive?: boolean
  /** Runs on confirm, keeping the prompt open until it settles. */
  action?: () => unknown
}

export interface PendingPrompt {
  id: number
  kind: "confirm"
  options: ConfirmOptions
  settle: (confirmed: boolean) => void
}

let nextId = 1
let queue: PendingPrompt[] = []
let hosts = 0
const listeners = new Set<() => void>()
const notify = () => listeners.forEach((listener) => listener())

function settleWith(id: number, confirmed: boolean, resolve: (value: boolean) => void) {
  return () => {
    if (!queue.some((p) => p.id === id)) return
    queue = queue.filter((p) => p.id !== id)
    notify()
    resolve(confirmed)
  }
}

function confirm(options: ConfirmOptions): Promise<boolean> {
  if (!hosts) {
    console.error("prompt.confirm called with no <PromptHost> mounted", options.title)
    return Promise.resolve(false)
  }
  return new Promise<boolean>((resolve) => {
    const id = nextId++
    queue = [...queue, { id, kind: "confirm", options, settle: (confirmed) => settleWith(id, confirmed, resolve)() }]
    notify()
  })
}

/** Cancels every open and waiting prompt, resolving each false. */
function dismissAll() {
  for (const pending of [...queue]) pending.settle(false)
}

export const prompt = { confirm, dismissAll }

// ── For PromptHost ─────────────────────────────────────────────────────────

export function subscribePrompts(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

export const currentPrompt = (): PendingPrompt | null => queue[0] ?? null

/** Registers a mounted host; prompts with none mounted resolve false at once. */
export function registerPromptHost() {
  hosts++
  return () => {
    hosts--
    // The last host going away can't answer anything still waiting.
    if (!hosts) dismissAll()
  }
}
