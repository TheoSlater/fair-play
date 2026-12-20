/** Music accounts that are off right now, so search says why their results are missing. */
import { ServiceIcon } from "@/components/brand/service-icon"
import { useQueueQuery } from "@/hooks/use-server"
import { sourceName } from "@/lib/format"
import { useIdentity } from "@/providers/identity"

export function OffSources() {
  const accounts = useQueueQuery().data?.accounts ?? []
  const me = useIdentity().identity?.id ?? ""
  const off = accounts.filter((account) => !account.enabled)
  if (!off.length) return null
  return (
    <ul aria-label="Switched off" className="flex shrink-0 gap-1.5">
      {off.map((account) => {
        const owner = account.ownerId === me ? "your account" : account.owner ? `${account.owner}’s account` : "no owner"
        return (
          <li key={account.source} title={`Off, ${owner}`}
            className="flex h-8 shrink-0 items-center gap-1.5 rounded-full px-3.5 text-sm text-muted-foreground/60 ring-1 ring-foreground/8 ring-inset">
            <ServiceIcon service={account.source} className="size-3.5 opacity-50" />
            <span className="line-through decoration-1">{sourceName(account.source)}</span>
            <span className="sr-only">, off, {owner}</span>
          </li>
        )
      })}
    </ul>
  )
}
