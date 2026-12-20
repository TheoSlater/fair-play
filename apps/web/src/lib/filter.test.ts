import { describe, expect, it } from "vitest"
import { parseSearch } from "./api/parse"
import { filterResults, visibleSources } from "./filter"
import { recognise, looksLikeLink } from "./playlist-links"
import { track } from "@/test/fetch"

const results = parseSearch({
  tracks: [track(1), track(2, { service: "ytmusic" }), track(3, { service: "spop" })],
  folders: [
    { ...track(10), kind: "Artist" }, { ...track(11), kind: "Playlist" }, { ...track(12, { service: "ytmusic" }), kind: "Album" },
  ],
})

describe("search filters", () => {
  it("filters by source, treating spop as Spotify", () => {
    expect(filterResults(results, "spotify", "all").tracks.map((t) => t.uri)).toEqual(["tidal://song/3"])
    expect(filterResults(results, "ytmusic", "all").folders.map((f) => f.kind)).toEqual(["Album"])
  })

  it("orders collections albums, playlists, artists", () => {
    expect(filterResults(results, "all", "all").folders.map((f) => f.kind)).toEqual(["Album", "Playlist", "Artist"])
  })

  it("filters by type", () => {
    expect(filterResults(results, "all", "Track").folders).toEqual([])
    expect(filterResults(results, "all", "Playlist")).toMatchObject({ tracks: [], folders: [{ kind: "Playlist" }] })
  })

  it("shows enabled sources before a search has run", () => {
    expect(visibleSources(new Set(["tidal", "ytmusic"]))).toEqual(["all", "tidal", "ytmusic"])
    expect(visibleSources(new Set(["tidal", "spotify"]))).toEqual(["all", "tidal", "spotify"])
    expect(visibleSources(undefined)).toEqual(["all"])
  })
})

describe("playlist links", () => {
  it("recognises providers by exact host", () => {
    expect(recognise("https://tidal.com/browse/playlist/abc")).toBe("tidal")
    expect(recognise("music.youtube.com/playlist?list=PL1")).toBe("ytmusic")
    expect(recognise("spotify:playlist:abc")).toBe("spotify")
    expect(recognise("https://tidal.com.evil.test/playlist/x")).toBeNull()
    expect(recognise("hello there")).toBeNull()
  })
  it("tells links from search terms", () => {
    expect(looksLikeLink("https://x.test/a")).toBe(true)
    expect(looksLikeLink("tidal.com/playlist/x")).toBe(true)
    expect(looksLikeLink("massive attack")).toBe(false)
  })
})
