import { describe, expect, it } from "vitest"
import { DEFAULT_INSTANCE, parseInstance, termsFor } from "./instance"

describe("instance settings", () => {
  it("reads the public settings and falls back to defaults", () => {
    expect(parseInstance(null)).toEqual(DEFAULT_INSTANCE)
    expect(parseInstance({ revision: 7, values: { "instance.name": "Studio Radio", "terms.room": "studio", "access.guests": false, "instance.locale": 5 } }))
      .toEqual({ ...DEFAULT_INSTANCE, revision: 7, name: "Studio Radio", room: "studio", guests: false })
    expect(parseInstance({ values: { "instance.name": "", "terms.room": "" } })).toMatchObject({ name: "Fair Play", room: "room" })
  })

  it("names likes and the mix after the room", () => {
    expect(termsFor("office")).toEqual({ room: "office", Room: "Office", likes: "Office Likes", mix: "Office Mix" })
    expect(termsFor("break room").mix).toBe("Break Room Mix")
    expect(termsFor("élan").Room).toBe("Élan")
  })
})
