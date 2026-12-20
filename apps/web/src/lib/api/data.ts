/**
 * Retention and data export (docs/generalisation/hardening.md). Exports need
 * the session header, so they are fetched and saved as a file rather than
 * opened as a link.
 */
import { request } from "./client"
import { isRecord, ResponseShapeError } from "./parse"

export interface RetentionResult {
  plays: number
  playEvents: number
  requests: number
  turns: number
  likes: number
}

function parseRetention(value: unknown): RetentionResult {
  if (!isRecord(value)) throw new ResponseShapeError("retention result")
  const n = (v: unknown) => (typeof v === "number" ? v : 0)
  return { plays: n(value.plays), playEvents: n(value.playEvents), requests: n(value.requests), turns: n(value.turns), likes: n(value.likes) }
}

const raw = (value: unknown) => value

export const dataApi = {
  /** Applies the retention settings now (data.manage). */
  applyRetention: () => request("/api/admin/data/retention", parseRetention, { body: {} }),
  myExport: () => request("/api/me/export", raw, { timeout: 60000 }),
  /** Anyone's data, removed people included (data.manage). */
  personExport: (id: string) => request("/api/admin/people/export?id=" + encodeURIComponent(id), raw, { timeout: 60000 }),
}

/** Saves an export as a JSON file. */
export function saveJSON(value: unknown, filename: string) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(value, null, 2)], { type: "application/json" }))
  const link = document.createElement("a")
  link.href = url
  link.download = filename
  document.body.append(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
