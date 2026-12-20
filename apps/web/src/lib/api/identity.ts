/**
 * Who this browser is: the PocketBase session token and the remembered
 * profile. Browsers from the Python server may still hold its device token
 * (LEGACY_TOKEN_KEY); it is sent once, to /api/me, exchanged for a session
 * and forgotten. New browsers never make one.
 */
import { isRecord, parseIdentity } from "./parse"
import type { Identity } from "./types"

export const SESSION_KEY = "fair-play-auth-token"
export const PERSON_KEY = "fair-play-person"
/** Keys from before the rename; read once, then removed. */
export const LEGACY_TOKEN_KEY = "office-radio-token"
export const LEGACY_PERSON_KEY = "office-radio-person"

let sessionToken: string | null = null

export function getSessionToken(): string {
  try {
    return localStorage.getItem(SESSION_KEY) ?? sessionToken ?? ""
  } catch {
    return sessionToken ?? ""
  }
}

export function saveSessionToken(value: string): void {
  sessionToken = value
  try {
    if (value) localStorage.setItem(SESSION_KEY, value)
    else localStorage.removeItem(SESSION_KEY)
  } catch {
    // The session is still available in this tab.
  }
}

/** The Python server's device token, while this browser still has one. */
export function getLegacyToken(): string {
  try {
    return localStorage.getItem(LEGACY_TOKEN_KEY) ?? ""
  } catch {
    return ""
  }
}

export function forgetLegacyToken(): void {
  try {
    localStorage.removeItem(LEGACY_TOKEN_KEY)
  } catch {
    // Nothing to forget.
  }
}

export function loadIdentity(): Identity | null {
  try {
    const raw = localStorage.getItem(PERSON_KEY) ?? localStorage.getItem(LEGACY_PERSON_KEY)
    const value: unknown = JSON.parse(raw || "null")
    return isRecord(value) && typeof value.id === "string" && typeof value.name === "string" ? parseIdentity(value) : null
  } catch {
    return null
  }
}

/** After signing out: this browser starts again as nobody. */
export function forgetIdentity(): void {
  saveSessionToken("")
  try {
    localStorage.removeItem(PERSON_KEY)
    localStorage.removeItem(LEGACY_PERSON_KEY)
    localStorage.removeItem(LEGACY_TOKEN_KEY)
  } catch {
    // Forgotten for this visit only.
  }
}

export function saveIdentity(identity: Identity): void {
  try {
    localStorage.setItem(PERSON_KEY, JSON.stringify(identity))
    localStorage.removeItem(LEGACY_PERSON_KEY)
  } catch {
    // Remembered for this visit only.
  }
}

/** Tests only. */
export function resetTokenForTests(): void {
  sessionToken = null
}
