/**
 * The pages outside the player: accepting an invitation, choosing a new
 * password, verifying an email, and first-run setup. main.tsx picks one by
 * path; setup also replaces the player until it is complete.
 */
import { GoogleLogoIcon } from "@phosphor-icons/react"
import { useQueryClient } from "@tanstack/react-query"
import { useEffect, useRef, useState, type FormEvent, type ReactElement, type ReactNode } from "react"
import { Field, FormError, PasswordForms } from "@/components/auth/AuthForms"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { authKeys, useInvitationPreview, useSetupState } from "@/hooks/use-auth"
import { useInstance } from "@/hooks/use-instance"
import { auth, type SetupStepState } from "@/lib/api/auth"
import { draftOf, SettingInput, SettingRow, valueOf } from "@/components/admin/SettingField"
import { ProviderSteps } from "@/components/admin/ProviderSteps"
import { leaveFor } from "@/lib/navigate"
import { useIdentity } from "@/providers/identity"

/** The page for a path, or null for the player. */
export function authPage(path: string): ReactElement | null {
  const match = /^\/(invite|reset-password|verify)\/([^/]+)\/?$/.exec(path)
  if (match) {
    const token = decodeURIComponent(match[2])
    if (match[1] === "invite") return <InvitationPage token={token} />
    if (match[1] === "reset-password") return <ResetPasswordPage token={token} />
    return <VerifyPage token={token} />
  }
  if (path === "/setup" || path === "/setup/") return <SetupPage />
  return null
}

const home = () => leaveFor("/")
const messageOf = (failure: unknown, fallback: string) => (failure instanceof Error ? failure.message : fallback)

function Page({ title, children }: { title: string; children: ReactNode }) {
  return (
    <main className="grid min-h-dvh place-items-center p-5">
      <div className="grid w-full max-w-md gap-6 rounded-4xl bg-popover/95 p-6 text-popover-foreground shadow-xl backdrop-blur-xl sm:p-8">
        <h1 className="font-heading text-2xl">{title}</h1>
        {children}
      </div>
    </main>
  )
}

function HomeLink() {
  return <Button type="button" variant="outline" onClick={home}>Go to the player</Button>
}

// ---------------------------------------------------------------- invitations

const INVITATION_ENDED: Record<string, string> = {
  expired: "This invitation has expired.",
  revoked: "This invitation was withdrawn.",
  used: "This invitation has already been used.",
  invalid: "This invitation link isn’t valid.",
}

function InvitationPage({ token }: { token: string }) {
  const preview = useInvitationPreview(token)
  const { identity, signIn, signingIn, adopt } = useIdentity()
  const instance = useInstance()
  const [name, setName] = useState(identity?.name ?? "")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  if (preview.isPending) return <Page title="Invitation"><Spinner /></Page>
  if (preview.isError) return <Page title="Invitation"><p>{preview.error.message}</p><HomeLink /></Page>
  const invitation = preview.data
  if (invitation.state !== "valid" || !invitation.methods) {
    return <Page title="Invitation"><p>{INVITATION_ENDED[invitation.state]}</p><HomeLink /></Page>
  }
  const methods = invitation.methods
  const title = `Join ${invitation.instance || instance.name}`

  const run = async (action: () => Promise<void>) => {
    setError("")
    setBusy(true)
    try {
      await action()
      home()
    } catch (failure) {
      setError(messageOf(failure, "That didn’t work. Try again."))
      setBusy(false)
    }
  }

  if (identity && !identity.guest) {
    return (
      <Page title={title}>
        <p className="text-sm text-muted-foreground">{identity.name} · {invitation.role}</p>
        <FormError id="invite-error" message={error} />
        <Button type="button" size="lg" disabled={busy} onClick={() => void run(async () => { await adopt(await auth.acceptInvitation(token)) })}>Accept</Button>
      </Page>
    )
  }

  const joinAsGuest = (event: FormEvent) => {
    event.preventDefault()
    void run(async () => {
      await adopt(identity ? await auth.acceptInvitation(token) : await auth.joinWithInvitation(name.trim(), token))
    })
  }

  return (
    <Page title={title}>
      {invitation.email && <p className="text-sm text-muted-foreground">{invitation.email}</p>}
      {methods.google && (
        <Button type="button" size="xl" disabled={signingIn} onClick={() => void signIn(token)}>
          <GoogleLogoIcon weight="bold" data-icon="inline-start" />Continue with Google
        </Button>
      )}
      {methods.password && <PasswordForms methods={methods} invitation={token} initialMode="register" onDone={home} />}
      {!invitation.email && (
        <form onSubmit={joinAsGuest} className="grid gap-4">
          {!identity && (
            <Field id="invite-name" label="Name">
              <Input id="invite-name" value={name} onChange={(event) => setName(event.target.value)} autoComplete="nickname" maxLength={40} required />
            </Field>
          )}
          <FormError id="invite-error" message={error} />
          <Button type="submit" variant="outline" disabled={busy}>{identity ? "Accept" : "Join with a name"}</Button>
        </form>
      )}
    </Page>
  )
}

