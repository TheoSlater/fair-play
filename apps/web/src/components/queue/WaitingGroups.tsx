/**
 * Requests that can't play until a music account is back, one group per
 * account, below everyone's turns. Whoever may switch the account on can do
 * it from here.
 */
import { XIcon } from "@phosphor-icons/react"
import { toast } from "sonner"
import { ServiceIcon } from "@/components/brand/service-icon"
import { PersonAvatar } from "@/components/people/PersonAvatar"
import { Button } from "@/components/ui/button"
import { useRemoveRequest, useSetAccount } from "@/hooks/use-server"
import type { MusicAccount, Person, QueueEntry } from "@/lib/api/types"
import { sourceName } from "@/lib/format"
import { useIdentity } from "@/providers/identity"
import { TrackThumb } from "./TrackThumb"

export function WaitingGroups({ entries, accounts, people }: { entries: QueueEntry[]; accounts: MusicAccount[]; people: Record<string, Person> }) {
  const sources = [...new Set(entries.map((entry) => entry.waitingFor ?? ""))].filter(Boolean)
  if (!sources.length) return null
  return (
    <div className="grid gap-4 pt-6">
      {sources.map((source) => (
        <WaitingGroup key={source} source={source} account={accounts.find((account) => account.source === source)}
          entries={entries.filter((entry) => entry.waitingFor === source)} people={people} />
      ))}
    </div>
  )
}

function WaitingGroup({ source, account, entries, people }: { source: string; account?: MusicAccount; entries: QueueEntry[]; people: Record<string, Person> }) {
  const { identity, withName } = useIdentity()
  const setAccount = useSetAccount()
  const remove = useRemoveRequest()
  const me = identity?.id ?? ""
  const name = sourceName(source)
  const owner = account?.ownerId === me ? "Your account" : account?.owner ? `${account.owner}’s account` : "No owner"
  const canSwitch = !!account?.ownerId && (!account.ownerOnly || account.ownerId === me)
  const id = `waiting-${source}`
  return (
    <section aria-labelledby={id} className="grid gap-1">
      <div className="flex items-center gap-2 pr-1.5 pl-3">
        <ServiceIcon service={source} className="size-4 shrink-0" />
        <h3 id={id} className="text-sm font-semibold">Waiting for {name}</h3>
        <span className="truncate text-sm text-muted-foreground">{owner}</span>
        {canSwitch && (
          <Button variant="glass" size="sm" className="ml-auto" disabled={setAccount.isPending}
            onClick={() => withName(() => setAccount.mutate({ source, enabled: true }, { onError: (error) => toast(error.message) }))}>
            Switch on
          </Button>
        )}
      </div>
      <ol aria-label={`Waiting for ${name}`} className="grid gap-0.5">
        {entries.map((entry) => {
          const mine = entry.person === me
          const person = people[entry.person] ?? { name: entry.name, guest: false, fullName: "", avatar: "" }
          return (
            <li key={entry.id} data-request-id={entry.id}
              className="grid grid-cols-[2.75rem_minmax(0,1fr)_2rem] items-center gap-x-3 rounded-[18px] p-2 opacity-60">
              <TrackThumb title={entry.track.title} art={entry.track.art} className="size-11 rounded-[10px]" />
              <div className="min-w-0">
                <p className="truncate text-sm font-medium">{entry.track.title}</p>
                <p className="truncate text-[0.8125rem] text-muted-foreground">{entry.track.artist || entry.track.source}</p>
              </div>
              {mine ? (
                <Button variant="ghost" size="icon-sm" className="-mr-1 text-muted-foreground hover:text-foreground" aria-label={`Remove ${entry.track.title} from the queue`}
                  disabled={remove.isPending} onClick={() => remove.mutate(entry.id, { onError: (error) => toast(error.message) })}>
                  <XIcon />
                </Button>
              ) : (
                <span className="grid size-8 place-items-center"><PersonAvatar person={person} className="size-6 text-xs" /></span>
              )}
            </li>
          )
        })}
      </ol>
    </section>
  )
}
