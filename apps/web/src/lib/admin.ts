/**
 * The admin area: which sections someone may open, and the words its
 * controls show for setting values the server names by id.
 */
import type { Identity } from "@/lib/api/types"

export type AdminSection = "general" | "people" | "roles" | "invitations" | "sign-in" | "services" | "playback" | "data"

interface SectionInfo {
  id: AdminSection
  label: string
  /** Any one of these opens the section. */
  needs: string[]
}

export const ADMIN_SECTIONS: readonly SectionInfo[] = [
  { id: "general", label: "General", needs: ["settings.read"] },
  { id: "people", label: "People", needs: ["people.manage"] },
  { id: "roles", label: "Roles", needs: ["roles.assign"] },
  { id: "invitations", label: "Invitations", needs: ["invitations.manage"] },
  { id: "sign-in", label: "Sign-in", needs: ["settings.read"] },
  { id: "services", label: "Music services", needs: ["providers.manage"] },
  { id: "playback", label: "Playback", needs: ["settings.read"] },
  { id: "data", label: "Data", needs: ["settings.read", "data.manage"] },
]

export function can(identity: Identity | null | undefined, permission: string): boolean {
  return identity?.permissions?.includes(permission) ?? false
}

export function adminSections(identity: Identity | null | undefined): SectionInfo[] {
  return ADMIN_SECTIONS.filter((section) => section.needs.some((permission) => can(identity, permission)))
}

const OPTION_LABELS: Record<string, Record<string, string>> = {
  "auth.registration": { open: "Anyone", invitation: "By invitation", closed: "Nobody" },
  "auth.defaultRole": { member: "Member", guest: "Guest" },
  "queue.reset": { daily: "Every day", scheduled: "On chosen days", manual: "By hand" },
  "queue.duplicates": { allow: "Allowed", person: "Not twice per person", queue: "Not twice in the queue" },
  "playback.skip": { anyone: "Any track", own: "Own requests only" },
  "catalogue.refresh": { "5m": "Every 5 minutes", "15m": "Every 15 minutes", "1h": "Every hour", "6h": "Every 6 hours" },
  "catalogue.maxRecords": { "500": "500", "1000": "1,000", "5000": "5,000" },
  "library.syncEvery": { off: "Off", "1h": "Every hour", "6h": "Every 6 hours", "24h": "Every day" },
  "host.features": { auto: "Automatic", on: "On", off: "Off" },
}

const SERVICE_OPTIONS: Record<string, Record<string, string>> = {
  account: { shared: "Shared", personal: "Personal" },
  claim: { anyone: "Anyone", admins: "Admins" },
}

/** The words for one of a setting's options. */
export function optionLabel(key: string, option: string): string {
  const field = key.startsWith("services.") ? key.split(".").at(-1) ?? "" : ""
  const label = OPTION_LABELS[key]?.[option] ?? SERVICE_OPTIONS[field]?.[option]
  if (label) return label
  return option ? option[0].toUpperCase() + option.slice(1) : option
}

export const ROLE_LABELS = { admin: "Admin", member: "Member", guest: "Guest" } as const

/** Permission names as the roles grid shows them. */
export const PERMISSION_LABELS: Record<string, string> = {
  "queue.read": "See the queue",
  "queue.request": "Request tracks",
  "queue.manage": "Change anyone's requests",
  "playback.control": "Play and pause",
  "playback.skip": "Skip any track",
  "playback.volume": "Change the volume",
  "vibe.set": "Choose the vibe",
  "search.use": "Search and browse",
  "library.read": "See the library",
  "library.edit": "Edit the library",
  "genres.edit": "Tag genres",
  "likes.vote": "Like tracks",
  "accounts.own": "Own music accounts",
  "accounts.manage": "Manage anyone's music accounts",
  "stats.own": "See own stats",
  "record.read": "Read Track Record",
  "diagnostics.read": "Developer console",
  "settings.read": "See settings",
  "settings.manage": "Change settings",
  "people.manage": "Manage people",
  "roles.assign": "Assign roles",
  "invitations.manage": "Invite people",
  "providers.manage": "Manage music services",
  "logs.read": "Read server logs",
  "data.manage": "Export data and apply retention",
}

export const DAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const
export const DAY_LABELS: Record<(typeof DAYS)[number], string> = { mon: "M", tue: "T", wed: "W", thu: "T", fri: "F", sat: "S", sun: "S" }
export const DAY_NAMES: Record<(typeof DAYS)[number], string> = {
  mon: "Monday", tue: "Tuesday", wed: "Wednesday", thu: "Thursday", fri: "Friday", sat: "Saturday", sun: "Sunday",
}
