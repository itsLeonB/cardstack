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
import type { DeckSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { DeckForm } from "./deck-form"

afterEach(() => vi.unstubAllGlobals())

it("stores saved detail data and invalidates the real Deck list key before returning to it", async () => {
  const deck: DeckSummary = {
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
