import { useEffect } from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { isRecord, parseLibraryCollection, parseLibraryTrack, parsePeople, parsePlayer, parseQueue, parseVibes, parseVotes } from "@/lib/api/parse"

import { reachability } from "@/lib/api/reachability"
import { request } from "@/lib/api/client"
import { getSessionToken } from "@/lib/api/identity"
import { parseInstance, type Instance } from "@/lib/instance"
import { parseServices } from "@/lib/api/providers"
import type { Library } from "@/lib/api/types"

export const LIBRARY_KEY = ["office-library"] as const
export const VOTES_KEY = ["office-votes"] as const
export const PLAYER_CONNECTION_KEY = ["player-connection"] as const
export const OFFICE_LIKES_KEY = ["office-likes"] as const
export const LIVE_KEY = ["live-connection"] as const
export const LIVE_INSTANCE_KEY = ["live-instance"] as const
/** The instance's public settings (see use-instance). */
export const INSTANCE_KEY = ["instance"] as const
export const SERVICES_KEY = ["services"] as const
export function useLiveConnected() {
  return useQuery({ queryKey: LIVE_KEY, queryFn: () => false, enabled: false, initialData: false }).data
}

export function usePlayerConnected() {
  return useQuery<boolean | null>({ queryKey: PLAYER_CONNECTION_KEY, enabled: false, initialData: null }).data
}

export function useLiveInstance() {
  return useQuery<string | null>({ queryKey: LIVE_INSTANCE_KEY, enabled: false, initialData: null }).data
}

function delta<T>(value: unknown, parse: (raw: unknown) => T) {
  if (!isRecord(value) || !Array.isArray(value.upsert) || !Array.isArray(value.remove) ||
      !value.remove.every((key) => typeof key === "string")) throw new Error("Invalid live library change")
  return { upsert: value.upsert.map(parse), remove: new Set<string>(value.remove) }
}

function mergeRows<T>(rows: T[], change: ReturnType<typeof delta<T>>, key: (row: T) => string) {
  const next = new Map(rows.map((row) => [key(row), row]))
  for (const id of change.remove) next.delete(id)
  for (const row of change.upsert) next.set(key(row), row)
  return [...next.values()]
}

/** A single-use ticket that opens the live stream as the signed-in person; "" when there is none. */
async function streamTicket(): Promise<string> {
  try {
    return await request("/api/events/ticket", (value) => isRecord(value) && typeof value.ticket === "string" ? value.ticket : "", { body: {} })
  } catch {
    return ""
  }
}

