/**
 * Music services, the custom catalogue, metadata services and the player:
 * typed shapes, parsers and endpoints. Browsers read /api/services; the admin
 * routes need providers.manage (or accounts.manage for owners). No response
 * ever carries a credential: secret settings only say whether they are set.
 */
import { request } from "./client"
import { isRecord, ResponseShapeError } from "./parse"

export type ProviderKind = "stream" | "catalogue" | "metadata"
export type Tristate = "yes" | "no" | "unknown"
export type ProviderReason = "off" | "not_installed" | "not_configured" | "unauthenticated" | "account_off" | "unreachable" | "no_owner" | "restart"

/** Icons a catalogue may choose; anything else falls back to the note. */
export const CATALOGUE_ICONS = ["note", "branch", "mic", "disc", "wave", "radio"] as const
export type CatalogueIcon = (typeof CATALOGUE_ICONS)[number]

/** A service as every browser sees it. */
export interface PublicService {
  id: string
  name: string
  kind: ProviderKind
  icon?: CatalogueIcon
  capabilities: string[]
  available: boolean
  personal: boolean
  /** The catalogue's long-recording threshold, in seconds. */
  longSeconds?: number
}

export type ActivityState = "idle" | "working" | "cooling" | "failing" | "off"
const ACTIVITY: readonly ActivityState[] = ["idle", "working", "cooling", "failing", "off"]

export interface ServiceActivity {
  state: ActivityState
  lastOk?: number
  lastError?: string
  errorAt?: number
  coolingUntil?: number
  detail?: Record<string, unknown>
}

/** A provider as administrators see it: every rung of the ladder. */
export interface ProviderStatus {
  id: string
  name: string
  kind: ProviderKind
  icon?: string
  capabilities: string[]
  supported: boolean
  installed: Tristate
  configured: boolean
  authenticated: Tristate
  enabled: boolean
  available: boolean
  /** The first rung missing (a ProviderReason; newer servers may add more). */
  reason?: string
  locked: string[]
  account?: "shared" | "personal"
  claim?: "anyone" | "admins"
  ownerId?: string
  owner?: string
  status?: ServiceActivity
}

export interface EngineEndpoints { rest: string; live: string; remote: boolean }

export interface PlayerStatus {
  kind: string
  endpoints: EngineEndpoints
  connected: boolean
  sourcesCheckedAt?: number
  sourcesError?: string
  sources: string[]
  locked: string[]
}

export interface HostCapabilities {
  mode: "auto" | "on" | "off"
  local: boolean
  spotifyRadio: boolean
  journal: boolean
  pluginConfig: boolean
}

export interface LibraryWork {
  autoTag: boolean
  matchSources: boolean
  syncEvery: string
  counts: Record<string, unknown>
  matching: { matched: number; missed: number }
  activity: Record<string, unknown>
}

export interface ProvidersOverview {
  providers: ProviderStatus[]
  player: PlayerStatus
  host: HostCapabilities
  library: LibraryWork
}

export interface ProviderSetting {
  key: string
  kind: string
  scope: string
  label: string
  description: string
  value?: unknown
  default?: unknown
  options: string[]
  max?: number
  source: string
  locked: boolean
  restart: boolean
  pendingRestart: boolean
  secret: boolean
  /** A secret has a value. */
  set: boolean
  updatedBy?: string
  updatedAt?: number
}

export interface ProviderSettings { revision: number; settings: ProviderSetting[] }

export type ProviderTestKind = "volumio" | "catalogue"
export interface ProviderTest { ok: boolean; error?: string; remote?: boolean; recordings?: number }

export type ProviderSetupState = "done" | "todo" | "attention" | "skipped"
const SETUP_STATES: readonly ProviderSetupState[] = ["done", "todo", "attention", "skipped"]

export interface ProviderSetupStep {
  /** player, services, accounts, catalogue or metadata. */
  id: string
  title: string
  required: boolean
  done: boolean
  state: ProviderSetupState
  problem?: string
  settings: string[]
  test?: ProviderTestKind
}

const str = (value: unknown, fallback = ""): string => (typeof value === "string" ? value : fallback)
const num = (value: unknown): number | undefined => (typeof value === "number" && Number.isFinite(value) ? value : undefined)
const bool = (value: unknown): boolean => value === true
const strings = (value: unknown): string[] => (Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [])
const kind = (value: unknown): ProviderKind => (value === "catalogue" || value === "metadata" ? value : "stream")
const tristate = (value: unknown): Tristate => (value === "yes" || value === "no" ? value : "unknown")
const obj = (value: unknown): Record<string, unknown> => (isRecord(value) ? value : {})

function record(value: unknown, what: string): Record<string, unknown> {
  if (!isRecord(value)) throw new ResponseShapeError(what)
  return value
}

const isIcon = (value: unknown): value is CatalogueIcon => CATALOGUE_ICONS.some((icon) => icon === value)

export function parsePublicService(value: unknown): PublicService | null {
  if (!isRecord(value) || typeof value.id !== "string" || !value.id || typeof value.name !== "string") return null
  const service: PublicService = {
    id: value.id, name: value.name, kind: kind(value.kind), capabilities: strings(value.capabilities),
    available: bool(value.available), personal: bool(value.personal),
  }
  if (service.kind === "catalogue") service.icon = isIcon(value.icon) ? value.icon : "note"
  const long = num(value.longSeconds)
  if (long) service.longSeconds = long
  return service
}

export function parseServices(value: unknown): PublicService[] {
  const data = record(value, "list of services")
  if (!Array.isArray(data.services)) throw new ResponseShapeError("list of services")
  return data.services.map(parsePublicService).filter((s): s is PublicService => s !== null)
}

