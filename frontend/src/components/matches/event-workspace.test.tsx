import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { afterEach, expect, it, vi } from "vitest"
import type { EventSummary } from "@/generated/models"
import {
  AddPlayedGameBody,
  UpdateEventBody,
  UpdateRoundBody,
} from "@/generated/endpoints/events/events.zod"
import { clerkAuth } from "@/lib/clerk-auth"
import { EventWorkspace } from "./event-workspace"
import userEvent from "@testing-library/user-event"
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { stubGridLayout } from "@/test-grid-layout"

const firstGame = {
  id: "game-1",
  number: 1,
  version: 1,
  firstPlayer: "unknown" as const,
  notes: "Saved notes",
}
const event: EventSummary = {
  id: "event-1",
  name: "League",
  date: "2026-06-01",
  createdAt: "2026-06-01T12:00:00Z",
  version: 1,
  roundCount: 1,
  playedGameCount: 1,
  deck: {
    id: "deck-1",
    displayName: "Dragapult ex",
    nameOverride: "",
    keyPokemon: ["Dragapult ex"],
  },
  rounds: [
    {
      id: "round-1",
      number: 1,
      playedGameCount: 1,
      status: "in_progress",
      opponentDisplayName: "",
      opponentNameOverride: "",
      opponentKeyPokemon: [],
      game: firstGame,
      games: [firstGame],
    },
  ],
}

it("links and focuses an over-limit Key Pokémon selection and permits correction", async () => {
  const user = userEvent.setup()
  stubGridLayout()
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
  vi.spyOn(clerkAuth, "getToken").mockResolvedValue(null)
  const names = Array.from({ length: 100 }, (_, index) => "Pokémon " + index)
  const round = { ...event.rounds![0], opponentKeyPokemon: names }
  const current = { ...event, rounds: [round] }
  const card = {
    id: "card-extra",
    name: "Extra Pokémon",
    localId: "1",
    category: "Pokémon",
    tags: [],
    illustrator: "Artist",
    imageUrl: "",
    expansionSet: { id: "set-1", code: "SET", name: "Set", imageUrl: "" },
    rarity: { id: "rarity-1", code: "C", name: "Common" },
  }
  const writes: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url, init) => {
      if (init?.method === "PUT") {
        writes.push(JSON.parse(String(init.body)))
        return Response.json({ data: round })
      }
      await new Promise((resolve) => setTimeout(resolve, 1))
      if (String(url).includes("key-pokemon"))
        return Response.json({
          data: [card],
          meta: { page: 1, limit: 60, total: 1 },
        })
      return Response.json({
        data: String(url).endsWith("/events/event-1") ? current : [],
        meta: { page: 1, limit: 24, total: 0 },
      })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const routeTree = createRootRoute({
    component: () => (
      <QueryClientProvider client={client}>
        <EventWorkspace
          selection={{ eventId: event.id, roundId: round.id }}
          onSelect={vi.fn()}
        />
      </QueryClientProvider>
    ),
  })
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  render(<RouterProvider router={router} />)
  const chooser = await screen.findByText("Choose opponent Key Pokémon")
  await user.click(chooser)
  await user.click(
    await screen.findByRole("button", { name: "Select Extra Pokémon" })
  )
  await user.click(screen.getByRole("button", { name: "Save Round" }))
  expect(chooser.getAttribute("aria-invalid")).toBe("true")
  expect(document.activeElement).toBe(chooser)
  expect(
    document.getElementById(chooser.getAttribute("aria-describedby")!)
      ?.textContent
  ).toMatch(/100/)
  expect(writes).toEqual([])
  await user.click(screen.getByRole("button", { name: "Remove Extra Pokémon" }))
  await vi.waitFor(() =>
    expect(chooser.getAttribute("aria-invalid")).toBe("false")
  )
  await user.click(screen.getByRole("button", { name: "Save Round" }))
  await vi.waitFor(() =>
    expect(writes).toEqual([
      expect.objectContaining({ opponentKeyPokemon: names }),
    ])
  )
  client.clear()
})

