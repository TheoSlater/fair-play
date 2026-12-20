import { act, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { prompt } from "@/lib/prompt"
import { PromptHost } from "./prompt-host"

describe("prompt.confirm", () => {
  it("resolves true on confirm and false on cancel or Escape", async () => {
    render(<PromptHost />)
    let answer: Promise<boolean> = Promise.resolve(false)
    act(() => { answer = prompt.confirm({ title: "Go on?", confirm: "Go" }) })
    await userEvent.click(await screen.findByRole("button", { name: "Go" }))
    await expect(answer).resolves.toBe(true)

    act(() => { answer = prompt.confirm({ title: "Go on?" }) })
    await userEvent.click(await screen.findByRole("button", { name: "Cancel" }))
    await expect(answer).resolves.toBe(false)

    act(() => { answer = prompt.confirm({ title: "Go on?" }) })
    await screen.findByRole("alertdialog")
    await userEvent.keyboard("{Escape}")
    await expect(answer).resolves.toBe(false)
  })

  it("asks one at a time, in order", async () => {
    render(<PromptHost />)
    let first: Promise<boolean> = Promise.resolve(false)
    let second: Promise<boolean> = Promise.resolve(false)
    act(() => {
      first = prompt.confirm({ title: "First?", confirm: "Yes" })
      second = prompt.confirm({ title: "Second?", confirm: "Yes" })
    })
    expect(await screen.findByText("First?")).toBeInTheDocument()
    expect(screen.queryByText("Second?")).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: "Yes" }))
    await expect(first).resolves.toBe(true)
    expect(await screen.findByText("Second?")).toBeInTheDocument()
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }))
    await expect(second).resolves.toBe(false)
  })

  it("stays open through a failing action and resolves once it succeeds", async () => {
    render(<PromptHost />)
    const action = vi.fn().mockRejectedValueOnce(new Error("The office is offline.")).mockResolvedValueOnce(undefined)
    let answer: Promise<boolean> = Promise.resolve(false)
    act(() => { answer = prompt.confirm({ title: "Clear?", confirm: "Clear", destructive: true, action }) })
    await userEvent.click(await screen.findByRole("button", { name: "Clear" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("The office is offline.")
    expect(screen.getByRole("alertdialog")).toBeInTheDocument()
    await userEvent.click(screen.getByRole("button", { name: "Clear" }))
    await expect(answer).resolves.toBe(true)
    expect(action).toHaveBeenCalledTimes(2)
  })

  it("answers false with no host mounted, and when the host goes away", async () => {
    await expect(prompt.confirm({ title: "Anyone?" })).resolves.toBe(false)
    const { unmount } = render(<PromptHost />)
    let answer: Promise<boolean> = Promise.resolve(true)
    act(() => { answer = prompt.confirm({ title: "Still there?" }) })
    await screen.findByText("Still there?")
    unmount()
    await expect(answer).resolves.toBe(false)
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull())
  })
})
