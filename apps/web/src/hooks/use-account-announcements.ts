/**
 * Tells everyone when a music account is switched on or off: by whom when a
 * person did it, plainly when its schedule did. Your own changes aren't
 * announced back to you.
 */
import { useEffect, useRef } from "react"
import { toast } from "sonner"
import { useQueueQuery } from "@/hooks/use-server"
import { sourceName } from "@/lib/format"
import { useIdentity } from "@/providers/identity"

export function useAccountAnnouncements() {
  const accounts = useQueueQuery().data?.accounts
  const me = useIdentity().identity?.name ?? ""
  const seen = useRef<Map<string, boolean> | null>(null)
  useEffect(() => {
    if (!accounts) return
    const previous = seen.current
    seen.current = new Map(accounts.map((account) => [account.source, account.enabled]))
    if (!previous) return
    for (const account of accounts) {
      const was = previous.get(account.source)
      if (was === undefined || was === account.enabled) continue
      if (account.changedBy && account.changedBy === me) continue
      const name = sourceName(account.source)
      const state = account.enabled ? "on" : "off"
      toast(account.changedBy ? `${account.changedBy} switched ${name} ${state}` : `${name} switched ${state}`)
    }
  }, [accounts, me])
}
