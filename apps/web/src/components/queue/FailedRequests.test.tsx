import { fireEvent, screen } from "@testing-library/react"
import { beforeEach, describe, expect, it } from "vitest"
import { renderWith } from "@/test/render"
import { mockFetch, track, person } from "@/test/fetch"
import { FailedRequests } from "./FailedRequests"

const failed = [{ id: 1, person: "me", name: "Me", track: track(1), error: "TIDAL: Session does not have streaming privileges (HTTP 401)" }, { id: 2, person: "other", name: "Drew", track: track(2), error: "The provider rejected this recording." }]
describe("failed request notices", () => {
  beforeEach(() => localStorage.clear())
  it("keeps failures in a collapsed section with the actual explanation and retry ownership", () => {
    mockFetch({})
    renderWith(<FailedRequests failed={failed} />, { identity: person("me", "Me") })
    expect(screen.getByText("2 tracks couldn’t play").closest("details")).not.toHaveAttribute("open")
    fireEvent.click(screen.getByText("2 tracks couldn’t play"))
    expect(screen.getByText(/Session does not have streaming privileges/)).toBeVisible()
    expect(screen.getByRole("button", { name: "Retry Song 1" })).toBeVisible()
    expect(screen.queryByRole("button", { name: "Retry Song 2" })).not.toBeInTheDocument()
  })
  it("lets anyone dismiss another person's notice without modifying the shared queue", () => {
    const { calls } = mockFetch({})
    const { unmount } = renderWith(<FailedRequests failed={failed} />)
    fireEvent.click(screen.getByText("2 tracks couldn’t play"))
    fireEvent.click(screen.getByRole("button", { name: "Dismiss error for Song 2" }))
    expect(screen.queryByText("Song 2")).not.toBeInTheDocument()
    expect(calls.filter((c) => c.path !== "/api/me")).toHaveLength(0)
    unmount()
    renderWith(<FailedRequests failed={failed} />)
    expect(screen.queryByText("Song 2")).not.toBeInTheDocument()
  })
  it("can dismiss all notices", () => {
    mockFetch({})
    renderWith(<FailedRequests failed={failed} />)
    fireEvent.click(screen.getByText("2 tracks couldn’t play"))
    fireEvent.click(screen.getByRole("button", { name: "Dismiss all errors" }))
    expect(screen.queryByText(/couldn’t play/)).not.toBeInTheDocument()
  })
})
