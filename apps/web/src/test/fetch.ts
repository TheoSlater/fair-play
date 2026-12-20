import { vi } from "vitest"

export interface Call {
  method: string
  path: string
  body: Record<string, unknown> | null
}

type Handler = (call: Call) => { status?: number; body: unknown } | Promise<{ status?: number; body: unknown }>

/** Route-based fetch stub: "GET /api/queue" or "POST /api/requests" -> handler. Records every call. */
export function mockFetch(routes: Record<string, Handler>) {
  const calls: Call[] = []
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, "http://localhost")
    const method = init?.method ?? "GET"
    const raw = typeof init?.body === "string" ? init.body : null
    const parsed: unknown = raw ? JSON.parse(raw) : null
    const body = parsed !== null && typeof parsed === "object" && !Array.isArray(parsed) ? Object.fromEntries(Object.entries(parsed)) : null
    const call: Call = { method, path: url.pathname + url.search, body }
    calls.push(call)
    const handler = routes[`${method} ${url.pathname}`]
    if (!handler) return new Response(JSON.stringify({ error: "Not found" }), { status: 404 })
    const result = await handler(call)
    return new Response(JSON.stringify(result.body), { status: result.status ?? 200, headers: { "Content-Type": "application/json" } })
  })
  vi.stubGlobal("fetch", fetchMock)
  return { calls, fetchMock }
}

export const track = (n: number, extra: Record<string, unknown> = {}) => ({
  uri: `tidal://song/${n}`, service: "tidal", source: "Tidal", title: `Song ${n}`, artist: "Artist", album: "Album",
  duration: 200 + n, art: `/api/art?src=${n}`, ...extra,
})

export const queueBody = (overrides: Record<string, unknown> = {}) => ({
  session: "2026-11-16", playbackEnabled: false, sources: ["tidal", "ytmusic"],
  playback: { enabled: false, mode: "off", current: null, message: "Start the jukebox to play requests.", error: "" },
  failed: [], queue: [], ...overrides,
})

/** A joined person as the server describes them: a guest unless told otherwise. */
export const person = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id, name, guest: true, fullName: "", email: "", avatar: "", ...extra,
})
