/** People: find someone, change their role, suspend, remove, or give them a password link. */
import { DotsThreeIcon, MagnifyingGlassIcon } from "@phosphor-icons/react"
import { useQueryClient } from "@tanstack/react-query"
import { useDeferredValue, useState } from "react"
import { toast } from "sonner"
import { PersonAvatar } from "@/components/people/PersonAvatar"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { NativeSelect } from "@/components/ui/native-select"
import { authKeys, usePeople, usePeopleActions } from "@/hooks/use-auth"
import { can, ROLE_LABELS } from "@/lib/admin"
import type { ManagedPerson, PeoplePage, PersonStatus } from "@/lib/api/auth"
import { dataApi, saveJSON } from "@/lib/api/data"
import type { Role } from "@/lib/api/types"
import { prompt } from "@/lib/prompt"
import { useIdentity } from "@/providers/identity"
import { Loading } from "./settings-sections"
import { RemovePerson } from "./RemovePerson"
import { copyText } from "./copy"

const PER_PAGE = 50
const STATUSES: { value: PersonStatus | "all"; label: string }[] = [
  { value: "active", label: "Active" },
  { value: "suspended", label: "Suspended" },
  { value: "removed", label: "Removed" },
  { value: "all", label: "Everyone" },
]

export function PeopleSection() {
  const [search, setSearch] = useState("")
  const [status, setStatus] = useState<PersonStatus | "all">("active")
  const [pages, setPages] = useState(1)
  const q = useDeferredValue(search.trim())
  const people = usePeople({ q, status, perPage: Math.min(PER_PAGE * pages, 200) })
  const data = people.data
  return (
    <div className="grid gap-5">
      <div className="flex flex-wrap items-center gap-2">
        <label className="relative min-w-0 flex-1">
          <span className="sr-only">Search people</span>
          <MagnifyingGlassIcon aria-hidden="true" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input type="search" value={search} onChange={(event) => { setSearch(event.target.value); setPages(1) }} placeholder="Search" className="pl-9" />
        </label>
        <NativeSelect aria-label="Show" className="w-36" value={status}
          onChange={(event) => { const next = STATUSES.find((s) => s.value === event.target.value); if (next) { setStatus(next.value); setPages(1) } }}>
          {STATUSES.map((s) => <option key={s.value} value={s.value}>{s.label}</option>)}
        </NativeSelect>
      </div>
      {!data ? <Loading query={people} /> : (
        <>
          {data.items.length === 0 ? <p className="py-6 text-center text-sm text-muted-foreground">Nobody</p> : (
            <ul aria-label="People" aria-busy={people.isFetching} className="grid divide-y divide-border/50">
              {data.items.map((person) => <PersonRow key={person.id} person={person} />)}
            </ul>
          )}
          {data.total > data.items.length && data.items.length < 200 && (
            <Button variant="ghost" className="justify-self-center" disabled={people.isFetching} onClick={() => setPages(pages + 1)}>
              Show more
            </Button>
          )}
        </>
      )}
    </div>
  )
}

/** Writes a person into every cached page, before the server answers. */
function usePatchPerson() {
  const client = useQueryClient()
  return (id: string, patch: Partial<ManagedPerson>) => {
    const before = client.getQueriesData<PeoplePage>({ queryKey: authKeys.allPeople })
    client.setQueriesData<PeoplePage>({ queryKey: authKeys.allPeople }, (page) =>
      page && { ...page, items: page.items.map((p) => (p.id === id ? { ...p, ...patch } : p)) })
    return () => { for (const [key, page] of before) client.setQueryData(key, page) }
  }
}