it("keeps recovered Round corrections editable after a confirmed rejection", async () => {
  const user = userEvent.setup()
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
  vi.spyOn(clerkAuth, "getToken").mockResolvedValue(null)
  const pending = {
    version: 1,
    gameId: "game-1",
    notes: "Recovered correction",
    opponentKeyPokemon: [],
    opponentNameOverride: "Pending Deck",
    firstPlayer: "owner" as const,
    result: "win" as const,
  }
  const key = "cardstack:event-save:v1:session-1:event-1:round-1"
  sessionStorage.setItem(key, JSON.stringify(UpdateRoundBody.parse(pending)))
  const writes: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (_url, init) => {
      if (init?.method === "PUT") {
        writes.push(JSON.parse(String(init.body)))
        return writes.length === 1
          ? Response.json(
              { code: "match_input_rejected", detail: "Correct the details." },
              { status: 400 }
            )
          : Response.json({ data: event.rounds![0] })
      }
      return Response.json({ data: event })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, roundId: "round-1" }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  const notes = await screen.findByRole("textbox", { name: "Notes (optional)" })
  expect(notes).toHaveProperty("value", "Recovered correction")
  await user.click(screen.getByRole("button", { name: "Retry save" }))
  expect(await screen.findByText(/Correct them and save again/)).toBeTruthy()
  expect(notes).toHaveProperty("value", "Recovered correction")
  expect(
    screen.getByRole("textbox", { name: "Opponent Deck name (optional)" })
  ).toHaveProperty("value", "Pending Deck")
  expect(screen.getByRole("button", { name: "Add Game" })).toHaveProperty(
    "disabled",
    true
  )
  fireEvent.change(notes, { target: { value: "Corrected after rejection" } })
  await user.click(screen.getByRole("button", { name: "Save Round" }))
  await vi.waitFor(() =>
    expect(writes).toEqual([
      pending,
      {
        ...pending,
        notes: "Corrected after rejection",
      },
    ])
  )
  client.clear()
})

it("checks untouched Event fields when another field already has a blur error", async () => {
  const user = userEvent.setup()
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url) =>
      Response.json({
        data: String(url).includes("/decks") ? [event.deck] : [],
        meta: { page: 1, limit: 24, total: 1 },
      })
    )
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace selection={{ newEvent: true }} onSelect={vi.fn()} />
    </QueryClientProvider>
  )
  const name = screen.getByRole("textbox", { name: "Event name" })
  await user.click(name)
  await user.tab()
  expect(await screen.findByText("Enter an Event name.")).toBeTruthy()
  await user.click(screen.getByRole("button", { name: "Save Event" }))
  expect(await screen.findByText("Choose a personal Deck.")).toBeTruthy()
  expect(name).toBe(document.activeElement)
  client.clear()
})

it("validates Round fields on blur and submit and saves corrections", async () => {
  const user = userEvent.setup()
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
  vi.spyOn(clerkAuth, "getToken").mockResolvedValue(null)
  const writes: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (_url, init) => {
      if (init?.method === "PUT") {
        writes.push(JSON.parse(String(init.body)))
        return Response.json({ data: event.rounds![0] })
      }
      return Response.json({ data: event })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, roundId: "round-1" }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  const opponent = await screen.findByRole("textbox", {
    name: "Opponent Deck name (optional)",
  })
  fireEvent.change(opponent, { target: { value: "x".repeat(201) } })
  expect(opponent.getAttribute("aria-invalid")).not.toBe("true")
  fireEvent.blur(opponent)
  await vi.waitFor(() =>
    expect(opponent.getAttribute("aria-invalid")).toBe("true")
  )
  const errorId = opponent.getAttribute("aria-describedby")!
  expect(document.getElementById(errorId)?.textContent).toMatch(/200/)
  fireEvent.change(opponent, { target: { value: "  Rival Deck  " } })
  await vi.waitFor(() =>
    expect(opponent.getAttribute("aria-invalid")).toBe("false")
  )
  const notes = screen.getByRole("textbox", { name: "Notes (optional)" })
  fireEvent.change(notes, { target: { value: "x".repeat(10001) } })
  await user.click(screen.getByRole("button", { name: "Save Round" }))
  expect(notes.getAttribute("aria-invalid")).toBe("true")
  expect(document.activeElement).toBe(notes)
  expect(writes).toEqual([])
  fireEvent.change(notes, { target: { value: "Corrected notes" } })
  await user.click(screen.getByRole("button", { name: "Save Round" }))
  await vi.waitFor(() =>
    expect(writes).toEqual([
      expect.objectContaining({
        opponentNameOverride: "Rival Deck",
        notes: "Corrected notes",
        version: 1,
        gameId: "game-1",
      }),
    ])
  )
  client.clear()
})

