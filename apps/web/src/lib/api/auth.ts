/**
 * Sign-in, invitations, setup and people management: typed clients for the
 * identity routes (docs/generalisation/identity.md). The admin screens are in
 * components/admin; their hooks are in hooks/use-auth.ts.
 */
import { request } from "./client"
import { saveSessionToken } from "./identity"
import { isRecord, parseIdentity, ResponseShapeError } from "./parse"
import { parseSettingEntry, type SettingEntry } from "./settings"
import type { Identity, Role } from "./types"

export type { SettingEntry }

// ---------------------------------------------------------------- shapes

export type Registration = "open" | "invitation" | "closed"

export interface AuthMethods {
  guest: boolean
  password: boolean
  google: boolean
  googleConfigured: boolean
  registration: Registration
  emailDelivery: boolean
  passwordReset: boolean
  verification: boolean
}

export type InvitationState = "valid" | "expired" | "revoked" | "used" | "invalid"

export interface InvitationPreview {
  state: InvitationState
  role?: Role
  expiresAt?: number
  /** Masked: the holder of the link may not be its owner. */
  email?: string
  instance?: string
  methods?: AuthMethods
}

export interface Invitation {
  id: string
  role: Role
  email: string
  note: string
  expiresAt: number
  maxUses: number
  uses: number
  revokedAt: number
  createdBy: string
  createdAt: number
  sentAt: number
  state: InvitationState
}

export interface NewInvitation {
  invitation: Invitation
  /** Shown once: only its hash is stored. */
  token: string
  link: string
  sent: boolean
}

export interface InvitationBody {
  role: Role
  email?: string
  note?: string
  expiresInHours?: number
  /** 0: reusable, when the instance allows it. */
  maxUses?: number
  send?: boolean
}

export type PersonStatus = "active" | "suspended" | "removed"

export interface ManagedPerson {
  id: string
  name: string
  fullName: string
  email: string
  avatar: string
  guest: boolean
  kind: "guest" | "account"
  role: Role
  status: PersonStatus
  statusAt: number
  verified: boolean
  identities: { provider: string; email: string }[]
  invitedBy: string
  created: string
}

export interface PeoplePage {
  items: ManagedPerson[]
  page: number
  perPage: number
  total: number
}

export interface PeopleQuery {
  q?: string
  role?: Role
  status?: PersonStatus | "all"
  kind?: "guest" | "account"
  page?: number
  perPage?: number
}

export interface RoleInfo {
  role: Role
  permissions: string[]
  defaults: string[]
  configurable: boolean
  custom?: boolean
  /** The settings key that configures it (roles.member, roles.guest). */
  setting?: string
}

export interface RolesView {
  roles: RoleInfo[]
  permissions: { permission: string; description: string; protected: boolean }[]
}

export interface SetupStepState {
  id: string
  title: string
  required: boolean
  done: boolean
  /** Only for administrators. */
  settings?: SettingEntry[]
}

export interface SetupState {
  complete: boolean
  admin: boolean
  claimable: boolean
  steps: SetupStepState[]
}

// ---------------------------------------------------------------- parsers

const str = (value: unknown): string => (typeof value === "string" ? value : "")
const num = (value: unknown): number => (typeof value === "number" ? value : 0)
const bool = (value: unknown): boolean => value === true
const strings = (value: unknown): string[] => (Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [])

function obj(value: unknown, what: string): Record<string, unknown> {
  if (!isRecord(value)) throw new ResponseShapeError(what)
  return value
}

const ROLES: readonly Role[] = ["admin", "member", "guest"]
const role = (value: unknown): Role => ROLES.find((r) => r === value) ?? "guest"
const STATES: readonly InvitationState[] = ["valid", "expired", "revoked", "used", "invalid"]
const invitationState = (value: unknown): InvitationState => STATES.find((s) => s === value) ?? "invalid"
const registration = (value: unknown): Registration => (value === "invitation" || value === "closed" ? value : "open")

export function parseAuthMethods(value: unknown): AuthMethods {
  const data = obj(value, "sign-in methods")
  return {
    guest: bool(data.guest), password: bool(data.password), google: bool(data.google),
    googleConfigured: bool(data.googleConfigured), registration: registration(data.registration),
    emailDelivery: bool(data.emailDelivery), passwordReset: bool(data.passwordReset), verification: bool(data.verification),
  }
}