function PersonRow({ person }: { person: ManagedPerson }) {
  const { identity } = useIdentity()
  const actions = usePeopleActions()
  const patch = usePatchPerson()
  const [removing, setRemoving] = useState(false)
  const self = person.id === identity?.id
  const id = `person-${person.id}`
  const canAssign = can(identity, "roles.assign") && !self && person.status === "active"
  const removed = person.status === "removed"
  const canExport = can(identity, "data.manage")
  const busy = Object.values(actions).some((action) => action.isPending && action.variables === person.id)

  const assign = (role: Role) => {
    const undo = patch(person.id, { role })
    actions.assignRole.mutate({ id: person.id, role }, { onError: (error) => { undo(); toast(error.message) } })
  }
  const suspend = () => prompt.confirm({
    title: `Suspend ${person.name}?`,
    description: "They’re signed out and their music accounts switch off.",
    confirm: "Suspend",
    destructive: true,
    action: () => actions.suspend.mutateAsync(person.id).catch((error: Error) => { toast(error.message) }),
  })
  const reactivate = () => {
    const undo = patch(person.id, { status: "active" })
    actions.reactivate.mutate(person.id, { onError: (error) => { undo(); toast(error.message) } })
  }
  const signOut = () => prompt.confirm({
    title: `Sign ${person.name} out everywhere?`,
    confirm: "Sign out",
    action: () => actions.revokeSessions.mutateAsync(person.id).then(() => { toast(`${person.name} is signed out`) }, (error: Error) => { toast(error.message) }),
  })
  const passwordLink = () => {
    const pending = toast.loading("Making a link…")
    actions.passwordLink.mutate(person.id, {
      onSuccess: (link) => { void copyText(link).then((copied) => copied ? toast("Password link copied", { id: pending }) : toast(link, { id: pending, duration: Infinity, closeButton: true })) },
      onError: (error) => { toast(error.message, { id: pending }) },
    })
  }

  const exportData = () => {
    const pending = toast.loading("Exporting…")
    dataApi.personExport(person.id).then(
      (data) => { saveJSON(data, `fair-play-${person.id}.json`); toast("Exported", { id: pending }) },
      (error: Error) => { toast(error.message, { id: pending }) },
    )
  }

  const detail = [person.email, person.status !== "active" ? (person.status === "removed" ? "Removed" : "Suspended") : ""].filter(Boolean)
  return (
    <li className="grid grid-cols-[2rem_minmax(0,1fr)_auto_auto] items-center gap-3 py-3">
      <PersonAvatar person={person} className={removed ? "size-8 opacity-50" : "size-8"} />
      <span className="min-w-0">
        <span id={id} className="flex items-center gap-2 truncate text-sm font-medium">
          {person.name}{self && <Badge variant="outline">You</Badge>}
        </span>
        <span className="block truncate text-xs text-muted-foreground">{detail.join(", ")}</span>
      </span>
      {canAssign ? (
        <NativeSelect aria-label={`${person.name}’s role`} className="w-28" value={person.role} onChange={(event) => assign(event.target.value as Role)}>
          {(Object.keys(ROLE_LABELS) as Role[]).filter((role) => role !== "admin" || !person.guest).map((role) => <option key={role} value={role}>{ROLE_LABELS[role]}</option>)}
        </NativeSelect>
      ) : <span className="w-28 pl-3 text-sm text-muted-foreground">{ROLE_LABELS[person.role]}</span>}
      {self || (removed && !canExport) ? <span className="size-8" /> : (
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" disabled={busy} aria-label={`More for ${person.name}`} />}>
            <DotsThreeIcon aria-hidden="true" weight="bold" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {!removed && person.kind === "account" && <DropdownMenuItem onClick={passwordLink}>Copy password link</DropdownMenuItem>}
            {!removed && <DropdownMenuItem onClick={() => void signOut()}>Sign out everywhere</DropdownMenuItem>}
            {canExport && <DropdownMenuItem onClick={exportData}>Export data</DropdownMenuItem>}
            {!removed && (person.status === "active"
              ? <DropdownMenuItem onClick={() => void suspend()}>Suspend</DropdownMenuItem>
              : <DropdownMenuItem onClick={reactivate}>Reactivate</DropdownMenuItem>)}
            {!removed && <DropdownMenuSeparator />}
            {!removed && <DropdownMenuItem variant="destructive" onClick={() => setRemoving(true)}>Remove</DropdownMenuItem>}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      {removing && <RemovePerson person={person} onClose={() => setRemoving(false)} />}
    </li>
  )
}
