import { describe, expect, it } from "vitest"
import { parseProviderSettings, parseProvidersOverview, parseServices } from "./providers"
import { ResponseShapeError } from "./parse"

describe("provider parsers", () => {
  it("keeps only well-formed services and gives a catalogue a known icon", () => {
    const services = parseServices({ services: [
      { id: "tidal", name: "Tidal", kind: "stream", capabilities: ["search", "radio"], available: true },
      { id: "tapes", name: "Office Tapes", kind: "catalogue", icon: "<script>", capabilities: ["recordings"], available: true, longSeconds: 600 },
      { name: "no id" },
    ] })
    expect(services.map((s) => s.id)).toEqual(["tidal", "tapes"])
    expect(services[0].icon).toBeUndefined()
    expect(services[1]).toMatchObject({ icon: "note", longSeconds: 600, kind: "catalogue" })
    expect(() => parseServices({})).toThrow(ResponseShapeError)
  })

  it("reads the admin overview with unknown ladder rungs as unknown", () => {
    const overview = parseProvidersOverview({
      providers: [{ id: "spotify", name: "Spotify", kind: "stream", installed: "maybe", authenticated: "yes", enabled: true, reason: "no_owner", account: "personal" }],
      player: { kind: "volumio", endpoints: { rest: "http://volumio.local", live: "http://volumio.local", remote: true }, sources: ["tidal"] },
      host: { mode: "auto", local: false },
    })
    expect(overview.providers[0]).toMatchObject({ installed: "unknown", authenticated: "yes", account: "personal", reason: "no_owner", locked: [] })
    expect(overview.player.endpoints.remote).toBe(true)
    expect(overview.host).toMatchObject({ local: false, spotifyRadio: false, journal: false })
    expect(overview.library.matching).toEqual({ matched: 0, missed: 0 })
  })

  it("never needs a secret's value", () => {
    const { settings } = parseProviderSettings({ revision: 3, settings: [{ key: "metadata.discogs.token", kind: "string", secret: true, set: true }] })
    expect(settings[0]).toMatchObject({ secret: true, set: true, value: undefined })
  })
})