it("shows Event field errors on blur and submit, then saves corrected values", async () => {
  const user = userEvent.setup()
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
  vi.spyOn(clerkAuth, "getToken").mockResolvedValue(null)
  const writes: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url, init) => {
      if (init?.method === "POST") {
        writes.push(JSON.parse(String(init.body)))
        return Response.json({ data: event }, { status: 201 })
      }
      return Response.json({
        data: String(url).includes("/decks") ? [event.deck] : [],
        meta: { page: 1, limit: 24, total: 0 },
      })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace selection={{ newEvent: true }} onSelect={vi.fn()} />
    </QueryClientProvider>
  )
  const name = screen.getByRole("textbox", { name: "Event name" })
  expect(name.getAttribute("aria-invalid")).not.toBe("true")
  await user.type(name, "   ")
  expect(screen.queryByRole("alert")).toBeNull()
  await user.tab()
  expect(await screen.findByText("Enter an Event name.")).toBeTruthy()
  expect(name.getAttribute("aria-invalid")).toBe("true")
  expect(
    document.getElementById(name.getAttribute("aria-describedby")!)?.textContent
  ).toBe("Enter an Event name.")
  await user.clear(name)
  await user.type(name, "  Local League  ")
  expect(screen.queryByText("Enter an Event name.")).toBeNull()
  await user.click(screen.getByRole("button", { name: "Save Event" }))
  const deck = screen.getByRole("combobox", { name: "Your Deck" })
  expect(await screen.findByText("Choose a personal Deck.")).toBeTruthy()
  expect(deck.getAttribute("aria-invalid")).toBe("true")
  expect(document.activeElement).toBe(deck)
  expect(writes).toEqual([])
  await user.click(deck)
  await user.click(await screen.findByRole("option", { name: /Dragapult ex/ }))
  await user.click(screen.getByRole("button", { name: "Save Event" }))
  await vi.waitFor(() =>
    expect(writes).toEqual([
      expect.objectContaining({ name: "Local League", deckId: event.deck.id }),
    ])
  )
  client.clear()
})

it("unlocks the same game after replaying its completed add", async () => {
  const user = userEvent.setup()
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
  vi.spyOn(clerkAuth, "getToken").mockResolvedValue(null)
  sessionStorage.setItem(
    "cardstack:event-save:v1:session-1:event-1:round-1:add-game",
    JSON.stringify(
      AddPlayedGameBody.parse({
        version: 1,
        creationKey: "0190a000-0000-7000-8000-000000000003",
      })
    )
  )
  // Game 2 already exists; another tab removed Game 1 before reload.
  const survivingGame = { ...firstGame, id: "game-2", version: 3 }
  const round = {
    ...event.rounds![0],
    game: survivingGame,
    games: [survivingGame],
  }
  const saved = { ...event, rounds: [round] }
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url, init) => {
      if (init?.method === "POST")
        return Response.json(
          { data: { ...round, addedGameId: survivingGame.id } },
          { status: 201 }
        )
      return Response.json(
        String(url).endsWith("/events/event-1")
          ? { data: saved }
          : { data: [saved], meta: { page: 1, limit: 24, total: 1 } }
      )
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, roundId: round.id }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  const notes = await screen.findByRole("textbox", { name: "Notes (optional)" })
  expect(notes.matches(":disabled")).toBe(true)
  await user.click(screen.getByRole("button", { name: "Retry Add Game" }))
  await vi.waitFor(() => expect(notes.matches(":disabled")).toBe(false))
  await user.type(notes, " corrected")
  expect(notes).toHaveProperty("value", "Saved notes corrected")
  client.clear()
})

