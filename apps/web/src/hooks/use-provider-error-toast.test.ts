import { renderHook } from "@testing-library/react"
import { expect, it, vi } from "vitest"
import { parsePlayback } from "@/lib/api/parse"
import { useProviderErrorToast } from "./use-provider-error-toast"

const notify = vi.hoisted(() => ({
  error: vi.fn<(title: string, options: unknown) => void>(),
  dismiss: vi.fn(),
}))
vi.mock("sonner", () => ({ toast: notify }))

it("keeps one rich error toast through loading and clears it when the provider recovers", () => {
  const message = "Spotify is disconnected. Re-authorize the account in Volumio’s Spotify plugin settings."
  const providerIssue = { service: "spotify", message }
  const { rerender } = renderHook<void, unknown>((state) => useProviderErrorToast(parsePlayback(state).providerIssue), {
    initialProps: { providerIssue, mode: "starting" },
  })
  expect(notify.error.mock.calls[0]?.[0]).toBe("Spotify playback failed")
  expect(notify.error.mock.calls[0]?.[1]).toMatchObject({
    description: message, duration: Infinity, richColors: true, closeButton: true,
  })
  rerender({ providerIssue: { ...providerIssue }, mode: "off" })
  expect(notify.error).toHaveBeenCalledTimes(1)
  expect(notify.dismiss).not.toHaveBeenCalled()
  rerender({ mode: "playing" })
  expect(notify.dismiss).toHaveBeenCalledWith("playback-provider-error")
})
