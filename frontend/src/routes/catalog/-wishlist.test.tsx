import { afterEach, describe, expect, it, vi } from "vitest"
import { act, cleanup, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { setTokenGetter } from "@/lib/http"
import { getListWishlistQueryKey } from "@/generated/endpoints/wishlist/wishlist"
import { visitCatalog, wishlistLookups } from "@/test-catalog"

// "Add to Wishlist" from the catalog (ticket 8): the action on a search result
// and on the Card's page, its wanted quantity, replacing an existing one, and
// the Guest's sign-in prompt. The API stub answers the wanted-quantity lookups
// and records every write, so a test sees one PUT per action and no second item.
// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@clerk/react", () =>
  import("@/test-clerk").then((m) => m.clerkModule())
)
// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  cleanup()
  setTokenGetter(null)
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

// The action appears once the wanted-quantity lookup answers, which the grid's
// 60 cards queue behind, so these waits are longer than the default second.
const LOOKUP_TIMEOUT = 15000

describe("Add to Wishlist from the catalog", () => {
  it("adds a Card from a search result with the wanted quantity and shows its state", async () => {
    const { requests, writes } = await visitCatalog(
      "/catalog/search?name=Card",
      {
        signedIn: true,
      }
    )

    await userEvent.click(
      (
        await screen.findAllByRole(
          "button",
          { name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/ },
          { timeout: LOOKUP_TIMEOUT }
        )
      )[0]
    )
    await userEvent.click(
      screen.getByRole("button", { name: "Increase wanted quantity of Card 1" })
    )
    expect(writes).toEqual([])
    screen.getByRole("heading", { name: "Wishlist for Card 1", level: 2 })
    await userEvent.click(screen.getByRole("button", { name: "Save" }))

    await screen.findByText("Want 2 of Card 1.")
    expect(writes).toEqual([
      { method: "PUT", path: "/wishlist/items/card-1", body: { quantity: 2 } },
    ])
    // The control shows the saved quantity, and the Wishlist's data was refreshed.
    await screen.findByText("Wanted ×2")
    screen.getByRole("button", {
      name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/,
    })
    expect(wishlistLookups(requests)).toHaveLength(2)
  })

  it("replaces the wanted quantity and accepts later refreshed totals", async () => {
    const wishlist = new Map([["card-1", 3]])
    const { router, writes } = await visitCatalog("/catalog/search?name=Card", {
      signedIn: true,
      wishlist,
    })

    await userEvent.click(
      (
        await screen.findAllByRole(
          "button",
          { name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/ },
          { timeout: LOOKUP_TIMEOUT }
        )
      )[0]
    )
    expect(screen.getByText("Wanted quantity: 3")).toBeTruthy()
    const increase = screen.getByRole("button", {
      name: "Increase wanted quantity of Card 1",
    })
    await userEvent.click(increase)
    await userEvent.click(increase)
    expect(writes).toEqual([])
    await userEvent.click(screen.getByRole("button", { name: "Save" }))

    await screen.findByText("Want 5 of Card 1.")
    // One write for one item: the API replaces the wanted quantity.
    expect(writes).toEqual([
      { method: "PUT", path: "/wishlist/items/card-1", body: { quantity: 5 } },
    ])
    expect(await screen.findAllByText("Wanted ×5")).toHaveLength(1)

    const refreshWanted = () =>
      router.options.context.queryClient.refetchQueries({
        queryKey: getListWishlistQueryKey(),
      })
    await act(refreshWanted)
    wishlist.set("card-1", 3)
    await act(refreshWanted)

    expect(await screen.findByText("Wanted ×3")).toBeTruthy()
    await userEvent.click(
      screen.getByRole("button", {
        name: "Edit Wishlist quantity for Card 1, wanted 3",
      })
    )
    expect(screen.getByText("Wanted quantity: 3")).toBeTruthy()
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(writes).toHaveLength(1)
  })

  it("opens with the saved quantity while its refresh is delayed", async () => {
    const wishlist = new Map([["card-1", 3]])
    const { writes } = await visitCatalog("/catalog/search?name=Card", {
      signedIn: true,
      wishlist,
    })
    const fetchMock = vi.mocked(fetch)
    const originalFetch = fetchMock.getMockImplementation()
    if (!originalFetch) throw new Error("Expected the catalog API stub")

    let releaseRefresh!: () => void
    let markRefreshStarted!: () => void
    const refreshGate = new Promise<void>((resolve) => {
      releaseRefresh = resolve
    })
    const refreshStarted = new Promise<void>((resolve) => {
      markRefreshStarted = resolve
    })
    let delayRefresh = false
    fetchMock.mockImplementation(async (input, init) => {
      const response = await originalFetch(input, init)
      const url = new URL(String(input))
      if (init?.method === "PUT") delayRefresh = true
      if (url.pathname === "/wishlist" && delayRefresh) {
        delayRefresh = false
        markRefreshStarted()
        await refreshGate
      }
      return response
    })

    const opener = (
      await screen.findAllByRole(
        "button",
        { name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/ },
        { timeout: LOOKUP_TIMEOUT }
      )
    )[0]
    await userEvent.click(opener)
    await userEvent.click(
      screen.getByRole("button", { name: "Increase wanted quantity of Card 1" })
    )
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    await refreshStarted

    await userEvent.click(opener)
    expect(screen.getByText("Wanted quantity: 4")).toBeTruthy()
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(writes).toEqual([
      { method: "PUT", path: "/wishlist/items/card-1", body: { quantity: 4 } },
    ])

    releaseRefresh()
    await screen.findByText("Wanted ×4")
    expect(writes).toHaveLength(1)
  })

  it("expires the saved total when the delayed refresh returns the original quantity", async () => {
    const wishlist = new Map([["card-1", 3]])
    const { writes } = await visitCatalog("/catalog/search?name=Card", {
      signedIn: true,
      wishlist,
    })
    const fetchMock = vi.mocked(fetch)
    const originalFetch = fetchMock.getMockImplementation()
    if (!originalFetch) throw new Error("Expected the catalog API stub")

    let releaseRefresh!: () => void
    let markRefreshStarted!: () => void
    const refreshGate = new Promise<void>((resolve) => {
      releaseRefresh = resolve
    })
    const refreshStarted = new Promise<void>((resolve) => {
      markRefreshStarted = resolve
    })
    let delayRefresh = false
    fetchMock.mockImplementation(async (input, init) => {
      const url = new URL(String(input))
      if (init?.method === "PUT") delayRefresh = true
      if (url.pathname === "/wishlist" && delayRefresh) {
        delayRefresh = false
        markRefreshStarted()
        await refreshGate
        return new Response(
          JSON.stringify({
            data: [{ card: { id: "card-1" }, wantedQuantity: 3 }],
            meta: { total: 1, page: 1, limit: 1 },
          }),
          { status: 200, headers: { "content-type": "application/json" } }
        )
      }
      return originalFetch(input, init)
    })

    const opener = (
      await screen.findAllByRole(
        "button",
        { name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/ },
        { timeout: LOOKUP_TIMEOUT }
      )
    )[0]
    await userEvent.click(opener)
    await userEvent.click(
      screen.getByRole("button", { name: "Increase wanted quantity of Card 1" })
    )
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    await refreshStarted

    await userEvent.click(opener)
    expect(screen.getByText("Wanted quantity: 4")).toBeTruthy()
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(writes).toHaveLength(1)

    wishlist.set("card-1", 3)
    releaseRefresh()
    await screen.findByText("Wanted ×3")

    await userEvent.click(opener)
    expect(screen.getByText("Wanted quantity: 3")).toBeTruthy()
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(writes).toHaveLength(1)
  })

  it("keeps each Card's saved total separate with equal wanted totals", async () => {
    const wishlist = new Map([
      ["card-1", 4],
      ["card-2", 4],
    ])
    // The Card's page is the real caller that keeps one editor mounted and
    // swaps the Card under it, so it is the only place this can regress.
    const { router } = await visitCatalog("/catalog/cards/card-1", {
      signedIn: true,
      wishlist,
    })
    const opener = () =>
      screen.findByRole("button", {
        name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/,
      })

    await userEvent.click(await opener())
    await userEvent.click(
      screen.getByRole("button", { name: "Increase wanted quantity of Card 1" })
    )
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    await screen.findByText("Want 5 of Card 1.")

    await router.navigate({
      to: "/catalog/cards/$cardId",
      params: { cardId: "card-2" },
    })

    // Card 2 wants the same total as Card 1 started with: its own saved value.
    await userEvent.click(
      await screen.findByRole("button", {
        name: /^Edit Wishlist quantity for Card 2(?:, wanted \d+)?$/,
      })
    )
    expect(screen.getByText("Wanted quantity: 4")).toBeTruthy()
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }))
  })

  it("discards an unsaved quantity when the popup is dismissed", async () => {
    const { writes } = await visitCatalog("/catalog/search?name=Card", {
      signedIn: true,
    })
    const opener = (
      await screen.findAllByRole(
        "button",
        { name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/ },
        { timeout: LOOKUP_TIMEOUT }
      )
    )[0]
    await userEvent.click(opener)
    await userEvent.click(
      screen.getByRole("button", { name: "Increase wanted quantity of Card 1" })
    )
    await userEvent.keyboard("{Escape}")

    expect(document.activeElement).toBe(opener)
    expect(writes).toEqual([])
    expect(screen.queryByText("Wanted quantity: 2")).toBeNull()
    await userEvent.click(opener)
    expect(screen.getByText("Wanted quantity: 1")).toBeTruthy()
  })

  it("keeps the popup open after a failed save so the user can retry", async () => {
    const { writes } = await visitCatalog("/catalog/search?name=Card", {
      signedIn: true,
    })
    const opener = (
      await screen.findAllByRole(
        "button",
        { name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/ },
        { timeout: LOOKUP_TIMEOUT }
      )
    )[0]
    const fetchMock = vi.mocked(fetch)
    fetchMock.mockImplementationOnce(async (input) => {
      if (new URL(String(input)).pathname.startsWith("/wishlist/items/")) {
        return new Response(JSON.stringify({ detail: "Save failed." }), {
          status: 500,
          headers: { "content-type": "application/json" },
        })
      }
      return new Response(null, { status: 500 })
    })
    await userEvent.click(opener)
    await userEvent.click(screen.getByRole("button", { name: "Save" }))

    expect((await screen.findByRole("alert")).textContent).toContain(
      "Save failed."
    )
    expect(screen.getByText("Wishlist for Card 1")).toBeTruthy()
    expect(writes).toEqual([])
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    expect(await screen.findByText("Want 1 of Card 1.")).toBeTruthy()
    expect(writes).toEqual([
      { method: "PUT", path: "/wishlist/items/card-1", body: { quantity: 1 } },
    ])
  })

  it("sends a Guest to sign in instead of offering the action", async () => {
    await visitCatalog("/catalog/search?name=Card", { signedIn: false })

    await screen.findByText("24 of 100 cards loaded")
    const prompt = screen.getByRole("link", {
      name: "Sign in to add Cards to your Wishlist",
    })
    expect(prompt.getAttribute("href")).toMatch(/^\/auth\/login\?redirect=/)
    expect(screen.queryByRole("button", { name: /Wishlist/ })).toBeNull()
  })

  it("validates a wanted quantity on blur and submits its corrected value", async () => {
    const { writes } = await visitCatalog("/catalog/cards/card-1", {
      signedIn: true,
    })
    await userEvent.click(
      await screen.findByRole("button", {
        name: /^Edit Wishlist quantity for Card 1/,
      })
    )
    const input = screen.getByRole("spinbutton", { name: "Wanted quantity" })
    await userEvent.clear(input)
    expect(input.getAttribute("aria-invalid")).toBe("false")
    await userEvent.tab()
    expect(await screen.findByText(/Enter a whole quantity/)).toBeTruthy()
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    expect(writes).toEqual([])
    await userEvent.type(input, "4")
    expect(screen.queryByText(/Enter a whole quantity/)).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: "Save" }))
    await screen.findByText("Want 4 of Card 1.")
    expect(writes).toEqual([
      { method: "PUT", path: "/wishlist/items/card-1", body: { quantity: 4 } },
    ])
  })

  it("adds a Card from its catalog page", async () => {
    const { writes } = await visitCatalog("/catalog/cards/card-1", {
      signedIn: true,
    })

    await userEvent.click(
      await screen.findByRole("button", {
        name: /^Edit Wishlist quantity for Card 1(?:, wanted \d+)?$/,
      })
    )
    screen.getByRole("heading", { name: "Wishlist for Card 1", level: 2 })
    expect(screen.getByText("Wanted quantity: 1")).toBeTruthy()
    await userEvent.click(screen.getByRole("button", { name: "Save" }))

    await screen.findByText("Want 1 of Card 1.")
    expect(writes).toEqual([
      { method: "PUT", path: "/wishlist/items/card-1", body: { quantity: 1 } },
    ])
  })

  it("prompts a Guest on the Card's page to sign in", async () => {
    const { router } = await visitCatalog("/catalog/cards/card-1", {
      signedIn: false,
    })

    const back = router.state.location.href
    const prompts = await screen.findAllByRole("link", { name: "Sign in" })
    expect(prompts).toHaveLength(2)
    for (const prompt of prompts) {
      expect(prompt.getAttribute("href")).toBe(
        `/auth/login?redirect=${encodeURIComponent(back)}`
      )
    }
    expect(screen.queryByRole("button", { name: /Wishlist/ })).toBeNull()
  })
})