it("recovers a legacy BO1 correction after the Round becomes BO3", async () => {
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
  sessionStorage.setItem(
    "cardstack:event-save:v1:session-1:event-1:round-1",
    JSON.stringify(
      UpdateRoundBody.parse({
        version: 1,
        notes: "Legacy pending correction",
        firstPlayer: "owner",
        result: "win",
      })
    )
  )
  const round = {
    ...event.rounds![0],
    playedGameCount: 2,
    games: [
      firstGame,
      { ...firstGame, id: "game-2", number: 2, notes: "New game" },
    ],
  }
  const extended = { ...event, playedGameCount: 2, rounds: [round] }
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url) =>
      Response.json(
        String(url).endsWith("/events/event-1")
          ? { data: extended }
          : { data: [extended], meta: { page: 1, limit: 24, total: 1 } }
      )
    )
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, roundId: round.id }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  expect(
    await screen.findByRole("textbox", { name: "Notes (optional)" })
  ).toHaveProperty("value", "Legacy pending correction")
  expect(screen.getByRole("button", { name: "Retry save" })).toBeTruthy()
  expect(
    screen
      .getByRole("button", { name: "Game 1 · In Progress" })
      .getAttribute("aria-pressed")
  ).toBe("true")
  client.clear()
})

it.each(["same games", "first game deleted", "selected game deleted"])(
  "recovers a pending game correction after reload with %s",
  async (change) => {
    const user = userEvent.setup()
    vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
    vi.spyOn(clerkAuth, "getToken").mockResolvedValue(null)
    const second = {
      ...firstGame,
      id: "game-2",
      number: 2,
      notes: "Second game",
      result: "loss" as const,
    }
    const round = {
      ...event.rounds![0],
      playedGameCount: 2,
      game: { ...firstGame, result: "win" as const },
      games: [{ ...firstGame, result: "win" as const }, second],
    }
    let saved: EventSummary = { ...event, playedGameCount: 2, rounds: [round] }
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async (url, init) => {
        if (init?.method === "PUT") throw new Error("Response lost")
        return Response.json(
          String(url).endsWith("/events/event-1")
            ? { data: saved }
            : { data: [saved], meta: { page: 1, limit: 24, total: 1 } }
        )
      })
    )
    const mount = () => {
      const client = new QueryClient({
        defaultOptions: { queries: { retry: false } },
      })
      return {
        client,
        ...render(
          <QueryClientProvider client={client}>
            <EventWorkspace
              selection={{ eventId: event.id, roundId: round.id }}
              onSelect={vi.fn()}
            />
          </QueryClientProvider>
        ),
      }
    }
    const first = mount()
    await user.click(
      await screen.findByRole("button", { name: "Game 2 · Loss" })
    )
    await user.clear(screen.getByRole("textbox", { name: "Notes (optional)" }))
    await user.type(
      screen.getByRole("textbox", { name: "Notes (optional)" }),
      "My pending correction"
    )
    await user.click(screen.getByRole("button", { name: "Save Round" }))
    expect(await screen.findByRole("alert")).toHaveProperty(
      "textContent",
      expect.stringContaining("Save was not confirmed")
    )
    first.unmount()
    first.client.clear()
    if (change !== "same games") {
      const survivor = {
        ...(change === "first game deleted" ? second : round.game),
        number: 1,
        version: 2,
      }
      saved = {
        ...saved,
        playedGameCount: 1,
        rounds: [
          {
            ...round,
            playedGameCount: 1,
            status: "finished",
            result: survivor.result,
            game: survivor,
            games: [survivor],
          },
        ],
      }
    }
    const reloaded = mount()
    if (change === "selected game deleted") {
      expect(
        await screen.findByText(/This Played Game no longer exists/)
      ).toBeTruthy()
      expect(
        screen.queryByRole("textbox", { name: "Notes (optional)" })
      ).toBeNull()
      const discard = screen.getByRole("button", { name: "Discard draft" })
      const storageKey = "cardstack:event-save:v1:session-1:event-1:round-1"
      vi.spyOn(Storage.prototype, "removeItem").mockImplementationOnce(() => {
        throw new Error("Storage unavailable")
      })
      await user.click(discard)
      await vi.waitFor(() =>
        expect(
          screen.getAllByRole("alert").map((alert) => alert.textContent)
        ).toContain(
          "Could not discard the draft. Restore browser storage and try again."
        )
      )
      expect(sessionStorage.getItem(storageKey)).not.toBeNull()
      await user.click(discard)
      expect(sessionStorage.getItem(storageKey)).toBeNull()
    } else {
      expect(
        await screen.findByRole("textbox", { name: "Notes (optional)" })
      ).toHaveProperty("value", "My pending correction")
      expect(screen.getByRole("button", { name: "Retry save" })).toBeTruthy()
      expect(
        screen
          .getByRole("button", {
            name: change === "same games" ? "Game 2 · Loss" : "Game 1 · Loss",
          })
          .getAttribute("aria-pressed")
      ).toBe("true")
    }
    reloaded.client.clear()
  }
)

