/**
 * Instance settings as GET /api/admin/settings describes them
 * (apps/server/internal/settings, Entry), and the endpoints that change
 * them. Provider settings share the shape on their own route
 * (lib/api/providers.ts). Secrets never carry a value, only whether one is set.
 */
import { request } from "./client"
import { isRecord, ResponseShapeError } from "./parse"

export type SettingKind = "string" | "text" | "bool" | "enum" | "int" | "list"
export type SettingSource = "default" | "stored" | "environment"

export interface SettingEntry {
  key: string
  kind: SettingKind
  scope: "public" | "admin"
  label: string
  description?: string
  value?: unknown
  default?: unknown
  options?: string[]
  min?: number
  max?: number
  source: SettingSource
  /** Set by the environment: it can't be changed here. */
  locked: boolean
  restart: boolean
  pendingRestart: boolean
  secret: boolean
  /** A secret has a value. */
  set: boolean
}

export interface SettingsList {
  revision: number
  settings: SettingEntry[]
}

const KINDS: readonly SettingKind[] = ["string", "text", "bool", "enum", "int", "list"]
const SOURCES: readonly SettingSource[] = ["default", "stored", "environment"]
const str = (value: unknown): string => (typeof value === "string" ? value : "")
const num = (value: unknown): number | undefined => (typeof value === "number" && Number.isFinite(value) ? value : undefined)

export function parseSettingEntry(value: unknown): SettingEntry {
  if (!isRecord(value) || typeof value.key !== "string") throw new ResponseShapeError("setting")
  const entry: SettingEntry = {
    key: value.key,
    kind: KINDS.find((k) => k === value.kind) ?? "string",
    scope: value.scope === "public" ? "public" : "admin",
    label: str(value.label) || value.key,
    description: str(value.description) || undefined,
    value: value.value,
    default: value.default,
    options: Array.isArray(value.options) ? value.options.filter((o): o is string => typeof o === "string") : [],
    min: num(value.min),
    max: num(value.max),
    source: SOURCES.find((s) => s === value.source) ?? "default",
    locked: value.locked === true,
    restart: value.restart === true,
    pendingRestart: value.pendingRestart === true,
    secret: value.secret === true,
    set: value.set === true,
  }
  return entry
}

export function parseSettingsList(value: unknown): SettingsList {
  if (!isRecord(value) || !Array.isArray(value.settings)) throw new ResponseShapeError("settings")
  return { revision: num(value.revision) ?? 0, settings: value.settings.map(parseSettingEntry) }
}

/** A setting's value as a form shows it: its stored or default value. */
export function settingValue(entry: SettingEntry): unknown {
  return entry.value === undefined ? entry.default : entry.value
}

export const settingsApi = {
  list: (signal?: AbortSignal) => request("/api/admin/settings", parseSettingsList, { signal }),
  /** Stores a value, or with undefined goes back to the default. Needs settings.manage. */
  change: (key: string, value: unknown) =>
    request("/api/admin/settings", parseSettingsList, { body: value === undefined ? { key, reset: true } : { key, value } }),
}
