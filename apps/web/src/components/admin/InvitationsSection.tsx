/** Invitations: make a link (shown once), send it, and revoke the ones still open. */
import { CopyIcon } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { NativeSelect } from "@/components/ui/native-select"
import { Switch } from "@/components/ui/switch"
import { useInvitationActions, useInvitations } from "@/hooks/use-auth"
import { ROLE_LABELS } from "@/lib/admin"
import type { Invitation, InvitationState, NewInvitation } from "@/lib/api/auth"
import type { Role } from "@/lib/api/types"
import { useIdentity } from "@/providers/identity"
import { copyText } from "./copy"
import { Loading } from "./settings-sections"

const LASTS = [
  { hours: 24, label: "1 day" },
  { hours: 7 * 24, label: "7 days" },
  { hours: 30 * 24, label: "30 days" },
  { hours: 90 * 24, label: "90 days" },
]

const STATE_LABELS: Record<InvitationState, string> = { valid: "Open", expired: "Expired", revoked: "Revoked", used: "Used", invalid: "Invalid" }

const dateFormat = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" })
const when = (seconds: number) => dateFormat.format(new Date(seconds * 1000))

export function InvitationsSection() {
  const invitations = useInvitations()
  const [made, setMade] = useState<NewInvitation | null>(null)
  if (!invitations.data) return <Loading query={invitations} />
  const { items, reusable, emailDelivery } = invitations.data
  return (
    <div className="grid max-w-2xl gap-10">
      <InviteForm reusable={reusable} emailDelivery={emailDelivery} onMade={setMade} />
      {made && <MadeLink made={made} />}
      <section className="grid gap-3">
        <h3 className="font-heading text-lg">Sent</h3>
        {items.length === 0 ? <p className="text-sm text-muted-foreground">None yet</p> : (
          <ul className="grid divide-y divide-border/50">
            {items.map((invitation) => <InvitationRow key={invitation.id} invitation={invitation} />)}
          </ul>
        )}
      </section>
    </div>
  )
}

function InviteForm({ reusable, emailDelivery, onMade }: { reusable: boolean; emailDelivery: boolean; onMade: (made: NewInvitation) => void }) {
  const { identity } = useIdentity()
  const { invite } = useInvitationActions()
  const [role, setRole] = useState<Role>("member")
  const [email, setEmail] = useState("")
  const [note, setNote] = useState("")
  const [hours, setHours] = useState(7 * 24)
  const [many, setMany] = useState(false)
  const [send, setSend] = useState(true)
  const roles: Role[] = identity?.role === "admin" ? ["member", "guest", "admin"] : ["member", "guest"]
  const address = email.trim()
  const sending = send && emailDelivery && address !== ""
  const submit = (event: FormEvent) => {
    event.preventDefault()
    invite.mutate(
      { role, email: address || undefined, note: note.trim() || undefined, expiresInHours: hours, maxUses: many && !address ? 0 : 1, send: sending },
      {
        onSuccess: (made) => {
          onMade(made)
          setEmail("")
          setNote("")
          if (made.sent) toast(`Invitation sent to ${made.invitation.email}`)
        },
        onError: (error) => { toast(error.message) },
      },
    )
  }
  return (
    <form onSubmit={submit} className="grid gap-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <label className="grid gap-2">
          <span className="text-sm font-medium">Role</span>
          <NativeSelect value={role} onChange={(event) => setRole(event.target.value as Role)}>
            {roles.map((r) => <option key={r} value={r}>{ROLE_LABELS[r]}</option>)}
          </NativeSelect>
        </label>
        <label className="grid gap-2">
          <span className="text-sm font-medium">Lasts</span>
          <NativeSelect value={hours} onChange={(event) => setHours(Number(event.target.value))}>
            {LASTS.map((l) => <option key={l.hours} value={l.hours}>{l.label}</option>)}
          </NativeSelect>
        </label>
        <label className="grid gap-2">
          <span className="text-sm font-medium">Email</span>
          <Input type="email" value={email} onChange={(event) => setEmail(event.target.value)} placeholder="Anyone with the link" autoComplete="off" />
        </label>
        <label className="grid gap-2">
          <span className="text-sm font-medium">Note</span>
          <Input value={note} onChange={(event) => setNote(event.target.value)} maxLength={200} />
        </label>
      </div>
      {reusable && !address && (
        <label className="flex items-center justify-between gap-4">
          <span className="text-sm font-medium">Reusable</span>
          <Switch checked={many} onCheckedChange={setMany} />
        </label>
      )}
      {emailDelivery && address && (
        <label className="flex items-center justify-between gap-4">
          <span className="text-sm font-medium">Send by email</span>
          <Switch checked={send} onCheckedChange={setSend} />
        </label>
      )}
      <Button type="submit" className="justify-self-start" disabled={invite.isPending}>{invite.isPending ? "Making link…" : sending ? "Send invitation" : "Make link"}</Button>
    </form>
  )
}

function MadeLink({ made }: { made: NewInvitation }) {
  const copy = () => void copyText(made.link).then((copied) => toast(copied ? "Link copied" : "Copy the link by hand"))
  return (
    <div role="status" className="grid gap-2 rounded-3xl bg-foreground/6 p-4">
      <span className="text-sm font-medium">Invitation link</span>
      <div className="flex items-center gap-2">
        <Input readOnly value={made.link} onFocus={(event) => event.target.select()} aria-label="Invitation link" className="font-mono text-xs" />
        <Button variant="outline" size="icon" onClick={copy} aria-label="Copy link"><CopyIcon aria-hidden="true" /></Button>
      </div>
      <span className="text-xs text-muted-foreground">Shown once.</span>
    </div>
  )
}

function InvitationRow({ invitation }: { invitation: Invitation }) {
  const { revoke } = useInvitationActions()
  const open = invitation.state === "valid"
  const uses = invitation.maxUses === 0 ? `${invitation.uses} used` : invitation.maxUses > 1 ? `${invitation.uses} of ${invitation.maxUses}` : ""
  const detail = [ROLE_LABELS[invitation.role], invitation.note, uses, open ? `Until ${when(invitation.expiresAt)}` : ""].filter(Boolean).join(", ")
  return (
    <li className="flex items-center gap-3 py-3">
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm font-medium">{invitation.email || "Link"}</span>
        <span className="block truncate text-xs text-muted-foreground">{detail}</span>
      </span>
      <Badge variant={open ? "secondary" : "outline"}>{STATE_LABELS[invitation.state]}</Badge>
      {open && (
        <Button variant="ghost" size="sm" disabled={revoke.isPending && revoke.variables === invitation.id}
          onClick={() => revoke.mutate(invitation.id, { onError: (error) => { toast(error.message) } })}>
          Revoke
        </Button>
      )}
    </li>
  )
}
