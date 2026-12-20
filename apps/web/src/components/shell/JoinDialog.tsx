import { GoogleLogoIcon } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"
import { PasswordForms } from "@/components/auth/AuthForms"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { useAuthMethods } from "@/hooks/use-auth"
import { useQueueQuery } from "@/hooks/use-server"
import { useInstance } from "@/hooks/use-instance"
import type { AuthMethods } from "@/lib/api/auth"
import { useIdentity } from "@/providers/identity"

export function JoinDialog() {
  const { identity, joinOpen, setJoinOpen, join, joining, signIn, signingIn } = useIdentity()
  const methods = useAuthMethods().data
  const queueGoogle = useQueueQuery().data?.googleSignIn ?? false
  const instanceGuests = useInstance().guests
  // Until the methods load, the queue's flag and the instance settings stand in.
  const googleSignIn = methods?.google ?? queueGoogle
  // With guests off, only people who already joined keep a name to change.
  const guests = (methods?.guest ?? instanceGuests) || Boolean(identity)
  return (
    <Dialog open={joinOpen} onOpenChange={setJoinOpen}>
      <DialogContent showCloseButton={false} className="bg-popover/95 backdrop-blur-xl">
        {/* The popup unmounts after it closes, so each opening starts from the current name. */}
        <JoinForm
          initialName={identity?.name ?? ""}
          joining={joining}
          onJoin={join}
          onCancel={() => setJoinOpen(false)}
          google={googleSignIn ? { signIn, signingIn } : null}
          guests={guests}
          password={methods?.password && !(identity && !identity.guest) ? methods : null}
        />
      </DialogContent>
    </Dialog>
  )
}

interface JoinFormProps {
  initialName: string
  joining: boolean
  onJoin: (name: string) => Promise<unknown>
  onCancel: () => void
  google: { signIn: () => Promise<void>; signingIn: boolean } | null
  guests: boolean
  password: AuthMethods | null
}

function Divider() {
  return (
    <div className="flex items-center gap-3 text-xs text-muted-foreground" aria-hidden="true">
      <span className="h-px flex-1 bg-border" />or<span className="h-px flex-1 bg-border" />
    </div>
  )
}

function JoinForm({ initialName, joining, onJoin, onCancel, google, guests, password }: JoinFormProps) {
  const [name, setName] = useState(initialName)
  const [error, setError] = useState("")
  const [withPassword, setWithPassword] = useState(false)
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    try {
      await onJoin(name.trim())
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "That didn’t save. Try again.")
    }
  }
  const signedIn = Boolean(google || password)
  return (
    <div className="grid gap-5">
      <DialogHeader>
        <DialogTitle className="font-heading text-2xl font-normal">Who’s choosing?</DialogTitle>
      </DialogHeader>
      {google && (
        <Button type="button" size="xl" autoFocus disabled={google.signingIn} onClick={() => void google.signIn()}>
          <GoogleLogoIcon weight="bold" data-icon="inline-start" />Sign in with Google
        </Button>
      )}
      {password && (withPassword
        ? <PasswordForms methods={password} />
        : <Button type="button" size="xl" variant={google ? "outline" : "default"} autoFocus={!google} onClick={() => setWithPassword(true)}>Sign in with email</Button>)}
      {signedIn && guests && <Divider />}
      <form onSubmit={(event) => void submit(event)} className="grid gap-5">
        {guests && <div className="grid gap-2">
          <label htmlFor="join-name" className="text-sm">{signedIn ? "Guest name" : "Your name"}</label>
          <Input id="join-name" autoFocus={!signedIn} value={name} onChange={(event) => setName(event.target.value)} autoComplete="nickname" maxLength={40} required aria-invalid={error ? true : undefined} aria-describedby="join-error" />
          <p id="join-error" role="alert" className="min-h-5 text-sm text-destructive">{error}</p>
        </div>}
        <DialogFooter>
          <Button type="button" variant="ghost" onClick={onCancel}>Cancel</Button>
          {guests && <Button type="submit" variant={signedIn ? "outline" : "default"} disabled={joining}>{signedIn ? "Join as guest" : "Save"}</Button>}
        </DialogFooter>
      </form>
    </div>
  )
}
