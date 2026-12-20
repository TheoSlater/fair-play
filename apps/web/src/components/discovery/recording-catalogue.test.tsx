import { screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { useEffect } from "react"
import { App } from "@/App"
import { useIdentity } from "@/providers/identity"
import { RecordingCatalogue, recordingMatches } from "./RecordingCatalogue"
import { parseRecordingCatalogue, parseQueue } from "@/lib/api/parse"
import { keys } from "@/hooks/use-server"
import { SERVICES_KEY } from "@/hooks/use-providers"
import { parseServices } from "@/lib/api/providers"
import { setCurrentCatalogue } from "@/lib/services"
import { mockFetch, queueBody, person } from "@/test/fetch"
import { renderWith, testClient } from "@/test/render"

const recording = (id: string, extra: Record<string, unknown> = {}) => ({
  id, recordingId: id, uri: `merge-conflict://sessions/${id}`, service: "merge-conflict", source: "Merge Conflict",
  title: "Office rehearsal", artist: "Merge Conflict", album: "", art: "", duration: 2100, kind: "Session",
  recordedAt: "2026-11-11 12:00:00.000Z", note: "An ambient rehearsal.", tags: ["ambient"], format: "MP3", available: true, reason: "", ...extra,
})
const catalogue = { recordings: [recording("a".repeat(15)), recording("b".repeat(15), { title: "Short cut", duration: 234, kind: "Cut", format: "WAV" })], stale: false, issue: "", rejected: 0, longRecordingSeconds: 900 }
// The office's catalogue, as its provider settings configure it.
const services = { services: [{ id: "merge-conflict", name: "Merge Conflict", kind: "catalogue", icon: "branch", capabilities: ["recordings"], available: true, longSeconds: 900 }] }
const office = parseServices(services)[0]
afterEach(() => setCurrentCatalogue(undefined))

function setup() {
  setCurrentCatalogue(office)
  const { calls } = mockFetch({
    "GET /api/catalogue": () => ({ body: catalogue }),
    "GET /api/services": () => ({ body: services }),
    "POST /api/requests": () => ({ body: queueBody() }),
  })
  const client = testClient()
  client.setQueryData(keys.queue, parseQueue(queueBody()))
  client.setQueryData(SERVICES_KEY, parseServices(services))
  renderWith(<RecordingCatalogue />, { client, identity: person("me", "Alex") })
  return calls
}

describe("catalogue discovery", () => {
  it("searches title, date, tags and notes without depending on Volumio", () => {
    const item = parseRecordingCatalogue(catalogue).recordings[0]
    for (const term of ["office", "2026-11", "ambient", "rehearsal"]) expect(recordingMatches(item, term)).toBe(true)
    expect(recordingMatches(item, "not present")).toBe(false)
  })

  it("shows formats, dates and durations, expands full details and filters sessions versus cuts", async () => {
    setup()
    const details = await screen.findByRole("button", { name: "Details for Office rehearsal" })
    expect(details).toHaveTextContent("35:00")
    expect(details).toHaveTextContent("MP3")
    await userEvent.click(details)
    expect(await screen.findByText("An ambient rehearsal.")).toBeInTheDocument()
    await userEvent.click(screen.getByRole("button", { name: "Cuts" }))
    expect(screen.queryByRole("button", { name: "Details for Office rehearsal" })).toBeNull()
    expect(screen.getByRole("button", { name: "Details for Short cut" })).toHaveTextContent("WAV")
  })

  it("requires confirmation for a long recording and sends only the stable source reference", async () => {
    const calls = setup()
    await userEvent.click(await screen.findByRole("button", { name: "Queue Office rehearsal" }))
    const dialog = await screen.findByRole("dialog")
    expect(dialog).toHaveTextContent("one fair queue turn")
    expect(dialog).toHaveTextContent("35:00")
    expect(calls.some((call) => call.path === "/api/requests")).toBe(false)
    await userEvent.click(within(dialog).getByRole("button", { name: "Queue recording" }))
    await waitFor(() => expect(calls.some((call) => call.path === "/api/requests")).toBe(true))
    const body = calls.find((call) => call.path === "/api/requests")?.body
    expect(body?.confirmLongRecordings).toBe(true)
    expect(body?.tracks).toEqual([expect.objectContaining({ uri: "merge-conflict://sessions/"+"a".repeat(15), service: "merge-conflict" })])
    expect(JSON.stringify(body)).not.toContain("api/files")
  })

  it("cancels a long request without queuing, while a short cut queues directly", async () => {
    const calls = setup()
    await userEvent.click(await screen.findByRole("button", { name: "Queue Office rehearsal" }))
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Cancel" }))
    expect(calls.some((call) => call.path === "/api/requests")).toBe(false)
    await userEvent.click(screen.getByRole("button", { name: "Queue Short cut" }))
    await waitFor(() => expect(calls.some((call) => call.path === "/api/requests")).toBe(true))
  })

  it("renders and fetches nothing without a configured catalogue", async () => {
    const { calls } = mockFetch({ "GET /api/services": () => ({ body: { services: [] } }) })
    const client = testClient()
    client.setQueryData(SERVICES_KEY, [])
    renderWith(<RecordingCatalogue />, { client, identity: person("me", "Alex") })
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(screen.queryByRole("region", { name: /recordings/ })).toBeNull()
    expect(calls.some((call) => call.path === "/api/catalogue")).toBe(false)
  })
})


function DiscoveryWithJoin() {
  const { setPanel } = useIdentity()
  useEffect(() => { setPanel("library") }, [setPanel])
  return <App />
}

describe("recording consent inside discovery", () => {
  beforeEach(() => { vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })) })
  afterEach(() => vi.unstubAllGlobals())

  it("lets a new requester type their name, then confirm a long recording without competing focus traps", async () => {
    const { calls } = mockFetch({
      "GET /api/catalogue": () => ({ body: catalogue }),
      "GET /api/services": () => ({ body: services }),
      "POST /api/join": () => ({ body: { id: "me", name: "Robin" } }),
      "POST /api/requests": () => ({ body: queueBody() }),
      "GET /api/queue": () => ({ body: queueBody({ sources: ["merge-conflict", "tidal"] }) }),
    })
    const client = testClient()
    client.setQueryData(keys.queue, parseQueue(queueBody({ sources: ["merge-conflict", "tidal"] })))
    renderWith(<DiscoveryWithJoin />, { client })
    await userEvent.click(await screen.findByRole("button", { name: "Merge Conflict" }))
    await userEvent.click(await screen.findByRole("button", { name: "Queue Office rehearsal" }))
    const name = await screen.findByLabelText("Your name")
    await userEvent.type(name, "Robin")
    expect(name).toHaveValue("Robin")
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    const confirmation = await screen.findByRole("heading", { name: "Queue a long recording?" })
    expect(confirmation).toBeInTheDocument()
    await userEvent.click(screen.getByRole("button", { name: "Queue recording" }))
    await waitFor(() => expect(calls.some((call) => call.path === "/api/requests")).toBe(true))
  })
})
