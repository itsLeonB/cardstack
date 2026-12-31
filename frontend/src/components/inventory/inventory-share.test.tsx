import { afterEach, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { InventoryShare } from "@/components/inventory/inventory-share"

const SWITCH_NAME = "Anyone with the link can view"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it.each(["rejected", "lost response"])(
  "keeps private scope out of links and recovers a %s revocation",
  async (failure) => {
    let slug = ""
    let generation = 0
    let failRevocation = true
    const writes: { method: string; path: string; body: unknown }[] = []
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = new URL(String(input)).pathname
        const method = init?.method ?? "GET"
        if (path !== "/inventory/share")
          throw new Error(`Unexpected ${method} ${path}`)
        if (method !== "GET") writes.push({ method, path, body: init?.body })
        if (method === "POST") slug = `link-${++generation}`
        if (method === "DELETE") {
          if (failRevocation) {
            if (failure === "lost response") {
              slug = ""
              throw new TypeError("Failed to fetch")
            }
            return new Response(JSON.stringify({ detail: "Try again." }), {
              status: 503,
            })
          }
          slug = ""
          return new Response(null, { status: 204 })
        }
        return new Response(
          JSON.stringify({ data: { profileSlug: "ash", slug } }),
          { status: 200 }
        )
      })
    )
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={queryClient}>
        <InventoryShare
          search={{
            name: "Pika & friends",
            cardId: ["private-card"],
          }}
        />
      </QueryClientProvider>
    )
    await vi.waitFor(() =>
      expect(screen.getByRole("button", { name: "Share" })).toHaveProperty(
        "disabled",
        false
      )
    )
    fireEvent.click(screen.getByRole("button", { name: "Share" }))
    expect(
      await screen.findByText(
        /Totals include private Collections and Trade Inbox/
      )
    ).toBeTruthy()
    const toggle = screen.getByRole("switch", { name: SWITCH_NAME })
    expect(toggle.getAttribute("aria-checked")).toBe("false")
    expect(screen.queryByRole("textbox")).toBeNull()
    expect(writes).toEqual([])

    fireEvent.click(toggle)
    const link = await screen.findByRole("textbox", { name: "Share link" })
    expect(link).toHaveProperty(
      "value",
      `${window.location.origin}/s/ash/inventory/link-1?name=Pika+%26+friends`
    )
    fireEvent.click(toggle)
    fireEvent.click(screen.getByRole("button", { name: "Stop sharing" }))
    const alert = await screen.findByRole("alert")
    expect(alert.textContent).toBe(
      failure === "rejected"
        ? "Try again."
        : "Could not reach the server. Please try again."
    )
    expect(screen.getAllByRole("alert")).toHaveLength(1)
    expect(toggle.getAttribute("aria-checked")).toBe("true")
    expect(toggle.getAttribute("aria-describedby")).toBe(alert.id)

    failRevocation = false
    fireEvent.click(screen.getByRole("button", { name: "Stop sharing" }))
    await vi.waitFor(() =>
      expect(toggle.getAttribute("aria-checked")).toBe("false")
    )
    expect(screen.queryByRole("textbox")).toBeNull()
    expect(screen.queryByRole("alert")).toBeNull()
    fireEvent.click(toggle)
    expect(
      await screen.findByRole("textbox", { name: "Share link" })
    ).toHaveProperty(
      "value",
      `${window.location.origin}/s/ash/inventory/link-2?name=Pika+%26+friends`
    )
    expect(writes).toEqual([
      { method: "POST", path: "/inventory/share", body: undefined },
      { method: "DELETE", path: "/inventory/share", body: undefined },
      { method: "DELETE", path: "/inventory/share", body: undefined },
      { method: "POST", path: "/inventory/share", body: undefined },
    ])
  }
)
