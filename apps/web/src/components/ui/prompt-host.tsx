/**
 * Shows the prompts asked for with `prompt.confirm` (see lib/prompt.ts), one
 * at a time. Mount once near the root. Over an open sheet the dialog portals
 * into it like any other (see portal-layer.ts), so focus stays trapped right.
 */
import { useEffect, useState, useSyncExternalStore } from "react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "@/components/ui/dialog"
import { Spinner } from "@/components/ui/spinner"
import { useLatched } from "@/hooks/use-latched"
import { currentPrompt, registerPromptHost, subscribePrompts, type PendingPrompt } from "@/lib/prompt"

export function PromptHost() {
  useEffect(registerPromptHost, [])
  const current = useSyncExternalStore(subscribePrompts, currentPrompt, () => null)
  // Keep the last prompt's words up through the closing fade.
  const shown = useLatched(current)
  return (
    <Dialog open={!!current} onOpenChange={(open) => { if (!open && current && !busy.has(current.id)) current.settle(false) }}>
      {shown && <ConfirmBody key={shown.id} pending={shown} />}
    </Dialog>
  )
}

/** Prompts whose action is running: they can't be dismissed until it settles. */
const busy = new Set<number>()

function ConfirmBody({ pending }: { pending: PendingPrompt }) {
  const { options, settle, id } = pending
  const [running, setRunning] = useState(false)
  const [error, setError] = useState("")
  useEffect(() => () => { busy.delete(id) }, [id])

  async function accept() {
    if (running) return
    if (!options.action) {
      settle(true)
      return
    }
    setRunning(true)
    setError("")
    busy.add(id)
    try {
      await options.action()
      busy.delete(id)
      settle(true)
    } catch (caught) {
      busy.delete(id)
      setRunning(false)
      setError(caught instanceof Error && caught.message ? caught.message : "That didn’t work. Try again.")
    }
  }

  return (
    <DialogContent showCloseButton={false} role="alertdialog" aria-busy={running || undefined}>
      <DialogTitle className="text-2xl">{options.title}</DialogTitle>
      {options.description && <DialogDescription>{options.description}</DialogDescription>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <DialogFooter>
        <Button variant="ghost" disabled={running} onClick={() => settle(false)}>{options.cancel ?? "Cancel"}</Button>
        <Button variant={options.destructive ? "destructive" : "default"} disabled={running} onClick={() => void accept()}>
          {running && <Spinner data-icon="inline-start" aria-hidden="true" />}
          {options.confirm ?? "Confirm"}
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