/** One SSE subscription per app. Query remains the only server-state store. */
export function useLiveState() {
  const client = useQueryClient()
  useEffect(() => {
    if (typeof EventSource === "undefined") return
    let source: EventSource | undefined
    let connecting = 0
    let retries = 0
    let retryTimer = 0
    let lastReceived = performance.now()
    let instance = ""
    let revision = -1
    let disposed = false
    let generation = 0
    let applying = Promise.resolve()
    let pending = 0
    const healthy = (value: boolean) => client.setQueryData(LIVE_KEY, value)
    const disconnected = () => {
      healthy(false)
      client.setQueryData(LIVE_INSTANCE_KEY, null)
    }
    // Signed in, the stream opens with a ticket rather than the session
    // token: EventSource can't send headers, and a URL ends up in logs.
    const connect = () => {
      revision = -1
      window.clearTimeout(retryTimer)
      const attempt = ++connecting
      if (!getSessionToken()) {
        open("/api/events", false)
        return
      }
      void streamTicket().then((ticket) => {
        if (disposed || attempt !== connecting) return
        open(ticket ? `/api/events?ticket=${encodeURIComponent(ticket)}` : "/api/events", ticket !== "")
      })
    }
    const open = (url: string, ticketed: boolean) => {
      source?.close()
      const stream = new EventSource(url)
      source = stream
      stream.addEventListener("open", () => { if (source === stream) { generation++; revision = -1; retries = 0 } })
      stream.addEventListener("state", (event: MessageEvent<string>) => {
        if (disposed || source !== stream) return
        if (pending >= 64) {
          disconnected()
          stream.close()
          connect()
          return
        }
        pending++
        lastReceived = performance.now()
        const received = lastReceived
        const receivedGeneration = generation
        // Serialize cancellation/cache writes so a slow REST response cannot
        // overwrite a newer pushed snapshot, including during initialisation.
        applying = applying.then(async () => {
          if (disposed || source !== stream || receivedGeneration !== generation) return
          try {
            const data: unknown = JSON.parse(event.data)
            if (!data || typeof data !== "object" || !("version" in data) || data.version !== 1 || !("instance" in data) || typeof data.instance !== "string" || !("revision" in data) || typeof data.revision !== "number") return
            if (instance !== data.instance) { instance = data.instance; revision = -1 }
            if (data.revision <= revision) return
            if ("baseRevision" in data && data.baseRevision !== revision) {
              disconnected()
              stream.close()
              connect()
              return
            }
            const initial = revision < 0
            const player = "player" in data ? parsePlayer(data.player) : null
            const queue = "queue" in data ? parseQueue(data.queue) : null
            let votes = "votes" in data ? parseVotes(data.votes) : null
            if ("votesDelta" in data && isRecord(data.votesDelta)) {
              const previous = client.getQueryData<ReturnType<typeof parseVotes>>(VOTES_KEY)
              if (previous) {
                const patch = parseVotes(data.votesDelta)
                const next = { ...previous.votes, ...patch.votes }
                if (!Array.isArray(data.votesDelta.remove)) throw new Error("Invalid vote change")
                for (const key of data.votesDelta.remove) if (typeof key === "string") delete next[key]
                votes = { votes: next, people: "people" in data.votesDelta ? patch.people : previous.people }
              } else {
                void client.invalidateQueries({ queryKey: VOTES_KEY })
              }
            }
            const hasLibrary = "libraryTracks" in data || "libraryCollections" in data || "libraryPeople" in data || "libraryTracksDelta" in data || "libraryCollectionsDelta" in data
            const tracks = "libraryTracks" in data && Array.isArray(data.libraryTracks) ? data.libraryTracks.map(parseLibraryTrack) : undefined
            const collections = "libraryCollections" in data && Array.isArray(data.libraryCollections) ? data.libraryCollections.map(parseLibraryCollection) : undefined
            const trackDelta = "libraryTracksDelta" in data ? delta(data.libraryTracksDelta, parseLibraryTrack) : undefined
            const collectionDelta = "libraryCollectionsDelta" in data ? delta(data.libraryCollectionsDelta, parseLibraryCollection) : undefined
            const people = "libraryPeople" in data ? parsePeople(data.libraryPeople) : undefined
            const vibes = "vibeCards" in data ? parseVibes(data.vibeCards) : null
            const settings = "settings" in data ? parseInstance(data.settings) : null
            const services = "services" in data ? parseServices({ services: data.services }) : null
            await Promise.all([
              hasLibrary && client.cancelQueries({ queryKey: LIBRARY_KEY }),
              votes && client.cancelQueries({ queryKey: VOTES_KEY }),
              votes && client.cancelQueries({ queryKey: [...OFFICE_LIKES_KEY, "mine"] }),
              vibes && client.cancelQueries({ queryKey: ["vibes"] }),
              player && client.cancelQueries({ queryKey: ["player"] }),
              queue && client.cancelQueries({ queryKey: ["queue"] }),
              settings && client.cancelQueries({ queryKey: INSTANCE_KEY }),
            ])
            if (disposed || source !== stream || receivedGeneration !== generation) return
            revision = data.revision
            if (client.getQueryData(LIVE_INSTANCE_KEY) !== data.instance) {
              client.setQueryData(LIVE_INSTANCE_KEY, data.instance)
            }
            if (player) client.setQueryData(["player"], { ...player, receivedAt: received })
            if (queue) client.setQueryData(["queue"], queue)
            if (votes) {
              client.setQueryData(VOTES_KEY, votes)
              for (const [key] of client.getQueriesData<string[]>({ queryKey: [...OFFICE_LIKES_KEY, "mine"] })) {
                const person = key[2]
                if (typeof person === "string") client.setQueryData(key, Object.keys(votes.votes).filter((track) => votes.votes[track].people.includes(person)))
              }
            } else if (initial || ("votesRecovery" in data && data.votesRecovery)) {
              void client.invalidateQueries({ queryKey: VOTES_KEY })
              void client.invalidateQueries({ queryKey: OFFICE_LIKES_KEY })
            }
            if (hasLibrary) {
              client.setQueryData<Library>(LIBRARY_KEY, (previous) => {
                if (!previous && (!tracks || !collections || !people)) return undefined
                const priorTracks = tracks ?? previous?.tracks ?? []
                const priorCollections = collections ?? previous?.collections ?? []
                return {
                  tracks: trackDelta ? mergeRows(priorTracks, trackDelta, (row) => row.key).sort((a, b) => b.addedAt - a.addedAt || a.key.localeCompare(b.key)) : priorTracks,
                  collections: collectionDelta ? mergeRows(priorCollections, collectionDelta, (row) => row.id).sort((a, b) => b.createdAt - a.createdAt || a.id.localeCompare(b.id)) : priorCollections,
                  people: people ?? previous?.people ?? {},
                }
              })
              if (!client.getQueryData(LIBRARY_KEY)) void client.invalidateQueries({ queryKey: LIBRARY_KEY })
              if (tracks || trackDelta || collections || collectionDelta) void client.invalidateQueries({ queryKey: ["genres"], refetchType: "none" })
            }
            if ((initial && !hasLibrary) || ("libraryRecovery" in data && data.libraryRecovery)) {
              void client.invalidateQueries({ queryKey: LIBRARY_KEY })
            }
            if (vibes) client.setQueryData(["vibes"], vibes)
            if (services) client.setQueryData(SERVICES_KEY, services)
            if (settings && settings.revision >= (client.getQueryData<Instance>(INSTANCE_KEY)?.revision ?? -1)) {
              client.setQueryData(INSTANCE_KEY, settings)
            }
            if ("connection" in data) {
              client.setQueryData(PLAYER_CONNECTION_KEY, typeof data.connection === "object" && data.connection !== null && "connected" in data.connection && data.connection.connected === true)
            }
            reachability.noteSuccess()
            healthy(true)
          } catch {
            disconnected()
            // Let the watchdog reopen instead of repeatedly reconnecting
            // against an invalid server payload.
            stream.close()
            lastReceived = -Infinity
          }
        }).finally(() => { pending-- })
      })
      stream.addEventListener("heartbeat", () => { if (source === stream) lastReceived = performance.now() })
      stream.onerror = () => {
        if (source !== stream) return
        generation++
        disconnected()
        // A ticket works once: reconnect with a new one rather than letting
        // the browser retry the spent URL.
        if (ticketed) {
          stream.close()
          retryTimer = window.setTimeout(connect, Math.min(15_000, 500 * 2 ** retries++))
        }
      }
    }
    connect()
    const watchdog = window.setInterval(() => {
      if (performance.now() - lastReceived > 25_000) {
        disconnected()
        source?.close()
        lastReceived = performance.now()
        connect()
      }
    }, 5000)
    const visible = () => {
      if (!document.hidden) {
        // Reopen for a complete snapshot, including after background throttling.
        source?.close(); healthy(false); connect()
      }
    }
    document.addEventListener("visibilitychange", visible)
    return () => { disposed = true; source?.close(); clearInterval(watchdog); window.clearTimeout(retryTimer); document.removeEventListener("visibilitychange", visible); disconnected() }
  }, [client])
}