afterEach(() => {
  cleanup()
  sessionStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it.each(["updated record", "failed read"])(
  "keeps an open Round draft after a background %s",
  async (refresh) => {
    let background = false
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async (url) => {
        if (String(url).endsWith("/events/event-1")) {
          if (background && refresh === "failed read")
            return Response.json({ detail: "Unavailable" }, { status: 503 })
          const fresh = background
            ? {
                ...event,
                rounds: event.rounds!.map((round) => ({
                  ...round,
                  status: "finished",
                  result: "win",
                  games: [
                    {
                      ...round.game,
                      notes: "Remote notes",
                      result: "win",
                      version: 2,
                    },
                  ],
                  game: {
                    ...round.game,
                    notes: "Remote notes",
                    result: "win",
                    version: 2,
                  },
                })),
              }
            : event
          return Response.json({ data: fresh })
        }
        return Response.json({
          data: [event],
          meta: { page: 1, limit: 24, total: 1 },
        })
      })
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <EventWorkspace
          selection={{ eventId: event.id, roundId: "round-1" }}
          onSelect={vi.fn()}
        />
      </QueryClientProvider>
    )
    const notes = await screen.findByRole("textbox", {
      name: "Notes (optional)",
    })
    fireEvent.change(notes, { target: { value: "My unsaved draft" } })
    background = true
    await act(() =>
      client.refetchQueries({
        queryKey: ["event", clerkAuth.currentSessionVersion(), event.id],
      })
    )
    expect(
      screen.getByRole("textbox", { name: "Notes (optional)" })
    ).toHaveProperty("value", "My unsaved draft")
    expect(screen.getByRole("button", { name: "Save Round" })).toBeTruthy()
    expect(screen.getByRole("button", { name: "Add Game" })).toHaveProperty(
      "disabled",
      true
    )
    client.clear()
  }
)

it.each([
  [
    new Response("<private proxy>", { status: 502 }),
    "Could not load your Events.",
  ],
  [
    Response.json({ detail: "Event page unavailable" }, { status: 503 }),
    "Event page unavailable",
  ],
] as const)(
  "offers Retry with safe Event list feedback: %s",
  async (failure, message) => {
    vi.stubGlobal("fetch", async (url: RequestInfo | URL) =>
      new URL(String(url)).pathname.endsWith("/events")
        ? failure
        : Response.json({ data: [], meta: { total: 0, limit: 24, page: 1 } })
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <EventWorkspace selection={{}} onSelect={vi.fn()} />
      </QueryClientProvider>
    )
    expect(await screen.findByRole("alert")).toHaveProperty(
      "textContent",
      message
    )
    screen.getByRole("button", { name: "Retry Events" })
  }
)

