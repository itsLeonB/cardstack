import { render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from "@tanstack/react-router"
import { afterEach, expect, it, vi } from "vitest"
import { Route as DecksRoute } from "./index"

afterEach(() => vi.unstubAllGlobals())

it("browses bounded pages and retries only the failed page", async () => {
  let failSecond = true
  const requests: number[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input) => {
      const page = Number(new URL(String(input)).searchParams.get("page") ?? 1)
      requests.push(page)
      if (page === 2 && failSecond)
        return Response.json({ detail: "Page unavailable" }, { status: 503 })
      const first = page === 1 ? 1 : 25
      const count = page === 1 ? 24 : 1
      return Response.json({
        data: Array.from({ length: count }, (_, index) => ({
          id: `deck-${first + index}`,
          displayName: `Build ${first + index}`,
          nameOverride: "",
          keyPokemon: [],
        })),
        meta: { total: 25, page, limit: 24 },
      })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRoute({ component: Outlet })
  const decks = createRoute({
    getParentRoute: () => root,
    path: "/decks",
    component: DecksRoute.options.component,
  })
  const router = createRouter({
    routeTree: root.addChildren([decks]),
    history: createMemoryHistory({ initialEntries: ["/decks"] }),
  })
  await router.load()
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await screen.findByRole("link", { name: "Build 1" })
  expect(screen.getAllByRole("listitem")).toHaveLength(24)
  expect(
    screen.getByRole("button", { name: "Previous" }).hasAttribute("disabled")
  ).toBe(true)
  await user.click(screen.getByRole("button", { name: "Next" }))
  await screen.findByRole("alert")
  expect(screen.queryByRole("link", { name: "Build 1" })).toBeNull()
  failSecond = false
  await user.click(screen.getByRole("button", { name: "Retry" }))
  await screen.findByRole("link", { name: "Build 25" })
  expect(screen.getAllByRole("listitem")).toHaveLength(1)
  expect(
    screen.getByRole("button", { name: "Next" }).hasAttribute("disabled")
  ).toBe(true)
  await user.click(screen.getByRole("button", { name: "Previous" }))
  await screen.findByRole("link", { name: "Build 1" })
  await waitFor(() => expect(requests).toContain(2))
  view.unmount()
  client.clear()
})