function parseActivity(value: unknown): ServiceActivity | undefined {
  if (!isRecord(value)) return undefined
  return {
    state: ACTIVITY.find((state) => state === value.state) ?? "idle", lastOk: num(value.lastOk), lastError: str(value.lastError) || undefined,
    errorAt: num(value.errorAt), coolingUntil: num(value.coolingUntil), detail: isRecord(value.detail) ? value.detail : undefined,
  }
}

export function parseProviderStatus(value: unknown): ProviderStatus {
  const data = record(value, "provider")
  if (typeof data.id !== "string") throw new ResponseShapeError("provider")
  return {
    id: data.id, name: str(data.name, data.id), kind: kind(data.kind), icon: str(data.icon) || undefined,
    capabilities: strings(data.capabilities), supported: bool(data.supported), installed: tristate(data.installed),
    configured: bool(data.configured), authenticated: tristate(data.authenticated), enabled: bool(data.enabled),
    available: bool(data.available), reason: str(data.reason) || undefined, locked: strings(data.locked),
    account: data.account === "shared" || data.account === "personal" ? data.account : undefined,
    claim: data.claim === "anyone" || data.claim === "admins" ? data.claim : undefined,
    ownerId: str(data.ownerId) || undefined, owner: str(data.owner) || undefined, status: parseActivity(data.status),
  }
}

export function parseProvidersOverview(value: unknown): ProvidersOverview {
  const data = record(value, "provider overview")
  if (!Array.isArray(data.providers)) throw new ResponseShapeError("provider overview")
  const player = obj(data.player)
  const endpoints = obj(player.endpoints)
  const host = obj(data.host)
  const library = obj(data.library)
  const matching = obj(library.matching)
  return {
    providers: data.providers.map(parseProviderStatus),
    player: {
      kind: str(player.kind, "volumio"),
      endpoints: { rest: str(endpoints.rest), live: str(endpoints.live), remote: bool(endpoints.remote) },
      connected: bool(player.connected), sourcesCheckedAt: num(player.sourcesCheckedAt),
      sourcesError: str(player.sourcesError) || undefined, sources: strings(player.sources), locked: strings(player.locked),
    },
    host: {
      mode: host.mode === "on" || host.mode === "off" ? host.mode : "auto", local: bool(host.local), spotifyRadio: bool(host.spotifyRadio),
      journal: bool(host.journal), pluginConfig: bool(host.pluginConfig),
    },
    library: {
      autoTag: bool(library.autoTag), matchSources: bool(library.matchSources), syncEvery: str(library.syncEvery, "off"),
      counts: obj(library.counts), matching: { matched: num(matching.matched) ?? 0, missed: num(matching.missed) ?? 0 },
      activity: obj(library.activity),
    },
  }
}

export function parseProviderSettings(value: unknown): ProviderSettings {
  const data = record(value, "provider settings")
  if (!Array.isArray(data.settings)) throw new ResponseShapeError("provider settings")
  return {
    revision: num(data.revision) ?? 0,
    settings: data.settings.map((raw: unknown) => {
      const item = record(raw, "provider setting")
      if (typeof item.key !== "string") throw new ResponseShapeError("provider setting")
      return {
        key: item.key, kind: str(item.kind), scope: str(item.scope), label: str(item.label, item.key),
        description: str(item.description), value: item.value, default: item.default, options: strings(item.options),
        max: num(item.max), source: str(item.source), locked: bool(item.locked), restart: bool(item.restart),
        pendingRestart: bool(item.pendingRestart), secret: bool(item.secret), set: bool(item.set),
        updatedBy: str(item.updatedBy) || undefined, updatedAt: num(item.updatedAt),
      }
    }),
  }
}

export function parseProviderTest(value: unknown): ProviderTest {
  const data = record(value, "test result")
  return { ok: bool(data.ok), error: str(data.error) || undefined, remote: typeof data.remote === "boolean" ? data.remote : undefined, recordings: num(data.recordings) }
}

export function parseProviderSetup(value: unknown): ProviderSetupStep[] {
  const data = record(value, "provider setup")
  if (!Array.isArray(data.steps)) throw new ResponseShapeError("provider setup")
  return data.steps.map((raw: unknown) => {
    const step = record(raw, "setup step")
    if (typeof step.id !== "string") throw new ResponseShapeError("setup step")
    return {
      id: step.id, title: str(step.title, step.id), required: bool(step.required), done: bool(step.done),
      state: SETUP_STATES.find((state) => state === step.state) ?? "todo", problem: str(step.problem) || undefined, settings: strings(step.settings),
      test: step.test === "volumio" || step.test === "catalogue" ? step.test : undefined,
    }
  })
}

export const providersApi = {
  services: (signal?: AbortSignal) => request("/api/services", parseServices, { signal }),
  overview: (signal?: AbortSignal) => request("/api/admin/providers", parseProvidersOverview, { signal }),
  refresh: () => request("/api/admin/providers/refresh", parseProvidersOverview, { body: {} }),
  settings: (signal?: AbortSignal) => request("/api/admin/providers/settings", parseProviderSettings, { signal }),
  set: (key: string, value: unknown) => request("/api/admin/providers/settings", parseProviderSettings, { body: { key, value } }),
  reset: (key: string) => request("/api/admin/providers/settings", parseProviderSettings, { body: { key, reset: true } }),
  test: (kind: ProviderTestKind, url?: string) =>
    request("/api/admin/providers/test", parseProviderTest, { body: url ? { kind, url } : { kind }, timeout: 30000 }),
  /** Gives a personal account to a person by id, or to nobody (""). */
  assignOwner: (source: string, person: string) => request("/api/admin/accounts/owner", parseProvidersOverview, { body: { source, person } }),
  setup: (signal?: AbortSignal) => request("/api/admin/setup/providers", parseProviderSetup, { signal }),
}