it("waits for a successful refresh before opening a cached Round for editing", async () => {
  let recovered = false
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url) => {
      if (String(url).endsWith("/events/event-1")) {
        if (!recovered) throw new Error("Network unavailable")
        return Response.json({
          data: {
            ...event,
            rounds: event.rounds!.map((round) => ({
              ...round,
              game: { ...round.game, notes: "Fresh server notes", version: 2 },
              games: [
                { ...round.game, notes: "Fresh server notes", version: 2 },
              ],
            })),
          },
        })
      }
      return Response.json({
        data: [event],
        meta: { page: 1, limit: 24, total: 1 },
      })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(["event", clerkAuth.currentSessionVersion(), event.id], {
    status: 200,
    data: { data: event },
    headers: new Headers(),
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, roundId: "round-1" }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  expect(await screen.findByRole("alert")).toHaveProperty(
    "textContent",
    "Could not reach the backend."
  )
  expect(screen.queryByRole("textbox", { name: "Notes (optional)" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Save Round" })).toBeNull()
  recovered = true
  fireEvent.click(screen.getByRole("button", { name: "Retry Event" }))
  expect(
    await screen.findByRole("textbox", { name: "Notes (optional)" })
  ).toHaveProperty("value", "Fresh server notes")
  client.clear()
})

it("corrects a finished Round without letting it return to In Progress", async () => {
  const user = userEvent.setup()
  const finished = {
    ...event,
    rounds: event.rounds!.map((round) => ({
      ...round,
      status: "finished",
      result: "win",
      game: { ...round.game, result: "win" },
      games: [{ ...round.game, result: "win" }],
    })),
  }
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async () => Response.json({ data: finished }))
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, roundId: "round-1" }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  const win = await screen.findByRole("button", { name: "Win" })
  await user.click(win)
  expect(win.getAttribute("aria-pressed")).toBe("true")
  await user.click(screen.getByRole("button", { name: "Loss" }))
  expect(win.getAttribute("aria-pressed")).toBe("false")
  expect(
    screen.getByRole("button", { name: "Loss" }).getAttribute("aria-pressed")
  ).toBe("true")
  client.clear()
})

it("confirms a pending Deck replacement when Rounds now exist and keeps its payload", async () => {
  const user = userEvent.setup()
  const pending = {
    name: "Pending name",
    date: "2026-06-02",
    deckId: "0190a000-0000-7000-8000-000000000002",
    version: 1,
    saveKey: "0190a000-0000-7000-8000-000000000003",
  }
  vi.spyOn(clerkAuth, "currentSessionId").mockReturnValue("session-1")
  vi.spyOn(clerkAuth, "getToken").mockResolvedValue(null)
  const storageKey = "cardstack:event-save:v1:session-1:event-1:event"
  sessionStorage.setItem(
    storageKey,
    JSON.stringify(UpdateEventBody.parse(pending))
  )
  const writes: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url, init) => {
      if (init?.method === "PUT") {
        writes.push(JSON.parse(String(init.body)))
        return Response.json({ data: event })
      }
      if (String(url).includes("/decks"))
        return Response.json({
          data: [event.deck],
          meta: { page: 1, limit: 24, total: 1 },
        })
      return Response.json({ data: event })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, editEvent: true }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  const picker = await screen.findByRole("combobox", { name: "Your Deck" })
  expect(picker.textContent).toBe("Saved Deck")
  await user.click(await screen.findByRole("button", { name: "Retry save" }))
  const cancel = await screen.findByRole("button", {
    name: "Cancel",
  })
  expect(writes).toEqual([])
  await user.click(cancel)
  expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(pending)
  await user.click(screen.getByRole("button", { name: "Retry save" }))
  await user.click(await screen.findByRole("button", { name: "Replace Deck" }))
  await vi.waitFor(() => expect(writes).toEqual([pending]))
  expect(sessionStorage.getItem(storageKey)).toBeNull()
  client.clear()
})

it.each([
  { status: 204, invalidated: true },
  { status: 404, invalidated: true },
  { status: 409, invalidated: true },
  { status: 503, invalidated: false },
  { status: 502, invalidated: false },
])(
  "refreshes only the owner's Event queries after deletion returns $status",
  async ({ status, invalidated }) => {
    const user = userEvent.setup()
    const version = clerkAuth.currentSessionVersion()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const filteredKeys = [
      ["infinite", "events", version, { deckId: "deck-1" }],
      ["infinite", "events", version, { status: "finished" }],
    ]
    const detailKey = ["event", version, event.id]
    const otherList = [
      "infinite",
      "events",
      version + 1,
      { status: "finished" },
    ]
    const otherDetail = ["event", version + 1, event.id]
    for (const key of [...filteredKeys, otherList])
      client.setQueryData(key, { pages: [], pageParams: [] })
    for (const key of [detailKey, otherDetail])
      client.setQueryData(key, { status: 200, data: { data: event } })
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async (_url, init) =>
        init?.method === "DELETE"
          ? status === 204
            ? new Response(null, { status })
            : status === 502
              ? new Response("<private proxy>", { status })
              : Response.json({ detail: "Deletion unavailable" }, { status })
          : Response.json({
              data: [event],
              meta: { page: 1, limit: 24, total: 1 },
            })
      )
    )
    render(
      <QueryClientProvider client={client}>
        <EventWorkspace selection={{}} onSelect={vi.fn()} />
      </QueryClientProvider>
    )
    await user.click(
      await screen.findByRole("button", { name: "Delete Round 1" })
    )
    await user.click(screen.getByRole("button", { name: "Delete Round" }))
    if (status !== 204)
      expect(await screen.findByRole("alert")).toHaveProperty(
        "textContent",
        status === 502
          ? "Could not delete this record."
          : "Deletion unavailable"
      )
    await vi.waitFor(() => {
      for (const key of [...filteredKeys, detailKey])
        expect(client.getQueryState(key)?.isInvalidated).toBe(invalidated)
    })
    for (const key of [otherList, otherDetail])
      expect(client.getQueryState(key)?.isInvalidated).toBe(false)
    client.clear()
  }
)