export function parseInvitationPreview(value: unknown): InvitationPreview {
  const data = obj(value, "invitation")
  const preview: InvitationPreview = { state: invitationState(data.state) }
  if (preview.state === "valid") {
    preview.role = role(data.role)
    preview.expiresAt = num(data.expiresAt)
    preview.email = str(data.email)
    preview.instance = str(data.instance)
    if (isRecord(data.methods)) preview.methods = parseAuthMethods(data.methods)
  }
  return preview
}

export function parseInvitation(value: unknown): Invitation {
  const data = obj(value, "invitation")
  if (typeof data.id !== "string") throw new ResponseShapeError("invitation")
  return {
    id: data.id, role: role(data.role), email: str(data.email), note: str(data.note), expiresAt: num(data.expiresAt),
    maxUses: num(data.maxUses), uses: num(data.uses), revokedAt: num(data.revokedAt), createdBy: str(data.createdBy),
    createdAt: num(data.createdAt), sentAt: num(data.sentAt), state: invitationState(data.state),
  }
}

export function parseInvitations(value: unknown): { items: Invitation[]; reusable: boolean; emailDelivery: boolean } {
  const data = obj(value, "invitations")
  if (!Array.isArray(data.items)) throw new ResponseShapeError("invitations")
  return { items: data.items.map(parseInvitation), reusable: bool(data.reusable), emailDelivery: bool(data.emailDelivery) }
}

export function parseNewInvitation(value: unknown): NewInvitation {
  const data = obj(value, "invitation")
  if (typeof data.token !== "string" || typeof data.link !== "string") throw new ResponseShapeError("invitation")
  return { invitation: parseInvitation(data.invitation), token: data.token, link: data.link, sent: bool(data.sent) }
}

const STATUSES: readonly PersonStatus[] = ["active", "suspended", "removed"]

export function parseManagedPerson(value: unknown): ManagedPerson {
  const data = obj(value, "person")
  if (typeof data.id !== "string") throw new ResponseShapeError("person")
  return {
    id: data.id, name: str(data.name), fullName: str(data.fullName), email: str(data.email), avatar: str(data.avatar),
    guest: bool(data.guest), kind: data.kind === "guest" ? "guest" : "account", role: role(data.role),
    status: STATUSES.find((s) => s === data.status) ?? "active", statusAt: num(data.statusAt), verified: bool(data.verified),
    identities: Array.isArray(data.identities)
      ? data.identities.filter(isRecord).map((i) => ({ provider: str(i.provider), email: str(i.email) }))
      : [],
    invitedBy: str(data.invitedBy), created: str(data.created),
  }
}

export function parsePeoplePage(value: unknown): PeoplePage {
  const data = obj(value, "people")
  if (!Array.isArray(data.items)) throw new ResponseShapeError("people")
  return { items: data.items.map(parseManagedPerson), page: num(data.page), perPage: num(data.perPage), total: num(data.total) }
}

export function parseRoles(value: unknown): RolesView {
  const data = obj(value, "roles")
  if (!Array.isArray(data.roles) || !Array.isArray(data.permissions)) throw new ResponseShapeError("roles")
  return {
    roles: data.roles.filter(isRecord).map((r) => ({
      role: role(r.role), permissions: strings(r.permissions), defaults: strings(r.defaults), configurable: bool(r.configurable),
      ...(typeof r.custom === "boolean" ? { custom: r.custom } : {}), ...(typeof r.setting === "string" ? { setting: r.setting } : {}),
    })),
    permissions: data.permissions.filter(isRecord).map((p) => ({ permission: str(p.permission), description: str(p.description), protected: bool(p.protected) })),
  }
}

export function parseSetup(value: unknown): SetupState {
  const data = obj(value, "setup")
  if (!Array.isArray(data.steps)) throw new ResponseShapeError("setup")
  return {
    complete: bool(data.complete), admin: bool(data.admin), claimable: bool(data.claimable),
    steps: data.steps.filter(isRecord).map((s) => ({
      id: str(s.id), title: str(s.title), required: bool(s.required), done: bool(s.done),
      ...(Array.isArray(s.settings) ? { settings: s.settings.map(parseSettingEntry) } : {}),
    })),
  }
}

/** A profile with a session token: the token is kept. */
function parseSignedIn(value: unknown): Identity {
  const person = parseIdentity(value)
  if (isRecord(value) && typeof value.token === "string" && value.token) saveSessionToken(value.token)
  return person
}

/** Registration: signed in, or waiting for the email to be verified. */
export type Registered = { verify: false; identity: Identity } | { verify: true; email: string }

