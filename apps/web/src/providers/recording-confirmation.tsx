import { createContext, useContext, useRef, useState, type ReactNode } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from "@/components/ui/dialog"
import { keys } from "@/hooks/use-server"
import type { QueueResponse, Track } from "@/lib/api/types"
import { clock } from "@/lib/format"
import { currentCatalogue } from "@/lib/services"

const Context = createContext<{ confirm: (tracks: Track[]) => Promise<boolean>; open: boolean } | null>(null)

/** One consent gate for every queue entry point, including search and batch additions. */
export function RecordingConfirmationProvider({ children }: { children: ReactNode }) {
  const client = useQueryClient()
  const [longTracks, setLongTracks] = useState<Track[]>([])
  const pending = useRef<((confirmed: boolean) => void) | null>(null)
  const finish = (confirmed: boolean) => {
    const resolve = pending.current
    pending.current = null
    setLongTracks([])
    resolve?.(confirmed)
  }
  const confirm = (tracks: Track[]): Promise<boolean> => {
    const catalogue = currentCatalogue()
    if (!catalogue) return Promise.resolve(true)
    const threshold = client.getQueryData<QueueResponse>(keys.queue)?.longRecordingSeconds ?? catalogue.longSeconds ?? 900
    const long = tracks.filter((t) => t.service === catalogue.id && t.duration >= threshold)
    if (!long.length) return Promise.resolve(true)
    if (pending.current) return Promise.resolve(false)
    return new Promise((resolve) => { pending.current = resolve; setLongTracks(long) })
  }
  return (
    <Context.Provider value={{ confirm, open: longTracks.length > 0 }}>
      {children}
      <Dialog open={longTracks.length > 0} onOpenChange={(open) => { if (!open) finish(false) }}>
        <DialogContent showCloseButton={false}>
          <DialogTitle className="text-2xl">Queue a long recording?</DialogTitle>
          <DialogDescription>Each recording occupies one fair queue turn, but can play much longer than an ordinary song. It plays in full unless someone skips it.</DialogDescription>
          <ul className="max-h-48 overflow-y-auto text-sm">{longTracks.map((track) => <li key={track.uri} className="py-1">{track.title} · {clock(track.duration)}</li>)}</ul>
          <DialogFooter>
            <Button variant="ghost" onClick={() => finish(false)}>Cancel</Button>
            <Button onClick={() => finish(true)}>Queue {longTracks.length === 1 ? "recording" : "recordings"}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Context.Provider>
  )
}
export function useRecordingConfirmation() {
  const confirm = useContext(Context)
  if (!confirm) throw new Error("RecordingConfirmationProvider is missing")
  return confirm.confirm
}
export function useRecordingConfirmationOpen() {
  return useContext(Context)?.open ?? false
}
