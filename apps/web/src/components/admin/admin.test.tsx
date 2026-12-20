import { screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { LiveSetting } from "@/components/admin/SettingField"
import { GeneralSection } from "@/components/admin/settings-sections"
import { withValue } from "@/hooks/use-admin-settings"
import { adminSections, optionLabel } from "@/lib/admin"
import type { SettingEntry } from "@/lib/api/settings"
import type { Identity } from "@/lib/api/types"
import { mockFetch } from "@/test/fetch"
import { renderWith } from "@/test/render"

afterEach(() => vi.unstubAllGlobals())

const who = (permissions: string[]): Identity => ({ id: "p1", name: "Ada", guest: false, fullName: "", avatar: "", email: "ada@example.test", role: "member", permissions })

const entry = (overrides: Partial<SettingEntry>): SettingEntry => ({
  key: "instance.name", kind: "string", scope: "public", label: "Name", source: "default", locked: false,
  restart: false, pendingRestart: false, secret: false, set: false, ...overrides,
})

describe("admin sections", () => {
  it("opens only the sections a permission allows", () => {
    expect(adminSections(who(["queue.request"]))).toEqual([])
    expect(adminSections(null)).toEqual([])
    expect(adminSections(who(["invitations.manage"])).map((s) => s.id)).toEqual(["invitations"])
    expect(adminSections(who(["data.manage"])).map((s) => s.id)).toEqual(["data"])
    expect(adminSections(who(["settings.read", "providers.manage"])).map((s) => s.id)).toEqual(["general", "sign-in", "services", "playback", "data"])
  })

  it("names setting options", () => {
    expect(optionLabel("auth.registration", "invitation")).toBe("By invitation")
    expect(optionLabel("services.tidal.account", "personal")).toBe("Personal")
    expect(optionLabel("unknown.key", "weekly")).toBe("Weekly")
  })

  it("writes a value or the default into a cached list", () => {
    const list = { revision: 1, settings: [entry({ value: "Office", default: "Fair Play", source: "stored" })] }
    expect(withValue(list, "instance.name", "Studio")?.settings[0]).toMatchObject({ value: "Studio", source: "stored" })
    expect(withValue(list, "instance.name", undefined)?.settings[0]).toMatchObject({ value: "Fair Play", source: "default" })
  })
})

describe("LiveSetting", () => {
  it("saves a switch at once", async () => {
    const save = vi.fn()
    renderWith(<LiveSetting entry={entry({ key: "features.vibes", kind: "bool", label: "Vibes", default: true })} save={save} />)
    await userEvent.click(screen.getByRole("switch", { name: "Vibes" }))
    expect(save).toHaveBeenCalledWith("features.vibes", false)
  })

  it("saves text on Enter, only when it changed", async () => {
    const save = vi.fn()
    renderWith(<LiveSetting entry={entry({ value: "Office" })} save={save} />)
    const field = screen.getByRole("textbox", { name: "Name" })
    await userEvent.click(field)
    await userEvent.keyboard("{Enter}")
    expect(save).not.toHaveBeenCalled()
    await userEvent.type(field, " Two{Enter}")
    expect(save).toHaveBeenCalledWith("instance.name", "Office Two")
  })

  it("turns a list into strings and never sends an empty secret", async () => {
    const save = vi.fn()
    const { unmount } = renderWith(<LiveSetting entry={entry({ key: "auth.allowedDomains", kind: "list", label: "Email domains", value: [] })} save={save} />)
    await userEvent.type(screen.getByRole("textbox", { name: "Email domains" }), "a.test, b.test{Enter}")
    expect(save).toHaveBeenCalledWith("auth.allowedDomains", ["a.test", "b.test"])
    unmount()
    save.mockClear()
    renderWith(<LiveSetting entry={entry({ key: "metadata.lastfm.apiKey", label: "Last.fm API key", secret: true, set: true })} save={save} />)
    const secret = screen.getByLabelText("Last.fm API key")
    expect(secret).toHaveValue("")
    await userEvent.click(secret)
    await userEvent.tab()
    expect(save).not.toHaveBeenCalled()
  })

  it("can't change a setting the environment locks", () => {
    renderWith(<LiveSetting entry={entry({ locked: true, source: "environment", value: "Office" })} save={vi.fn()} />)
    expect(screen.getByRole("textbox", { name: "Name" })).toBeDisabled()
    expect(screen.getByText("Set by environment")).toBeInTheDocument()
  })
})

describe("GeneralSection", () => {
  it("shows a change at once and puts the old value back when the server refuses", async () => {
    const settings = [entry({ key: "features.record", kind: "bool", label: "Track Record", default: true })]
    let release: () => void = () => undefined
    mockFetch({
      "GET /api/admin/settings": () => ({ body: { revision: 1, settings } }),
      "POST /api/admin/settings": () => new Promise((resolve) => { release = () => resolve({ status: 400, body: { error: "No." } }) }),
    })
    renderWith(<GeneralSection />, { identity: who(["settings.read", "settings.manage"]) })
    const toggle = await screen.findByRole("switch", { name: "Track Record" })
    expect(toggle).toBeChecked()
    await userEvent.click(toggle)
    expect(toggle).not.toBeChecked()
    release()
    await waitFor(() => expect(screen.getByRole("switch", { name: "Track Record" })).toBeChecked())
  })

  it("is read-only without settings.manage", async () => {
    mockFetch({ "GET /api/admin/settings": () => ({ body: { revision: 1, settings: [entry({ key: "features.record", kind: "bool", label: "Track Record", default: true })] } }) })
    renderWith(<GeneralSection />, { identity: who(["settings.read"]) })
    expect(await screen.findByRole("switch", { name: "Track Record" })).toHaveAttribute("aria-disabled", "true")
  })
})