it("lets first-player and result chips select one option or none", async () => {
  const user = userEvent.setup()
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async () => Response.json({ data: event }))
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <EventWorkspace
        selection={{ eventId: event.id, roundId: "round-1" }}
        onSelect={vi.fn()}
      />
    </QueryClientProvider>
  )
  const me = await screen.findByRole("button", { name: "Me" })
  const opponent = screen.getByRole("button", { name: "Opponent" })
  const win = screen.getByRole("button", { name: "Win" })
  const loss = screen.getByRole("button", { name: "Loss" })
  expect(me.getAttribute("aria-pressed")).toBe("false")
  expect(opponent.getAttribute("aria-pressed")).toBe("false")
  await user.click(me)
  expect(me.getAttribute("aria-pressed")).toBe("true")
  await user.keyboard("{ArrowRight} ")
  expect(opponent.getAttribute("aria-pressed")).toBe("true")
  expect(me.getAttribute("aria-pressed")).toBe("false")
  await user.click(opponent)
  expect(opponent.getAttribute("aria-pressed")).toBe("false")
  await user.click(win)
  await user.click(loss)
  expect(win.getAttribute("aria-pressed")).toBe("false")
  expect(loss.getAttribute("aria-pressed")).toBe("true")
  await user.click(loss)
  expect(loss.getAttribute("aria-pressed")).toBe("false")
  expect(screen.getByText("Unknown", { exact: true })).toBeTruthy()
  expect(
    screen.getAllByText("In Progress", { exact: true }).length
  ).toBeGreaterThan(0)
  client.clear()
})
