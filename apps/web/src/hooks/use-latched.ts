import { useState } from "react"

/**
 * The last non-null value. A dialog whose content depends on state that
 * clears as it closes (a sign-out, a dismissed prompt) keeps showing that
 * content through its exit animation instead of blanking mid-fade.
 */
export function useLatched<T>(value: T | null | undefined, same: (a: T, b: T) => boolean = Object.is): T | null {
  const [latched, setLatched] = useState<T | null>(value ?? null)
  if (value != null && (latched === null || !same(value, latched))) setLatched(value)
  return value ?? latched
}
