import { useState } from "react"
import { CaretDownIcon, XIcon } from "@phosphor-icons/react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { useRetryRequest } from "@/hooks/use-server"
import { useIdentity } from "@/providers/identity"
import type { FailedRequest } from "@/lib/api/types"

const KEY = "fair-play-dismissed-errors"
function remembered(): number[] {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(KEY) || "[]")
    return Array.isArray(value) ? value.filter((id): id is number => typeof id === "number").slice(-200) : []
  } catch { return [] }
}

/** Failed requests stay available to their owner; dismissal only hides this device's notice. */
export function FailedRequests({ failed }: { failed: FailedRequest[] }) {
  const { identity } = useIdentity()
  const retry = useRetryRequest()
  const [dismissed, setDismissed] = useState(remembered)
  const visible = failed.filter((item) => !dismissed.includes(item.id))
  const dismiss = (ids: number[]) => {
    const next = [...new Set([...dismissed, ...ids])].slice(-200)
    setDismissed(next)
    try { localStorage.setItem(KEY, JSON.stringify(next)) } catch { /* Retain dismissal for this visit. */ }
  }
  if (!visible.length) return null
  return <details className="group mt-5 border-t border-border/60 px-2 pt-3">
    <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 text-sm text-muted-foreground [&::-webkit-details-marker]:hidden">
      <CaretDownIcon className="size-4 shrink-0 group-open:rotate-180" aria-hidden="true" />
      {visible.length} {visible.length === 1 ? "track couldn’t" : "tracks couldn’t"} play
    </summary>
    <p className="mb-2 text-xs text-muted-foreground">Dismiss hides the notice on this device. Only the requester can retry.</p>
    <ul className="grid gap-3" aria-label="Failed requests">
      {visible.map((item) => <li key={item.id} className="rounded-xl bg-muted/30 px-3 py-2">
        <div className="flex min-w-0 items-start gap-2">
          <p className="min-w-0 flex-1 py-2 text-sm font-medium [overflow-wrap:anywhere]">{item.track.title}</p>
          {item.person === identity?.id && <Button variant="ghost" size="sm" disabled={retry.isPending} aria-label={`Retry ${item.track.title}`} onClick={() => retry.mutate(item.id, { onError: (error) => toast(error.message) })}>Retry</Button>}
          <Button variant="ghost" size="icon" className="shrink-0" aria-label={`Dismiss error for ${item.track.title}`} onClick={() => dismiss([item.id])}><XIcon aria-hidden="true" /></Button>
        </div>
        <p className="pb-1 text-sm text-muted-foreground [overflow-wrap:anywhere]">{item.error}</p>
      </li>)}
    </ul>
    <Button variant="ghost" size="sm" className="mt-2" onClick={() => dismiss(visible.map((item) => item.id))}>Dismiss all errors</Button>
  </details>
}
