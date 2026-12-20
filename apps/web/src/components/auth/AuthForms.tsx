/**
 * Email and password: sign in, create an account, forgotten password.
 * Shown wherever the instance offers password sign-in.
 */
import { useState, type FormEvent, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { auth, type AuthMethods } from "@/lib/api/auth"
import { useIdentity } from "@/providers/identity"

export function Field({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="grid gap-2">
      <label htmlFor={id} className="text-sm">{label}</label>
      {children}
    </div>
  )
}

export function FormError({ id, message }: { id: string; message: string }) {
  return <p id={id} role="alert" className="min-h-5 text-sm text-destructive">{message}</p>
}

const messageOf = (failure: unknown, fallback: string) => (failure instanceof Error ? failure.message : fallback)

type Mode = "sign-in" | "register" | "forgot"

interface PasswordFormsProps {
  methods: AuthMethods
  /** An invitation to redeem when registering. */
  invitation?: string
  /** Fixed by an invitation for one address. */
  initialMode?: Mode
  onDone?: () => void
}

export function PasswordForms({ methods, invitation, initialMode = "sign-in", onDone }: PasswordFormsProps) {
  const { identity, signInWithPassword, adopt } = useIdentity()
  const canRegister = methods.registration === "open" || (methods.registration === "invitation" && Boolean(invitation))
  const [mode, setMode] = useState<Mode>(initialMode === "register" && !canRegister ? "sign-in" : initialMode)
  const [name, setName] = useState(identity?.guest ? identity.name : "")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const [busy, setBusy] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setError("")
    setNotice("")
    setBusy(true)
    try {
      if (mode === "sign-in") {
        await signInWithPassword(email.trim(), password)
        onDone?.()
      } else if (mode === "register") {
        const result = await auth.register({ name: name.trim(), email: email.trim(), password, ...(invitation ? { invitation } : {}) })
        if (result.verify) setNotice(`Check ${result.email} to verify your account.`)
        else {
          await adopt(result.identity)
          onDone?.()
        }
      } else {
        await auth.requestPasswordReset(email.trim())
        setNotice("If that account exists, a reset link is on its way.")
      }
    } catch (failure) {
      setError(messageOf(failure, "That didn’t work. Try again."))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(event) => void submit(event)} className="grid gap-4">
      {mode === "register" && (
        <Field id="auth-name" label="Name">
          <Input id="auth-name" value={name} onChange={(event) => setName(event.target.value)} autoComplete="nickname" maxLength={40} required />
        </Field>
      )}
      <Field id="auth-email" label="Email">
        <Input id="auth-email" type="email" value={email} onChange={(event) => setEmail(event.target.value)} autoComplete="email" maxLength={254} required />
      </Field>
      {mode !== "forgot" && (
        <Field id="auth-password" label="Password">
          <Input id="auth-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)}
            autoComplete={mode === "register" ? "new-password" : "current-password"} minLength={mode === "register" ? 10 : undefined} maxLength={71} required
            aria-invalid={error ? true : undefined} aria-describedby="auth-error" />
        </Field>
      )}
      {notice ? <p role="status" className="text-sm text-muted-foreground">{notice}</p> : <FormError id="auth-error" message={error} />}
      <Button type="submit" size="lg" disabled={busy}>
        {mode === "sign-in" ? "Sign in" : mode === "register" ? "Create account" : "Send reset link"}
      </Button>
      <div className="flex flex-wrap justify-center gap-x-4 gap-y-1 text-sm">
        {mode !== "sign-in" && <Button type="button" variant="link" size="sm" onClick={() => setMode("sign-in")}>Sign in</Button>}
        {mode !== "register" && canRegister && <Button type="button" variant="link" size="sm" onClick={() => setMode("register")}>Create account</Button>}
        {mode === "sign-in" && (methods.passwordReset
          ? <Button type="button" variant="link" size="sm" onClick={() => setMode("forgot")}>Forgot password</Button>
          : <span className="self-center text-muted-foreground">Password reset unavailable</span>)}
      </div>
    </form>
  )
}