// ---------------------------------------------------------------- password and email

function ResetPasswordPage({ token }: { token: string }) {
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [done, setDone] = useState(false)
  const [busy, setBusy] = useState(false)
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      await auth.confirmPasswordReset(token, password)
      setDone(true)
    } catch (failure) {
      setError(messageOf(failure, "That link didn’t work. Ask for a new one."))
    } finally {
      setBusy(false)
    }
  }
  if (done) return <Page title="Password changed"><HomeLink /></Page>
  return (
    <Page title="New password">
      <form onSubmit={(event) => void submit(event)} className="grid gap-4">
        <Field id="reset-password" label="Password">
          <Input id="reset-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)}
            autoComplete="new-password" minLength={10} maxLength={71} required aria-describedby="reset-error" />
        </Field>
        <FormError id="reset-error" message={error} />
        <Button type="submit" size="lg" disabled={busy}>Save</Button>
      </form>
    </Page>
  )
}

function VerifyPage({ token }: { token: string }) {
  const [state, setState] = useState<"working" | "done" | "failed">("working")
  const started = useRef(false)
  useEffect(() => {
    if (started.current) return
    started.current = true
    auth.confirmVerification(token).then(() => setState("done"), () => setState("failed"))
  }, [token])
  return (
    <Page title={state === "done" ? "Email verified" : state === "failed" ? "Link expired" : "Verifying"}>
      {state === "working" ? <Spinner /> : <HomeLink />}
    </Page>
  )
}

// ---------------------------------------------------------------- setup

/** Setup replaces the player until it is complete. */
export function SetupGate({ children }: { children: ReactNode }) {
  const setup = useSetupState()
  if (setup.data && !setup.data.complete) return <SetupPage />
  return <>{children}</>
}

function SetupPage() {
  const setup = useSetupState()
  const { identity } = useIdentity()
  if (setup.isPending) return <Page title="Setup"><Spinner /></Page>
  if (setup.isError) return <Page title="Setup"><p>{setup.error.message}</p></Page>
  const state = setup.data
  if (state.complete) return <Page title="Setup complete"><HomeLink /></Page>
  if (!state.admin) return <ClaimForm claimable={state.claimable} />
  if (identity?.role !== "admin") return <Page title="Setup"><p>This instance is being set up.</p></Page>
  return <SetupSteps steps={state.steps} />
}

