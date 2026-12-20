import { act, render, waitFor } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { LIVE_INSTANCE_KEY } from "@/hooks/use-live-state"
import { appAssetSignature } from "@/lib/app-assets"
import { AppUpdate } from "./AppUpdate"

const notify = vi.hoisted(() => Object.assign(vi.fn<(message: string, options: unknown) => void>(), { dismiss: vi.fn() }))
vi.mock("sonner", () => ({ toast: notify }))

function shell(script: string, style: string) {
  return `<head><script type="module" src="/assets/${script}.js"></script>
    <link rel="stylesheet" href="/assets/${style}.css"></head><body><div id="root"></div></body>`
}

const current = shell("current", "current")
const loadedAssets = appAssetSignature(new DOMParser().parseFromString(current, "text/html"))

function mount(instance: string | null) {
  const client = new QueryClient()
  client.setQueryData(LIVE_INSTANCE_KEY, instance)
  render(<QueryClientProvider client={client}><AppUpdate loadedAssets={loadedAssets} /></QueryClientProvider>)
  return (next: string | null) => act(() => { client.setQueryData(LIVE_INSTANCE_KEY, next) })
}

describe("app updates", () => {
  const fetchShell = vi.fn()

  beforeEach(() => {
    notify.mockClear()
    notify.dismiss.mockClear()
    fetchShell.mockReset()
    vi.stubGlobal("fetch", fetchShell)
    vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  })
  afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers() })

  it("notifies once when the deployed styles change and clears the toast on rollback", async () => {
    fetchShell.mockResolvedValueOnce(new Response(current))
    const instance = mount("pi-a")
    await act(() => Promise.resolve())
    expect(notify).not.toHaveBeenCalled()

    fetchShell.mockImplementation(() => Promise.resolve(new Response(shell("current", "updated"))))
    instance("pi-b")
    await waitFor(() => expect(notify).toHaveBeenCalledTimes(1))
    expect(notify.mock.calls[0]?.[0]).toBe("Fair Play update available")
    expect(notify.mock.calls[0]?.[1]).toMatchObject({
      duration: Infinity,
      dismissible: false,
      action: { label: "Update" },
    })

    await act(() => { window.dispatchEvent(new Event("online")); return Promise.resolve() })
    expect(fetchShell).toHaveBeenCalledTimes(2)
    expect(notify).toHaveBeenCalledTimes(1)

    fetchShell.mockImplementation(() => Promise.resolve(new Response(current)))
    instance("pi-c")
    await waitFor(() => expect(notify.dismiss).toHaveBeenCalledWith("app-update"))
  })

  it("ignores a failing deploy response and checks again when connectivity returns", async () => {
    fetchShell.mockResolvedValueOnce(new Response("Unavailable", { status: 503 }))
    mount(null)
    await act(() => Promise.resolve())
    expect(notify).not.toHaveBeenCalled()

    fetchShell.mockResolvedValueOnce(new Response(shell("updated", "current")))
    window.dispatchEvent(new Event("online"))
    await waitFor(() => expect(notify).toHaveBeenCalledTimes(1))
  })

  it("checks periodically only while the live stream is unavailable", async () => {
    vi.useFakeTimers()
    fetchShell.mockImplementation(() => Promise.resolve(new Response(current)))
    const instance = mount("pi-a")
    await act(() => vi.advanceTimersByTimeAsync(10 * 60_000))
    expect(fetchShell).toHaveBeenCalledTimes(1)

    instance(null)
    await act(() => vi.advanceTimersByTimeAsync(5 * 60_000))
    expect(fetchShell).toHaveBeenCalledTimes(3)
  })
})
