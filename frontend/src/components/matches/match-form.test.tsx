import {
  act,
  cleanup,
  fireEvent,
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
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { createPlayedMatch } from "@/generated/endpoints/matches/matches"
import type { PlayedMatchSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { stubGridLayout } from "@/test-grid-layout"
import { playedMatchKeys, usePlayedMatch } from "@/lib/played-matches"
import { MatchForm } from "./match-form"

function createdMatch(
  input: Parameters<typeof createPlayedMatch>[0],
  id = "saved-match"
): PlayedMatchSummary {
  return {
    id,
    version: 1,
    status: "in_progress",
    result: "",
    playedDate: input.playedDate ?? "2026-12-28",
    eventName: input.eventName ?? "",
    firstPlayer: input.firstPlayer ?? "unknown",
    notes: input.notes ?? "",
    opponentNameOverride: input.opponentNameOverride ?? "",
    opponentKeyPokemon: input.opponentKeyPokemon ?? [],
    opponentDisplayName: "Opponent Deck",
    deck: {
      id: input.deckId,
      nameOverride: "",
      displayName: "Dragapult ex",
      keyPokemon: ["Dragapult ex"],
    },
  }
}

beforeEach(() => {
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("match-session")
})

afterEach(() => {
  cleanup()
  sessionStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it("validates opponent Key Pokémon only after leaving the picker and clears its error on correction", async () => {
  stubGridLayout()
  const match = createdMatch({
    creationKey: "picker-fixture",
    deckId: "deck-1",
    opponentKeyPokemon: Array.from({ length: 100 }, (_, i) => `Pokémon ${i}`),
  })
  const card = {
    id: "extra-card",
    name: "Extra Pokémon",
    category: "Pokémon",
    localId: "001",
    illustrator: "",
    imageUrl: "",
    tags: [],
    rarity: { id: "rare", code: "RR", name: "Double Rare" },
    expansionSet: { id: "set", code: "SET", name: "Set", imageUrl: "" },
  }
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url) =>
      Response.json({
        data: String(url).includes("/decks/key-pokemon") ? [card] : [],
        meta: {
          total: String(url).includes("/decks/key-pokemon") ? 1 : 0,
          page: 1,
          limit: 60,
        },
      })
    )
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRoute({ component: Outlet })
  const editor = createRoute({
    getParentRoute: () => root,
    path: "/",
    component: () => <MatchForm match={match} />,
  })
  const router = createRouter({
    routeTree: root.addChildren([editor]),
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  const picker = await screen.findByText("Choose opponent Key Pokémon")
  await user.click(picker)
  await user.click(
    await screen.findByRole("searchbox", {
      name: "Search opponent Key Pokémon",
    })
  )
  await user.click(
    await screen.findByRole("button", {
      name: "Select Extra Pokémon",
    })
  )
  expect(screen.queryByRole("alert")).toBeNull()
  await user.click(screen.getByLabelText("Notes (optional)"))
  await waitFor(() => expect(picker.getAttribute("aria-invalid")).toBe("true"))
  expect(
    screen.getByRole("group", {
      name: "Opponent Key Pokémon",
      description: /100/,
    })
  ).not.toBeNull()
  await user.click(screen.getByRole("button", { name: "Remove Extra Pokémon" }))
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
  expect(picker.getAttribute("aria-invalid")).toBe("false")
  client.clear()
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
    const writes: { method: string; body: unknown }[] = []
    let finishLateRead: ((response: Response) => void) | undefined
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async (url, init) => {
        if (init?.method === "PUT" || init?.method === "POST")
          writes.push({
            method: init.method,
            body: JSON.parse(String(init.body)),
          })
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
    if (action === "save") {
      const date = await screen.findByLabelText("Played date")
      fireEvent.change(date, { target: { value: "" } })
      expect(date.getAttribute("aria-invalid")).not.toBe("true")
      fireEvent.blur(date)
      await waitFor(() =>
        expect(date.getAttribute("aria-invalid")).toBe("true")
      )
      const eventName = screen.getByLabelText("Event name (optional)")
      fireEvent.change(eventName, { target: { value: "x".repeat(201) } })
      await user.click(screen.getByRole("button", { name: "Save changes" }))
      expect(eventName.getAttribute("aria-invalid")).toBe("true")
      expect(date).toBe(document.activeElement)
      expect(saved).toBe(match)
      fireEvent.change(date, { target: { value: "2026-12-28" } })
      fireEvent.change(eventName, { target: { value: "  Sunday League  " } })
      await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    }
    if (action === "finish") {
      await user.click(screen.getByRole("button", { name: "Finish Match" }))
      expect((await screen.findByRole("alert")).textContent).toContain(
        "Choose Win"
      )
      expect(screen.getByRole("combobox", { name: "Result" })).toBe(
        document.activeElement
      )
      expect(saved).toBe(match)
    }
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
    expect(writes).toEqual([
      {
        method: "PUT",
        body: {
          deckId: "deck-1",
          playedDate: "2026-12-28",
          eventName: action === "save" ? "Sunday League" : "",
          firstPlayer: "unknown",
          notes: "Revised notes",
          opponentNameOverride: "",
          opponentKeyPokemon: [],
          version: 1,
        },
      },
      ...(action === "save"
        ? []
        : [{ method: "POST", body: { result: "win", version: 2 } }]),
    ])
    if (action === "failed finish")
      expect(screen.getByRole("alert").textContent).toContain(
        "Details saved, but Finish was not confirmed"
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

it.each([
  {
    retryStatus: 429,
    rejected: false,
    lateStatus: 0,
    cleanupFailure: "",
    replayOriginal: false,
  },
  {
    retryStatus: 429,
    rejected: false,
    lateStatus: 0,
    cleanupFailure: "get",
    replayOriginal: false,
  },
  {
    retryStatus: 429,
    rejected: false,
    lateStatus: 0,
    cleanupFailure: "remove",
    replayOriginal: false,
  },
  {
    retryStatus: 400,
    rejected: true,
    lateStatus: 201,
    cleanupFailure: "",
    replayOriginal: true,
  },
  {
    retryStatus: 503,
    rejected: false,
    lateStatus: 0,
    cleanupFailure: "",
    replayOriginal: false,
  },
  {
    retryStatus: 400,
    rejected: false,
    lateStatus: 0,
    cleanupFailure: "",
    replayOriginal: false,
  },
  {
    retryStatus: 400,
    rejected: true,
    lateStatus: 0,
    cleanupFailure: "",
    replayOriginal: false,
  },
  {
    retryStatus: 400,
    rejected: true,
    lateStatus: 400,
    cleanupFailure: "",
    replayOriginal: false,
  },
  {
    retryStatus: 400,
    rejected: true,
    lateStatus: 201,
    cleanupFailure: "",
    replayOriginal: false,
  },
])(
  "recovers an unconfirmed creation: $retryStatus, rejected=$rejected, late=$lateStatus, cleanup=$cleanupFailure, replay=$replayOriginal",
  async ({
    retryStatus,
    rejected,
    lateStatus,
    cleanupFailure,
    replayOriginal,
  }) => {
    let resolveFirst: ((response: Response) => void) | undefined
    const requests: Parameters<typeof createPlayedMatch>[0][] = []
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async (_url, init) => {
        if (init?.method === "POST") {
          requests.push(JSON.parse(String(init.body)))
          if (requests.length === 1) {
            if (lateStatus)
              return new Promise((resolve) => {
                resolveFirst = resolve
              })
            throw new TypeError("response lost after commit")
          }
          if (requests.length === 3 && lateStatus && !replayOriginal)
            throw new TypeError("corrected save outcome unknown")
          if (requests.length === 2)
            return Response.json(
              {
                detail: rejected ? "Correct the opponent" : "Try later",
                code: rejected ? "match_input_rejected" : undefined,
              },
              { status: retryStatus }
            )
          return Response.json(
            {
              data: createdMatch(
                replayOriginal &&
                  requests[requests.length - 1].creationKey ===
                    requests[0].creationKey
                  ? requests[0]
                  : requests[requests.length - 1]
              ),
            },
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
    const mount = () =>
      render(
        <QueryClientProvider client={client}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      )
    const view = mount()
    const user = userEvent.setup()
    await user.click(await screen.findByRole("combobox", { name: "Your Deck" }))
    await user.click(
      await screen.findByRole("option", { name: "Dragapult ex" })
    )
    await user.type(
      screen.getByLabelText("Notes (optional)"),
      "Do not duplicate this game"
    )
    await user.type(
      screen.getByLabelText("Event name (optional)"),
      "Sunday League"
    )
    await user.type(
      screen.getByLabelText("Opponent Deck name (optional)"),
      "Opponent Deck"
    )
    if (retryStatus === 429) {
      const blocked = vi
        .spyOn(Storage.prototype, "setItem")
        .mockImplementation(() => {
          throw new DOMException("Storage blocked", "SecurityError")
        })
      await user.click(screen.getByRole("button", { name: "Save Match" }))
      expect((await screen.findByRole("alert")).textContent).toContain(
        "Enable browser storage"
      )
      expect(requests).toHaveLength(0)
      blocked.mockRestore()
    }
    await user.click(screen.getByRole("button", { name: "Save Match" }))
    if (lateStatus) await waitFor(() => expect(requests).toHaveLength(1))
    else
      expect((await screen.findByRole("alert")).textContent).toContain(
        "Save was not confirmed"
      )
    view.unmount()
    vi.mocked(clerkAuth.currentSessionId).mockReturnValue("other-session")
    const otherView = mount()
    expect(
      (await screen.findByLabelText<HTMLTextAreaElement>("Notes (optional)"))
        .value
    ).toBe("")
    otherView.unmount()
    vi.mocked(clerkAuth.currentSessionId).mockReturnValue("match-session")
    let currentView = mount()
    const notes =
      await screen.findByLabelText<HTMLTextAreaElement>("Notes (optional)")
    expect(notes.value).toBe("Do not duplicate this game")
    expect(notes.closest("fieldset")?.disabled).toBe(true)
    await user.click(screen.getByRole("button", { name: "Retry save" }))
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain(
        rejected ? "Correct the opponent" : "Try later"
      )
    )
    expect(notes.closest("fieldset")?.disabled).toBe(!rejected)
    if (rejected) {
      expect(sessionStorage.length).toBe(0)
      if (!lateStatus) {
        fireEvent.change(notes, { target: { value: "x".repeat(10001) } })
        await user.click(screen.getByRole("button", { name: "Save Match" }))
        await waitFor(() =>
          expect(notes.getAttribute("aria-invalid")).toBe("true")
        )
        expect(
          screen.getByRole("textbox", {
            name: "Notes (optional)",
            description: /10000/,
          })
        ).toBe(notes)
        expect(requests).toHaveLength(2)
        expect(sessionStorage.length).toBe(0)
        expect(notes.closest("fieldset")?.disabled).toBe(false)
        fireEvent.change(notes, {
          target: { value: "Do not duplicate this game" },
        })
      }
      await user.type(notes, " corrected")
    }
    if (replayOriginal) {
      await act(async () => {
        resolveFirst?.(
          Response.json({ data: createdMatch(requests[0]) }, { status: 201 })
        )
        await new Promise((resolve) => setTimeout(resolve, 10))
      })
    }
    const cleanupError = cleanupFailure
      ? vi
          .spyOn(
            Storage.prototype,
            cleanupFailure === "get" ? "getItem" : "removeItem"
          )
          .mockImplementation(() => {
            throw new DOMException("Cleanup blocked", "SecurityError")
          })
      : null
    await user.click(
      screen.getByRole("button", {
        name: rejected ? "Save Match" : "Retry save",
      })
    )
    if (replayOriginal) {
      expect((await screen.findByRole("alert")).textContent).toContain(
        "different details"
      )
      expect(router.state.location.pathname).toBe("/matches/new")
      expect(requests).toHaveLength(3)
      expect(requests[2].creationKey).toBe(requests[0].creationKey)
      currentView.unmount()
      currentView = mount()
      expect(
        (await screen.findByLabelText<HTMLTextAreaElement>("Notes (optional)"))
          .value
      ).toBe("Do not duplicate this game corrected")
      await user.click(screen.getByRole("button", { name: "Retry save" }))
      expect((await screen.findByRole("alert")).textContent).toContain(
        "different details"
      )
      await user.click(screen.getByRole("link", { name: "Open saved Match" }))
      await screen.findByText("Saved Match")
      await router.navigate({ to: "/matches/new" })
      await user.click(
        await screen.findByRole("button", { name: "Retry save" })
      )
      await screen.findByRole("alert")
      await user.click(
        screen.getByRole("button", { name: "Discard corrected draft" })
      )
      await screen.findByText("History")
      await router.navigate({ to: "/matches/new" })
      const freshNotes =
        await screen.findByLabelText<HTMLTextAreaElement>("Notes (optional)")
      expect(freshNotes.value).toBe("")
      expect(freshNotes.closest("fieldset")?.disabled).toBe(false)
      await user.click(screen.getByRole("combobox", { name: "Your Deck" }))
      await user.click(
        await screen.findByRole("option", { name: "Dragapult ex" })
      )
      await user.click(screen.getByRole("button", { name: "Save Match" }))
      await screen.findByText("Saved Match")
      expect(requests[requests.length - 1].creationKey).not.toBe(
        requests[0].creationKey
      )
      expect(requests[requests.length - 1].notes).toBe("")
      currentView.unmount()
      client.clear()
      return
    }
    if (lateStatus) {
      await screen.findByRole("alert")
      await act(async () => {
        resolveFirst?.(
          Response.json(
            lateStatus === 201
              ? { data: createdMatch(requests[0], "older-match") }
              : { detail: "Old rejection", code: "match_input_rejected" },
            { status: lateStatus }
          )
        )
        await new Promise((resolve) => setTimeout(resolve, 10))
      })
      expect(router.state.location.pathname).toBe("/matches/new")
      currentView.unmount()
      currentView = mount()
      const restored =
        await screen.findByLabelText<HTMLTextAreaElement>("Notes (optional)")
      expect(restored.value).toBe("Do not duplicate this game corrected")
      expect(restored.closest("fieldset")?.disabled).toBe(true)
      await user.click(screen.getByRole("button", { name: "Retry save" }))
    }
    await screen.findByText("Saved Match")
    cleanupError?.mockRestore()
    if (cleanupFailure) {
      await router.navigate({ to: "/matches/new" })
      expect(
        (await screen.findByLabelText<HTMLTextAreaElement>("Notes (optional)"))
          .value
      ).toBe("Do not duplicate this game")
      await user.click(screen.getByRole("button", { name: "Retry save" }))
      await screen.findByText("Saved Match")
      expect(requests[3]).toEqual(requests[0])
    }
    expect(requests).toHaveLength(lateStatus || cleanupFailure ? 4 : 3)
    expect(requests[0].creationKey).toEqual(expect.any(String))
    expect(String(requests[0].creationKey).length).toBeGreaterThan(0)
    expect(requests[1]).toEqual(requests[0])
    expect(requests[2]).toEqual(
      rejected
        ? { ...requests[0], notes: "Do not duplicate this game corrected" }
        : requests[0]
    )
    if (lateStatus) expect(requests[3]).toEqual(requests[2])
    expect(sessionStorage.length).toBe(0)
    currentView.unmount()
    client.clear()
  }
)