function ClaimForm({ claimable }: { claimable: boolean }) {
  const { identity, adopt } = useIdentity()
  const client = useQueryClient()
  const [code, setCode] = useState("")
  const [name, setName] = useState(identity?.name ?? "")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  // Someone already signed in claims as themselves.
  const asAccount = !identity || identity.guest
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      const body = asAccount ? { code: code.trim(), name: name.trim(), email: email.trim(), password } : { code: code.trim() }
      await adopt(await auth.claim(body))
      await client.invalidateQueries({ queryKey: authKeys.setup })
    } catch (failure) {
      setError(messageOf(failure, "That didn’t work. Try again."))
    } finally {
      setBusy(false)
    }
  }
  if (!claimable) return <Page title="Setup"><p>Restart Fair Play for a new setup code.</p></Page>
  return (
    <Page title="Set up Fair Play">
      <form onSubmit={(event) => void submit(event)} className="grid gap-4">
        <Field id="claim-code" label="Setup code">
          <Input id="claim-code" value={code} onChange={(event) => setCode(event.target.value)} autoComplete="one-time-code" spellCheck={false} required />
        </Field>
        {asAccount && <>
          <Field id="claim-name" label="Name">
            <Input id="claim-name" value={name} onChange={(event) => setName(event.target.value)} autoComplete="nickname" maxLength={40} required />
          </Field>
          <Field id="claim-email" label="Email">
            <Input id="claim-email" type="email" value={email} onChange={(event) => setEmail(event.target.value)} autoComplete="email" required />
          </Field>
          <Field id="claim-password" label="Password">
            <Input id="claim-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)} autoComplete="new-password" minLength={10} maxLength={71} required />
          </Field>
        </>}
        <FormError id="claim-error" message={error} />
        <Button type="submit" size="lg" disabled={busy}>Continue</Button>
      </form>
    </Page>
  )
}

function SetupSteps({ steps }: { steps: SetupStepState[] }) {
  const client = useQueryClient()
  const [open, setOpen] = useState(() => steps.find((step) => !step.done && step.settings?.length)?.id ?? "")
  const [error, setError] = useState("")
  const ready = steps.every((step) => !step.required || step.done)
  const complete = async () => {
    setError("")
    try {
      client.setQueryData(authKeys.setup, await auth.completeSetup())
    } catch (failure) {
      setError(messageOf(failure, "Setup isn’t finished."))
    }
  }
  return (
    <Page title="Set up Fair Play">
      <ol className="grid gap-3">
        {steps.map((step) => (
          <li key={step.id} className="grid gap-3 rounded-3xl bg-foreground/6 p-4">
            <button type="button" className="flex items-center justify-between gap-3 text-left outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
              aria-expanded={open === step.id} disabled={!step.settings?.length} onClick={() => setOpen(open === step.id ? "" : step.id)}>
              <span className="font-medium">{step.title}</span>
              <span className="text-sm text-muted-foreground">{step.done ? "Done" : step.required ? "Required" : "Optional"}</span>
            </button>
            {open === step.id && step.settings && (
              <StepForm step={step} onSaved={() => setOpen(steps.find((s) => s.id !== step.id && !s.done && s.settings?.length)?.id ?? "")} />
            )}
          </li>
        ))}
      </ol>
      <ProviderSteps />
      <FormError id="setup-error" message={error} />
      <Button type="button" size="lg" disabled={!ready} onClick={() => void complete()}>Finish setup</Button>
    </Page>
  )
}

type Values = Record<string, unknown>

function StepForm({ step, onSaved }: { step: SetupStepState; onSaved: () => void }) {
  const client = useQueryClient()
  const settings = step.settings ?? []
  const [values, setValues] = useState<Values>(() => Object.fromEntries(settings.map((entry) => [entry.key, draftOf(entry)])))
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      const changed: Values = {}
      for (const entry of settings) {
        if (entry.locked) continue
        const value = valueOf(entry, values[entry.key])
        if (value !== undefined && !(entry.secret && value === "")) changed[entry.key] = value
      }
      client.setQueryData(authKeys.setup, await auth.saveStep(step.id, changed))
      onSaved()
    } catch (failure) {
      setError(messageOf(failure, "That didn’t save."))
    } finally {
      setBusy(false)
    }
  }
  const set = (key: string, value: unknown) => setValues((current) => ({ ...current, [key]: value }))
  return (
    <form onSubmit={(event) => void submit(event)} className="grid gap-4">
      {settings.map((entry) => (
        <SettingRow key={entry.key} entry={entry} wide={entry.kind === "list" || entry.kind === "text" || entry.kind === "string"}
          control={<SettingInput entry={entry} value={values[entry.key]} onChange={(value) => set(entry.key, value)} />} />
      ))}
      <FormError id={`step-${step.id}-error`} message={error} />
      <Button type="submit" disabled={busy}>Save</Button>
    </form>
  )
}

