import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { IDBFactory, IDBKeyRange } from "fake-indexeddb"
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRouteWithContext,
  createRoute,
  createRouter,
} from "@tanstack/react-router"
import { NotFound } from "@/components/layout/not-found"
import { catalogCard, fakeBinder, stubBinderApi } from "@/test-binder-api"
import type { FakeBinder } from "@/test-binder-api"
import { Route as CollectionRoute } from "./index"

// The Page's pending-review banner reads the signed-in user.
// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@/lib/session", () => ({
  useSession: () => ({
    user: { id: "user-1", name: null, email: null },
    isAuthenticated: true,
    isLoading: false,
  }),
}))

beforeEach(() => {
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

// The real Collection page in a memory router, over the faked binder API.
async function renderCollectionPage(binder: FakeBinder) {
  stubBinderApi(binder)
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRouteWithContext<{ queryClient: QueryClient }>()({
    component: Outlet,
    notFoundComponent: NotFound,
  })
  const collection = createRoute({
    getParentRoute: () => root,
    path: "/collections/$collectionId/",
    ...pick(CollectionRoute.options),
  })
  const router = createRouter({
    routeTree: root.addChildren([collection]),
    history: createMemoryHistory({
      initialEntries: ["/collections/col-1/"],
    }),
    context: { queryClient },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  // The page's title shows once its Collection has loaded.
  await screen.findByRole("heading", { name: "Binder", level: 1 })
  return router
}

function pick(options: {
  loader?: unknown
  component?: unknown
  validateSearch?: unknown
}): any {
  const { loader, component, validateSearch } = options
  return { loader, component, validateSearch }
}

const pikachu = catalogCard("pikachu", "Pikachu", "025")

describe("Collection page", () => {
  it("lists each binder Card's Slot positions, one per copy", async () => {
    await renderCollectionPage(
      fakeBinder({
        rows: 2,
        columns: 3,
        entries: [
          {
            card: pikachu,
            quantity: 2,
            positions: [
              { page: 4, row: 2, column: 3 },
              { page: 1, row: 1, column: 1 },
            ],
          },
        ],
      })
    )

    expect(
      await screen.findByRole("button", { name: "Page 4 · row 2 · col 3" })
    ).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Page 1 · row 1 · col 1" })
    ).toBeTruthy()
  })

  it("opens the binder on the tapped position's Page with that Slot highlighted", async () => {
    Element.prototype.scrollIntoView = vi.fn()
    await renderCollectionPage(
      fakeBinder({
        rows: 2,
        columns: 3,
        filled: { 4: { "2,3": { state: "card", card: pikachu } } },
        entries: [
          {
            card: pikachu,
            quantity: 1,
            positions: [{ page: 4, row: 2, column: 3 }],
          },
        ],
      })
    )

    fireEvent.click(
      await screen.findByRole("button", { name: "Page 4 · row 2 · col 3" })
    )

    expect(await screen.findByText("Page 4 of 20")).toBeTruthy()
    const tile = screen.getByRole("button", {
      name: "Row 2, column 3: Pikachu, Base Set",
    })
    expect(tile.getAttribute("aria-pressed")).toBe("true")
    expect(document.activeElement).toBe(tile)
    expect(screen.queryByRole("region", { name: "Slot actions" })).toBeNull()
  })

  it("jumps back to a position tapped again after the user turned pages", async () => {
    Element.prototype.scrollIntoView = vi.fn()
    await renderCollectionPage(
      fakeBinder({
        rows: 2,
        columns: 3,
        filled: { 4: { "2,3": { state: "card", card: pikachu } } },
        entries: [
          {
            card: pikachu,
            quantity: 1,
            positions: [{ page: 4, row: 2, column: 3 }],
          },
        ],
      })
    )
    fireEvent.click(
      await screen.findByRole("button", { name: "Page 4 · row 2 · col 3" })
    )
    expect(await screen.findByText("Page 4 of 20")).toBeTruthy()
    fireEvent.change(screen.getByRole("spinbutton", { name: "Page number" }), {
      target: { value: "1" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Go to page" }))
    expect(await screen.findByText("Page 1 of 20")).toBeTruthy()

    fireEvent.click(
      screen.getByRole("button", { name: "Page 4 · row 2 · col 3" })
    )

    expect(await screen.findByText("Page 4 of 20")).toBeTruthy()
  })

  it("moves a Card's position text when a Leaf is added before it", async () => {
    await renderCollectionPage(
      fakeBinder({
        rows: 2,
        columns: 2,
        cardCount: 1,
        filled: { 1: { "1,1": { state: "card", card: pikachu } } },
        entries: [
          {
            card: pikachu,
            quantity: 1,
            positions: [{ page: 1, row: 1, column: 1 }],
          },
        ],
      })
    )
    await screen.findByRole("button", { name: "Page 1 · row 1 · col 1" })

    const leafAction = await screen.findByRole("button", {
      name: "Add Leaf before",
    })
    await waitFor(() => expect(leafAction.hasAttribute("disabled")).toBe(false))
    fireEvent.click(leafAction)

    expect(
      await screen.findByRole("button", { name: "Page 3 · row 1 · col 1" })
    ).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Page 1 · row 1 · col 1" })
    ).toBeNull()
  })

  it("moves a Card's position text when an empty Leaf before it is removed", async () => {
    await renderCollectionPage(
      fakeBinder({
        rows: 2,
        columns: 2,
        leafCount: 2,
        cardCount: 1,
        filled: { 3: { "1,1": { state: "card", card: pikachu } } },
        entries: [
          {
            card: pikachu,
            quantity: 1,
            positions: [{ page: 3, row: 1, column: 1 }],
          },
        ],
      })
    )
    await screen.findByRole("button", { name: "Page 3 · row 1 · col 1" })

    const leafAction = await screen.findByRole("button", {
      name: "Remove Leaf",
    })
    await waitFor(() => expect(leafAction.hasAttribute("disabled")).toBe(false))
    fireEvent.click(leafAction)

    expect(
      await screen.findByRole("button", { name: "Page 1 · row 1 · col 1" })
    ).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Page 3 · row 1 · col 1" })
    ).toBeNull()
  })

  it("drops a pending move when the Collection changes", async () => {
    const router = await renderCollectionPage(
      fakeBinder({
        rows: 2,
        columns: 2,
        cardCount: 1,
        filled: { 1: { "1,1": { state: "card", card: pikachu } } },
      })
    )
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Row 1, column 1: Pikachu, Base Set",
      })
    )
    fireEvent.click(screen.getByRole("button", { name: "Move" }))
    expect(screen.getByRole("status", { name: "Move a card" })).toBeTruthy()

    await act(async () => {
      router.history.push("/collections/col-2/")
    })

    await waitFor(() =>
      expect(screen.queryByRole("status", { name: "Move a card" })).toBeNull()
    )
  })

  it("resets binder setup when switching between empty Collections", async () => {
    const binder = fakeBinder({ exists: false, cardCount: 0 })
    const router = await renderCollectionPage(binder)

    fireEvent.click(screen.getByRole("button", { name: "Make this a binder" }))
    fireEvent.change(
      screen.getByRole("spinbutton", { name: "Rows per Page" }),
      {
        target: { value: "2" },
      }
    )
    expect(
      screen.getByRole("spinbutton", { name: "Rows per Page" })
    ).toHaveProperty("value", "2")

    await act(async () => router.history.push("/collections/col-2/"))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    await act(async () => router.history.push("/collections/col-1/"))
    fireEvent.click(
      await screen.findByRole("button", { name: "Make this a binder" })
    )

    expect(
      screen.getByRole("spinbutton", { name: "Rows per Page" })
    ).toHaveProperty("value", "3")
    expect(
      screen.getByRole("spinbutton", { name: "Columns per Page" })
    ).toHaveProperty("value", "3")
    expect(screen.getByRole("spinbutton", { name: "Leaves" })).toHaveProperty(
      "value",
      "10"
    )
    expect(
      binder.requests.filter((request) => request.method === "POST")
    ).toHaveLength(0)
  })

  it("offers the Layout form on a plain Collection with no Cards", async () => {
    const binder = fakeBinder({ exists: false, cardCount: 0 })
    await renderCollectionPage(binder)

    const trigger = screen.getByRole("button", { name: "Make this a binder" })
    expect(trigger).toBeTruthy()
    expect(
      screen.queryByRole("heading", { name: "Make this a binder" })
    ).toBeNull()
    expect(
      binder.requests.filter((request) => request.method === "POST")
    ).toHaveLength(0)

    trigger.focus()
    fireEvent.click(trigger)
    expect(
      await screen.findByRole("dialog", { name: "Make this a binder" })
    ).toBeTruthy()
    fireEvent.keyDown(document, { key: "Escape" })
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(document.activeElement).toBe(trigger)

    fireEvent.click(trigger)
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(
      binder.requests.filter((request) => request.method === "POST")
    ).toHaveLength(0)
  })

  it("does not offer the Layout form on a plain Collection that holds Cards, and keeps its links", async () => {
    await renderCollectionPage(fakeBinder({ exists: false, cardCount: 3 }))

    expect(
      screen.queryByRole("button", { name: "Make this a binder" })
    ).toBeNull()
    expect(screen.getByRole("link", { name: "Scan cards" })).toBeTruthy()
    expect(screen.getByRole("link", { name: "Add Cards" })).toBeTruthy()
  })

  it("shows the binder view and the Scan link, but hides the Add link, on a binder", async () => {
    await renderCollectionPage(fakeBinder())

    expect(await screen.findByText("Page 1 of 20")).toBeTruthy()
    expect(screen.getByRole("link", { name: "Scan cards" })).toBeTruthy()
    expect(screen.queryByRole("link", { name: "Add Cards" })).toBeNull()
    expect(
      screen.queryByRole("button", { name: "Make this a binder" })
    ).toBeNull()
  })

  it("lists a binder's Cards without quantity controls", async () => {
    const entries = [
      {
        quantity: 2,
        card: catalogCard("pikachu", "Pikachu", "025"),
        positions: [{ page: 1, row: 1, column: 1 }],
      },
    ]
    await renderCollectionPage(fakeBinder({ entries }))

    expect(await screen.findByText("Pikachu")).toBeTruthy()
    expect(screen.queryByLabelText("Quantity of Pikachu")).toBeNull()
  })

  it("keeps quantity controls on a plain Collection's list", async () => {
    const entries = [
      { quantity: 2, card: catalogCard("pikachu", "Pikachu", "025") },
    ]
    await renderCollectionPage(
      fakeBinder({ exists: false, cardCount: 2, entries })
    )

    expect(await screen.findByLabelText("Quantity of Pikachu")).toBeTruthy()
    expect(screen.queryByRole("button", { name: /^Page \d+ · row/ })).toBeNull()
  })

  it("keeps setup open and shows a network error when creation fails", async () => {
    await renderCollectionPage(fakeBinder({ exists: false, cardCount: 0 }))
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        throw new TypeError("Failed to fetch")
      })
    )

    fireEvent.click(screen.getByRole("button", { name: "Make this a binder" }))
    fireEvent.click(screen.getByRole("button", { name: "Create binder" }))

    expect(await screen.findByRole("alert")).toBeTruthy()
    expect(
      screen.getByRole("dialog", { name: "Make this a binder" })
    ).toBeTruthy()
  })

  it("shows the binder view once a binder is created from the plain page", async () => {
    const binder = fakeBinder({ exists: false, cardCount: 0 })
    await renderCollectionPage(binder)

    fireEvent.click(screen.getByRole("button", { name: "Make this a binder" }))
    fireEvent.click(screen.getByRole("button", { name: "Create binder" }))

    expect(await screen.findByText("Page 1 of 20")).toBeTruthy()
    expect(screen.queryByRole("dialog")).toBeNull()
    expect(
      screen.queryByRole("button", { name: "Make this a binder" })
    ).toBeNull()
  })
})
