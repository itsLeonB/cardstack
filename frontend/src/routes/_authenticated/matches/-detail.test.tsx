import { act, cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from "@tanstack/react-router"
import { afterEach, expect, it, vi } from "vitest"
import type { PlayedMatchSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { playedMatchKeys } from "@/lib/played-matches"
import { Route as MatchRoute } from "./$matchId"

afterEach(() => {
  cleanup()
  onlineManager.setOnline(true)
  vi.unstubAllGlobals()
})

it("keeps cached Matches read-only until the initial offline read completes", async () => {
  const match: PlayedMatchSummary = {
    id: "match-1",
    version: 1,
    playedDate: "2026-12-28",
    eventName: "",
    firstPlayer: "unknown",
    notes: "Saved notes",
    status: "in_progress",
    result: "",
    deck: {
      id: "deck-1",
      displayName: "Dragapult ex",
      nameOverride: "",
      keyPokemon: ["Dragapult ex"],
    },
    opponentNameOverride: "",
    opponentKeyPokemon: [],
    opponentDisplayName: "",
  }
  let fail = true
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url) => {
      if (String(url).endsWith("/matches/match-1"))
        return fail
          ? Response.json({ detail: "Temporary failure" }, { status: 503 })
          : Response.json({ data: match })
      return Response.json({
        data: [],
        meta: { page: 1, limit: 100, total: 0 },
      })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const key = playedMatchKeys.detail(
    clerkAuth.currentSessionVersion(),
    match.id
  )
  client.setQueryData(key, {
    status: 200,
    data: { data: match },
    headers: new Headers(),
  })
  onlineManager.setOnline(false)
  const root = createRootRoute({ component: Outlet })
  const auth = createRoute({
    getParentRoute: () => root,
    id: "_authenticated",
    component: Outlet,
  })
  const matches = createRoute({
    getParentRoute: () => auth,
    path: "matches",
    component: Outlet,
  })
  const detail = createRoute({
    getParentRoute: () => matches,
    path: "$matchId",
    component: MatchRoute.options.component,
  })
  const router = createRouter({
    routeTree: root.addChildren([
      auth.addChildren([matches.addChildren([detail])]),
    ]),
    history: createMemoryHistory({ initialEntries: ["/matches/match-1"] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(client.getQueryState(key)?.fetchStatus).toBe("paused")
  )
  expect(screen.queryByLabelText("Notes (optional)")).toBeNull()
  act(() => onlineManager.setOnline(true))
  const alert = await screen.findByRole("alert")
  expect(alert.textContent).toBe("Temporary failure")
  expect(alert.querySelector('svg[aria-hidden="true"]')).not.toBeNull()
  expect(screen.queryByLabelText("Notes (optional)")).toBeNull()
  fail = false
  await userEvent
    .setup()
    .click(screen.getByRole("button", { name: "Retry Match" }))
  const notes =
    await screen.findByLabelText<HTMLTextAreaElement>("Notes (optional)")
  expect(notes.value).toBe("Saved notes")
  client.clear()
})
