import {
  act,
  cleanup,
  render,
  renderHook,
  screen,
  waitFor,
} from "@testing-library/react"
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
import type { createPlayedMatch } from "@/generated/endpoints/matches/matches"
import type { PlayedMatchSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { playedMatchKeys, usePlayedMatch } from "@/lib/played-matches"
import { MatchForm } from "./match-form"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it.each(["save", "finish", "failed finish", "delayed read during finish"])(
  "keeps history and detail caches current after %s",
  async (action) => {
    const match: PlayedMatchSummary = {
      id: "match-1",
      version: 1,
      playedDate: "2026-12-28",
      eventName: "",
      firstPlayer: "unknown",
      notes: "",
      status: "in_progress",
      result: "",
      deck: {
        id: "deck-1",
        nameOverride: "",
        displayName: "Dragapult ex",
        keyPokemon: ["Dragapult ex"],
      },
      opponentNameOverride: "",
      opponentKeyPokemon: [],
      opponentDisplayName: "",
    }
    let saved = match
    let finishLateRead: ((response: Response) => void) | undefined
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async (url, init) => {
        if (init?.method === "PUT") {
          saved = { ...match, version: 2, notes: "Revised notes" }
          return Response.json({ data: saved })
        }
        if (String(url).endsWith("/finish")) {
          if (action === "failed finish")
            return Response.json(
              { detail: "Finish unavailable. Match remains In Progress." },
              { status: 503 }
            )
          saved = { ...saved, version: 3, status: "finished", result: "win" }
          return Response.json({ data: saved })
        }
        if (
          action === "delayed read during finish" &&
          String(url).endsWith("/matches/match-1")
        )
          return new Promise((resolve) => {
            finishLateRead = resolve
          })
        return Response.json({
          data: [],
          meta: { total: 0, page: 1, limit: 100 },
        })
      })
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const version = clerkAuth.currentSessionVersion()
    const firstPage = playedMatchKeys.page(version, 1)
    const secondPage = playedMatchKeys.page(version, 2)
    const otherSession = playedMatchKeys.page(version + 1, 1)
    const detail = playedMatchKeys.detail(version, match.id)
    for (const key of [firstPage, secondPage, otherSession])
      client.setQueryData(key, { status: 200, data: { data: [match] } })
    client.setQueryData(detail, { status: 200, data: { data: match } })
    const root = createRootRoute({ component: () => <Outlet /> })
    const editor = createRoute({
      getParentRoute: () => root,
      path: "/matches/$matchId",
      component: () => <MatchForm match={match} />,
    })
    const list = createRoute({
      getParentRoute: () => root,
      path: "/matches",
      component: () => <p>History</p>,
    })
    const router = createRouter({
      routeTree: root.addChildren([editor, list]),
      history: createMemoryHistory({ initialEntries: ["/matches/match-1"] }),
    })
    await router.load()
    const view = render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    )
    let stopRead = () => {}
    if (action === "delayed read during finish") {
      const observer = renderHook(() => usePlayedMatch(match.id), {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      })
      stopRead = observer.unmount
      await waitFor(() => expect(finishLateRead).toBeTypeOf("function"))
    }
    const user = userEvent.setup()
    await user.type(
      await screen.findByLabelText("Notes (optional)"),
      "Revised notes"
    )
    if (action !== "save") {
      await user.click(screen.getByRole("combobox", { name: "Result" }))
      await user.click(await screen.findByRole("option", { name: "Win" }))
    }
    await user.click(
      screen.getByRole("button", {
        name: action === "save" ? "Save changes" : "Finish Match",
      })
    )
    if (action === "failed finish") await screen.findByRole("alert")
    else
      await waitFor(() =>
        expect(screen.getByRole("status").textContent).toContain("Match saved")
      )
    expect(client.getQueryState(firstPage)?.isInvalidated).toBe(true)
    expect(client.getQueryState(secondPage)?.isInvalidated).toBe(true)
    expect(client.getQueryState(otherSession)?.isInvalidated).toBe(false)
    if (finishLateRead) {
      await act(async () => {
        finishLateRead?.(Response.json({ data: match }))
        await new Promise((resolve) => setTimeout(resolve, 10))
      })
    }
    expect(client.getQueryData(detail)).toMatchObject({
      status: 200,
      data: { data: saved },
    })
    stopRead()
    view.unmount()
    client.clear()
  }
)

it.each([429, 503])(
  "keeps an unconfirmed creation locked through a %s retry",
  async (retryStatus) => {
    const requests: Parameters<typeof createPlayedMatch>[0][] = []
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async (_url, init) => {
        if (init?.method === "POST") {
          requests.push(JSON.parse(String(init.body)))
          if (requests.length === 1)
            throw new TypeError("response lost after commit")
          if (requests.length === 2)
            return Response.json(
              { detail: "Try later" },
              { status: retryStatus }
            )
          return Response.json(
            { data: { id: "saved-match", version: 1 } },
            { status: 201 }
          )
        }
        return Response.json({
          data: [
            {
              id: "deck-1",
              displayName: "Dragapult ex",
              nameOverride: "",
              keyPokemon: [],
            },
          ],
          meta: { page: 1, limit: 100, total: 1 },
        })
      })
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const root = createRootRoute({ component: Outlet })
    const editor = createRoute({
      getParentRoute: () => root,
      path: "/matches/new",
      component: () => <MatchForm />,
    })
    const saved = createRoute({
      getParentRoute: () => root,
      path: "/matches/$matchId",
      component: () => <p>Saved Match</p>,
    })
    const list = createRoute({
      getParentRoute: () => root,
      path: "/matches",
      component: () => <p>History</p>,
    })
    const router = createRouter({
      routeTree: root.addChildren([editor, saved, list]),
      history: createMemoryHistory({ initialEntries: ["/matches/new"] }),
    })
    await router.load()
    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await user.click(await screen.findByRole("combobox", { name: "Your Deck" }))
    await user.click(
      await screen.findByRole("option", { name: "Dragapult ex" })
    )
    await user.type(
      screen.getByLabelText("Notes (optional)"),
      "Do not duplicate this game"
    )
    await user.click(screen.getByRole("button", { name: "Save Match" }))
    expect((await screen.findByRole("alert")).textContent).toContain(
      "Save was not confirmed"
    )
    const notes = screen.getByLabelText<HTMLTextAreaElement>("Notes (optional)")
    expect(notes.closest("fieldset")?.disabled).toBe(true)
    await user.click(screen.getByRole("button", { name: "Retry save" }))
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Try later")
    )
    expect(notes.closest("fieldset")?.disabled).toBe(true)
    await user.click(screen.getByRole("button", { name: "Retry save" }))
    await screen.findByText("Saved Match")
    expect(requests).toHaveLength(3)
    expect(requests[0].creationKey).toEqual(expect.any(String))
    expect(String(requests[0].creationKey).length).toBeGreaterThan(0)
    expect(requests[1]).toEqual(requests[0])
    expect(requests[2]).toEqual(requests[0])
    client.clear()
  }
)
