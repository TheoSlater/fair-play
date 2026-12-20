import { screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { authPage } from "@/components/auth/AuthPages"
import { SESSION_KEY } from "@/lib/api/identity"
import { leaveFor } from "@/lib/navigate"
import { mockFetch, person } from "@/test/fetch"
import { renderWith } from "@/test/render"

vi.mock("@/lib/navigate", () => ({ leaveFor: vi.fn() }))

const methods = {
  guest: false, password: false, google: false, googleConfigured: false,
  registration: "invitation", emailDelivery: false, passwordReset: false, verification: false,
}

const page = (path: string) => {
  const node = authPage(path)
  if (!node) throw new Error("no page for " + path)
  return node
}

beforeEach(() => {
  localStorage.clear()
  vi.mocked(leaveFor).mockClear()
})

describe("auth pages", () => {
  it("only claims its own paths", () => {
    expect(authPage("/")).toBeNull()
    expect(authPage("/invite/")).toBeNull()
    expect(authPage("/invite/abc")).not.toBeNull()
    expect(authPage("/setup")).not.toBeNull()
  })

  it("explains an invitation that can no longer be used", async () => {
    mockFetch({ "GET /api/invitations/gone": () => ({ body: { state: "revoked" } }) })
    renderWith(page("/invite/gone"))
    expect(await screen.findByText("This invitation was withdrawn.")).toBeInTheDocument()
  })

  it("joins with a name through an invitation, then goes to the player", async () => {
    const { calls } = mockFetch({
      "GET /api/invitations/tok": () => ({ body: { state: "valid", role: "member", instance: "Studio", methods } }),
      "POST /api/join": ({ body }) => ({ body: { ...person("p1", String(body?.name)), token: "session-1" } }),
    })
    renderWith(page("/invite/tok"))
    await userEvent.type(await screen.findByLabelText("Name"), "Robin")
    await userEvent.click(screen.getByRole("button", { name: "Join with a name" }))
    await waitFor(() => expect(leaveFor).toHaveBeenCalledWith("/"))
    expect(calls.find((c) => c.path === "/api/join")?.body).toEqual({ name: "Robin", invitation: "tok" })
    expect(localStorage.getItem(SESSION_KEY)).toBe("session-1")
  })

  it("sets a new password from a reset link", async () => {
    const { calls } = mockFetch({ "POST /api/collections/people/confirm-password-reset": () => ({ body: {} }) })
    renderWith(page("/reset-password/reset-token"))
    await userEvent.type(screen.getByLabelText("Password"), "correct horse battery")
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    expect(await screen.findByText("Password changed")).toBeInTheDocument()
    expect(calls.find((c) => c.path.endsWith("/confirm-password-reset"))?.body).toEqual({ token: "reset-token", password: "correct horse battery", passwordConfirm: "correct horse battery" })
  })

  it("claims a fresh instance with the setup code and an account", async () => {
    let admin = false
    const { calls } = mockFetch({
      "GET /api/setup": () => ({ body: { complete: false, admin, claimable: !admin, steps: [{ id: "admin", title: "Administrator", required: true, done: admin }] } }),
      "POST /api/setup/claim": ({ body }) => {
        admin = true
        return { body: { ...person("a1", String(body?.name)), role: "admin", token: "session-a" } }
      },
    })
    renderWith(page("/setup"))
    await userEvent.type(await screen.findByLabelText("Setup code"), "ABCD-1234")
    await userEvent.type(screen.getByLabelText("Name"), "Alex")
    await userEvent.type(screen.getByLabelText("Email"), "alex@example.com")
    await userEvent.type(screen.getByLabelText("Password"), "a long password")
    await userEvent.click(screen.getByRole("button", { name: "Continue" }))
    expect(await screen.findByRole("button", { name: "Finish setup" })).toBeEnabled()
    expect(calls.find((c) => c.path === "/api/setup/claim")?.body).toEqual({
      code: "ABCD-1234", name: "Alex", email: "alex@example.com", password: "a long password",
    })
  })
})