function parseRegistered(value: unknown): Registered {
  if (isRecord(value) && value.verify === true) return { verify: true, email: str(value.email) }
  return { verify: false, identity: parseSignedIn(value) }
}

/** PocketBase's auth response: keep its token; the profile comes from /api/me. */
function parsePocketBaseAuth(value: unknown): string {
  const data = obj(value, "session")
  if (typeof data.token !== "string" || !data.token) throw new ResponseShapeError("session")
  saveSessionToken(data.token)
  return data.token
}

const nothing = (): undefined => undefined

// ---------------------------------------------------------------- endpoints

const people = "/api/collections/people"

export const auth = {
  methods: (signal?: AbortSignal) => request("/api/auth/methods", parseAuthMethods, { signal }),
  register: (body: { name?: string; email: string; password: string; invitation?: string }) =>
    request("/api/auth/register", parseRegistered, { body }),
  signInWithPassword: (email: string, password: string) =>
    request(`${people}/auth-with-password`, parsePocketBaseAuth, { body: { identity: email, password } }),
  setPassword: (password: string, current?: string) =>
    request("/api/me/password", parseSignedIn, { body: { password, ...(current ? { current } : {}) } }),
  revokeMySessions: () => request("/api/me/sessions/revoke", parseSignedIn, { body: {} }),
  requestPasswordReset: (email: string) => request(`${people}/request-password-reset`, nothing, { body: { email } }),
  confirmPasswordReset: (token: string, password: string) =>
    request(`${people}/confirm-password-reset`, nothing, { body: { token, password, passwordConfirm: password } }),
  requestVerification: (email: string) => request(`${people}/request-verification`, nothing, { body: { email } }),
  confirmVerification: (token: string) => request(`${people}/confirm-verification`, nothing, { body: { token } }),

  invitation: (token: string, signal?: AbortSignal) =>
    request("/api/invitations/" + encodeURIComponent(token), parseInvitationPreview, { signal }),
  acceptInvitation: (token: string) => request("/api/invitations/accept", parseSignedIn, { body: { token } }),
  joinWithInvitation: (name: string, invitation: string) => request("/api/join", parseSignedIn, { body: { name, invitation } }),

  setup: (signal?: AbortSignal) => request("/api/setup", parseSetup, { signal }),
  claim: (body: { code: string; name?: string; email?: string; password?: string }) => request("/api/setup/claim", parseSignedIn, { body }),
  saveStep: (id: string, values: Record<string, unknown>) =>
    request("/api/setup/steps/" + encodeURIComponent(id), parseSetup, { body: { values } }),
  completeSetup: () => request("/api/setup/complete", parseSetup, { body: {} }),
}

export const admin = {
  people: (query: PeopleQuery = {}, signal?: AbortSignal) => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) if (value !== undefined && value !== "") params.set(key, String(value))
    return request("/api/admin/people?" + params.toString(), parsePeoplePage, { signal })
  },
  roles: (signal?: AbortSignal) => request("/api/admin/roles", parseRoles, { signal }),
  assignRole: (id: string, role: Role) => request("/api/admin/people/role", parseManagedPerson, { body: { id, role } }),
  suspend: (id: string) => request("/api/admin/people/suspend", parseManagedPerson, { body: { id } }),
  reactivate: (id: string) => request("/api/admin/people/reactivate", parseManagedPerson, { body: { id } }),
  revokeSessions: (id: string) => request("/api/admin/people/revoke-sessions", parseManagedPerson, { body: { id } }),
  /** confirm is the person's current display name. */
  remove: (id: string, confirm: string) => request("/api/admin/people/remove", parseManagedPerson, { body: { id, confirm } }),
  passwordLink: (id: string) =>
    request("/api/admin/people/password-link", (value) => str(obj(value, "link").link), { body: { id } }),
  invitations: (state?: InvitationState, signal?: AbortSignal) =>
    request("/api/admin/invitations" + (state ? "?state=" + state : ""), parseInvitations, { signal }),
  invite: (body: InvitationBody) => request("/api/admin/invitations", parseNewInvitation, { body: { ...body } }),
  revokeInvitation: (id: string) => request("/api/admin/invitations/revoke", parseInvitation, { body: { id } }),
  setRolePermissions: (setting: string, permissions: string[] | null) =>
    request("/api/admin/settings", nothing, { body: permissions === null ? { key: setting, reset: true } : { key: setting, value: permissions } }),
}
