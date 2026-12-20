import { describe, expect, it } from "vitest"
import { leadArtist, musicLink } from "./music-links"

const yt = "ytmusic/song@explodeTrackData:o=%7B%22type%22%3A%22song%22%2C%22endpoint%22%3A%7B%22type%22%3A%22watch%22%2C%22payload%22%3A%7B%22videoId%22%3A%225RxbHbEHHNQ%22%7D%7D%7D"
const track = (service: string, uri: string) => ({ service, uri, title: "Mixed Emotions", artist: "Chase & Status, Clementine Douglas", album: "Mixed Emotions" })

describe("music links", () => {
  it("links straight to a track on the person's own service", () => {
    expect(musicLink("spotify", "title", track("spop", "spotify:track:3RBIo1t6gHatRC8zOeKGGP"))).toBe("https://open.spotify.com/track/3RBIo1t6gHatRC8zOeKGGP")
    expect(musicLink("tidal", "title", track("tidal", "tidal://song/77246844"))).toBe("https://tidal.com/browse/track/77246844")
    expect(musicLink("ytmusic", "title", track("ytmusic", yt))).toBe("https://music.youtube.com/watch?v=5RxbHbEHHNQ")
  })

  it("searches the person's service for a track from another one", () => {
    expect(musicLink("apple", "title", track("tidal", "tidal://song/1"))).toBe("https://music.apple.com/search?term=Mixed%20Emotions%20Chase%20%26%20Status")
    expect(musicLink("spotify", "title", track("tidal", "tidal://song/1"))).toBe("https://open.spotify.com/search/Mixed%20Emotions%20Chase%20%26%20Status/tracks")
  })

  it("searches for artists and albums, and copies without an app", () => {
    expect(musicLink("spotify", "artist", track("spop", "spotify:track:a"))).toBe("https://open.spotify.com/search/Chase%20%26%20Status/artists")
    expect(musicLink("soundcloud", "album", track("spop", "spotify:track:a"))).toBe("https://soundcloud.com/search/albums?q=Mixed%20Emotions%20Chase%20%26%20Status")
    expect(musicLink("", "title", track("spop", "spotify:track:a"))).toBeNull()
    expect(musicLink("tidal", "album", { ...track("tidal", "tidal://song/1"), album: "" })).toBeNull()
  })

  it("leads with the first artist", () => {
    expect(leadArtist("Fred again.., Skrillex feat. Flowdan")).toBe("Fred again..")
    expect(leadArtist("Chase & Status feat. Bou")).toBe("Chase & Status")
    expect(leadArtist("Massive Attack")).toBe("Massive Attack")
  })
})
