import { afterEach, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from "@tanstack/react-router"
import { clerkAuth } from "@/lib/clerk-auth"
import { catalogCard } from "@/test-binder-api"
import { stubGridLayout } from "@/test-grid-layout"
import { Route } from "./$collectionId"
import {
  getListCollectionEntriesInfiniteQueryKey,
  getListMasterInventoryInfiniteQueryKey,
} from "@/generated/endpoints/inventory/inventory"

// oxlint-disable-next-line anti-slop/no-module-mocking -- Clerk is an external boundary.
vi.mock("@clerk/react", () => ({ useAuth: () => ({ sessionId: "session-1" }) }))

afterEach(() => {
  cleanup()
  clerkAuth.publish(null)
  vi.unstubAllGlobals()
})

type FilingResponse =
  | { detail: string }
  | { data: unknown; meta?: { total: number; page: number; limit: number } }

async function renderInbox(
  destinations: object[] | Promise<object[]> = [],
  refetchStatus = 200
) {
  stubGridLayout()
  clerkAuth.publish({
    session: { id: "session-1", getToken: async () => "token" },
    addListener: () => () => {},
    signOut: async () => {},
  })
  const requests: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname
      let body: FilingResponse = { detail: `Unexpected ${path}` }
      let status = 200
      if (init?.method === "POST") {
        requests.push(JSON.parse(String(init.body)))
        body = { data: { cards: 1, copies: 2 } }
      } else if (path.endsWith("/collections"))
        body = { data: await destinations }
      else if (path.endsWith("/collections/inbox")) {
        status = requests.length ? refetchStatus : 200
        body =
          status === 200
            ? { data: { id: "inbox", title: "Received cards", binder: null } }
            : { detail: "Could not load this Trade Inbox." }
      } else if (path.endsWith("/entries")) {
        await new Promise((resolve) => setTimeout(resolve, 1))
        body = {
          data: [{ card: catalogCard("pika", "Pikachu", "001"), quantity: 2 }],
          meta: { total: 1, page: 1, limit: 100 },
        }
      } else status = 500
      return new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      })
    })
  )
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRoute({ component: Outlet })
  const route = createRoute({
    getParentRoute: () => root,
    path: "/trade-inboxes/$collectionId",
    component: Route.options.component,
  })
  const router = createRouter({
    routeTree: root.addChildren([route]),
    history: createMemoryHistory({ initialEntries: ["/trade-inboxes/inbox"] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await screen.findByRole("heading", { name: "Received cards" })
  fireEvent.click(await screen.findByRole("button", { name: "File" }))
  return { requests, queryClient, dialog: await screen.findByRole("dialog") }
}

it.each(["blur", "submit"])(
  "validates the destination on %s and clears errors when the default arrives",
  async (trigger) => {
    let resolveDestinations!: (collections: object[]) => void
    const destinations = new Promise<object[]>((resolve) => {
      resolveDestinations = resolve
    })
    const { dialog, requests } = await renderInbox(destinations)
    const destination = within(dialog).getByRole("combobox")
    expect(destination.getAttribute("aria-invalid")).not.toBe("true")
    const submit = within(dialog).getByRole("button", {
      name: "File",
    })
    expect(submit.hasAttribute("disabled")).toBe(false)
    if (trigger === "blur") {
      fireEvent.blur(destination)
      await waitFor(() =>
        expect(destination.getAttribute("aria-invalid")).toBe("true")
      )
    }
    fireEvent.click(submit)
    await waitFor(() =>
      expect(destination.getAttribute("aria-invalid")).toBe("true")
    )
    const error = document.getElementById(
      destination.getAttribute("aria-describedby")!
    )
    expect(error?.textContent).toMatch(/choose.*collection/i)
    expect(document.activeElement).toBe(destination)
    expect(requests).toEqual([])
    resolveDestinations([{ id: "box", title: "My box", binder: null }])
    await waitFor(() =>
      expect(destination.getAttribute("aria-invalid")).toBe("false")
    )
    expect(within(dialog).queryByRole("alert")).toBeNull()
    fireEvent.click(submit)
    await waitFor(() =>
      expect(requests).toEqual([{ cardIds: ["pika"], destinationId: "box" }])
    )
  }
)

it("files every copy into the default Collection and refreshes Collection and Master Inventory lists", async () => {
  const { dialog, requests, queryClient } = await renderInbox([
    { id: "box", title: "My box", binder: null },
  ])
  const keys = [
    getListCollectionEntriesInfiniteQueryKey("inbox", { name: "other" }),
    getListCollectionEntriesInfiniteQueryKey("box"),
    getListMasterInventoryInfiniteQueryKey({ name: "Pikachu" }),
  ]
  for (const key of keys) queryClient.setQueryData(key, { pages: [] })
  fireEvent.click(within(dialog).getByRole("button", { name: "File" }))
  await waitFor(() =>
    expect(requests).toEqual([{ cardIds: ["pika"], destinationId: "box" }])
  )
  await waitFor(() =>
    expect(
      keys.map((key) => queryClient.getQueryState(key)?.isInvalidated)
    ).toEqual([true, true, true])
  )
})

it.each([404, 500])(
  "shows completion only for a missing Inbox after filing (%s)",
  async (status) => {
    const { dialog } = await renderInbox(
      [{ id: "box", title: "My box", binder: null }],
      status
    )
    fireEvent.click(within(dialog).getByRole("button", { name: "File" }))
    if (status === 404)
      await screen.findByRole("heading", { name: "Trade Inbox filed" })
    else {
      await screen.findByRole("alert")
      expect(
        screen.queryByRole("heading", { name: "Trade Inbox filed" })
      ).toBeNull()
      expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy()
    }
  }
)
