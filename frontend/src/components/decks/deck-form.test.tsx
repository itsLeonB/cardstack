import {
  cleanup,
  fireEvent,
  render,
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
import type { DeckSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { DeckForm } from "./deck-form"

const exampleDeck: DeckSummary = {
  id: "deck-1",
  archived: false,
  nameOverride: "",
  displayName: "Dragapult ex",
  keyPokemon: [
    {
      name: "Dragapult ex",
      card: {
        id: "card-1",
        name: "Dragapult ex",
        category: "Pokémon",
        localId: "001",
        illustrator: "",
        imageUrl: "",
        tags: [],
        rarity: { id: "rarity-1", code: "RR", name: "Double Rare" },
        expansionSet: { id: "set-1", code: "SET", name: "Set", imageUrl: "" },
      },
    },
  ],
}

async function renderForm(deck?: DeckSummary) {
  const requests: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (_url, init) => {
      if (init?.method === "POST" || init?.method === "PUT") {
        requests.push(JSON.parse(String(init.body)))
        return Response.json(
          { data: exampleDeck },
          { status: deck ? 200 : 201 }
        )
      }
      return Response.json({
        data: [exampleDeck.keyPokemon![0].card],
        meta: { total: 1, page: 1, limit: 24 },
      })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRoute({ component: () => <Outlet /> })
  const formRoute = createRoute({
    getParentRoute: () => root,
    path: "/form",
    component: () => <DeckForm deck={deck} />,
  })
  const list = createRoute({
    getParentRoute: () => root,
    path: "/decks",
    component: () => <p>Saved Decks</p>,
  })
  const router = createRouter({
    routeTree: root.addChildren([formRoute, list]),
    history: createMemoryHistory({ initialEntries: ["/form"] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await screen.findByLabelText("Deck name (optional)")
  return { requests, client, user: userEvent.setup() }
}

it("validates a new Deck on blur and submit, then saves the corrected selection and trimmed name", async () => {
  const { requests, client, user } = await renderForm()
  const search = screen.getByRole("searchbox", { name: "Search Key Pokémon" })
  expect(screen.queryByRole("alert")).toBeNull()
  await user.click(search)
  await user.tab()
  expect(
    await screen.findByText("Choose at least one Key Pokémon.")
  ).toBeTruthy()
  expect(search.getAttribute("aria-invalid")).toBe("true")
  expect(search.getAttribute("aria-describedby")).toContain(
    "deck-pokemon-error"
  )
  await user.click(screen.getByRole("button", { name: "Create Deck" }))
  expect(search).toBe(document.activeElement)
  expect(requests).toEqual([])
  await user.click(
    await screen.findByRole("button", { name: "Select Dragapult ex" })
  )
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
  await user.type(
    screen.getByLabelText("Deck name (optional)"),
    "  League build  "
  )
  await user.click(screen.getByRole("button", { name: "Create Deck" }))
  await screen.findByText("Saved Decks")
  expect(requests).toEqual([
    { nameOverride: "League build", keyPokemonCardIds: ["card-1"] },
  ])
  client.clear()
})

it("validates untouched unavailable identities even after name blur fails, then saves corrections", async () => {
  const { requests, client, user } = await renderForm({
    ...exampleDeck,
    keyPokemon: [{ name: "Retired Pokémon", card: null }],
  })
  const name = screen.getByLabelText("Deck name (optional)")
  fireEvent.change(name, { target: { value: "x".repeat(201) } })
  expect(screen.queryByRole("alert")).toBeNull()
  fireEvent.blur(name)
  await waitFor(() => expect(name.getAttribute("aria-invalid")).toBe("true"))
  expect(name.getAttribute("aria-describedby")).toContain("deck-name-error")
  await user.click(screen.getByRole("button", { name: "Save changes" }))
  expect(
    await screen.findByText(
      /A selected Pokémon is no longer in the published catalog/
    )
  ).toBeTruthy()
  expect(requests).toEqual([])
  fireEvent.change(name, { target: { value: "  Revised  " } })
  await waitFor(() => expect(name.getAttribute("aria-invalid")).toBe("false"))
  await user.click(
    screen.getByRole("button", { name: "Remove Retired Pokémon" })
  )
  expect(
    await screen.findByText("Choose at least one Key Pokémon.")
  ).toBeTruthy()
  await user.click(
    await screen.findByRole("button", { name: "Select Dragapult ex" })
  )
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
  await user.click(screen.getByRole("button", { name: "Save changes" }))
  await screen.findByText("Saved Decks")
  expect(requests).toEqual([
    { nameOverride: "Revised", keyPokemonCardIds: ["card-1"] },
  ])
  client.clear()
})

it("keeps a rejected save inline once and permits correction and resubmission", async () => {
  const { client, user } = await renderForm(exampleDeck)
  await screen.findByRole("button", { name: "Selected Dragapult ex" })
  vi.mocked(fetch).mockImplementationOnce(async () =>
    Response.json(
      { detail: "That Pokémon is no longer available." },
      { status: 422 }
    )
  )
  await user.click(screen.getByRole("button", { name: "Save changes" }))
  const error = await screen.findByRole("alert")
  expect(error.textContent).toBe("That Pokémon is no longer available.")
  await user.type(screen.getByLabelText("Deck name (optional)"), "Corrected")
  expect(screen.queryByRole("alert")).toBeNull()
  await user.click(screen.getByRole("button", { name: "Save changes" }))
  await screen.findByText("Saved Decks")
  client.clear()
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it("stores saved detail data and invalidates the real Deck list key before returning to it", async () => {
  const deck = exampleDeck
  const saved = {
    ...deck,
    nameOverride: "League build",
    displayName: "League build",
  }
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (_url, init) =>
      init?.method === "PUT"
        ? Response.json({ data: saved })
        : Response.json({ data: [], meta: { total: 0, page: 1, limit: 60 } })
    )
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const version = clerkAuth.currentSessionVersion()
  const listKey = ["decks", version, "list", 1]
  const secondPageKey = ["decks", version, "list", 2]
  const detailKey = ["decks", version, deck.id]
  const initial = { status: 200, data: { data: deck }, headers: new Headers() }
  client.setQueryData(listKey, { ...initial, data: { data: [deck] } })
  client.setQueryData(secondPageKey, { ...initial, data: { data: [deck] } })
  client.setQueryData(detailKey, initial)
  const root = createRootRoute({ component: () => <Outlet /> })
  const edit = createRoute({
    getParentRoute: () => root,
    path: "/decks/$deckId/edit",
    component: () => <DeckForm deck={deck} />,
  })
  const list = createRoute({
    getParentRoute: () => root,
    path: "/decks",
    component: () => <p>Saved Decks</p>,
  })
  const router = createRouter({
    routeTree: root.addChildren([edit, list]),
    history: createMemoryHistory({ initialEntries: ["/decks/deck-1/edit"] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.type(
    await screen.findByLabelText("Deck name (optional)"),
    "League build"
  )
  await user.click(screen.getByRole("button", { name: "Save changes" }))
  await screen.findByText("Saved Decks")
  expect(client.getQueryState(listKey)?.isInvalidated).toBe(true)
  expect(client.getQueryState(secondPageKey)?.isInvalidated).toBe(true)
  await waitFor(() =>
    expect(client.getQueryData(detailKey)).toMatchObject({
      status: 200,
      data: { data: saved },
    })
  )
  client.clear()
})
