/**
 * Is Fair Play itself reachable? Only repeated network failures say no: one
 * blip keeps the last good state on screen (legacy noteReachability). An HTTP
 * error means the server answered, so it is reachable.
 */
type Listener = () => void

let failures = 0
let down = false
const listeners = new Set<Listener>()

function set(next: boolean) {
  if (next === down) return
  down = next
  listeners.forEach((listener) => listener())
}

export const reachability = {
  noteSuccess(): void {
    failures = 0
    set(false)
  },
  noteHttpError(): void {
    failures = 0
    set(false)
  },
  noteNetworkFailure(): void {
    failures += 1
    set(failures >= 2)
  },
  isDown: (): boolean => down,
  subscribe: (listener: Listener): (() => void) => {
    listeners.add(listener)
    return () => { listeners.delete(listener) }
  },
  /** Tests only. */
  reset(): void {
    failures = 0
    down = false
  },
}
