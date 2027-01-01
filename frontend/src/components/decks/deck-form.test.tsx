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
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { DeckSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { DeckForm } from "./deck-form"
import { stubGridLayout } from "@/test-grid-layout"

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

beforeEach(() => {
  stubGridLayout()
})

async function renderForm(
  deck?: DeckSummary,
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  saved = exampleDeck
) {
  const requests: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (url, init) => {
      const path = new URL(String(url), "http://localhost").pathname
      if (init?.method === "POST" || init?.method === "PUT") {
        expect(init.method).toBe(deck ? "PUT" : "POST")
        expect(path).toBe(deck ? `/decks/${deck.id}` : "/decks")
        requests.push(JSON.parse(String(init.body)))
        return Response.json({ data: saved }, { status: deck ? 200 : 201 })
      }
      expect(path).toBe("/decks/key-pokemon")
      expect(init?.method ?? "GET").toBe("GET")
      await new Promise((resolve) => setTimeout(resolve, 1))
      return Response.json({
        data: [exampleDeck.keyPokemon![0].card],
        meta: { total: 1, page: 1, limit: 24 },
      })
    })
  )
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

it("does not insert a validation error above Select while the first pick is pressed", async () => {
  const { user } = await renderForm()
  await user.click(
    screen.getByRole("searchbox", { name: "Search Key Pokémon" })
  )
  const select = await screen.findByRole("button", {
    name: "Select Dragapult ex",
  })
  await user.pointer({ target: select, keys: "[MouseLeft>]" })
  expect(screen.queryByRole("alert")).toBeNull()
  await user.pointer({ target: select, keys: "[/MouseLeft]" })
  screen.getByRole("button", { name: "Remove Dragapult ex" })
})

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
  expect(
    screen.getByRole("searchbox", {
      description: "Choose at least one Key Pokémon.",
    })
  ).toBe(search)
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
  expect(
    screen.getByRole("textbox", {
      name: "Deck name (optional)",
      description: /Leave blank to use the Key Pokémon names\..*200/s,
    })
  ).toBe(name)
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
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it("stores saved detail data and invalidates the real Deck list key before returning to it", async () => {
  const deck = exampleDeck
  const saved = {
    ...deck,
    nameOverride: "League build",
    displayName: "League build",
  }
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
  const { user } = await renderForm(deck, client, saved)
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
