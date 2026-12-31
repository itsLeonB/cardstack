import { cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { afterEach, expect, it, vi } from "vitest"
import { clerkAuth } from "@/lib/clerk-auth"
import { DeckActions } from "./deck-actions"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it.each([
  { action: "Archive", archived: false },
  { action: "Restore", archived: true },
  { action: "Delete", archived: false },
])(
  "refreshes Deck data and removes stale choices after $action",
  async ({ action, archived }) => {
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>(async () => new Response(null, { status: 204 }))
    )
    const client = new QueryClient()
    const version = clerkAuth.currentSessionVersion()
    const refreshed = [
      ["decks", version, "list", 1],
      ["decks", version, "list", 2],
      ["decks", version, "deck-1"],
    ]
    const choices = [
      ["decks", version, "choices", false],
      ["decks", version, "choices", true],
    ]
    const otherSession = ["decks", version + 1, "choices", false]
    for (const key of [...refreshed, ...choices, otherSession])
      client.setQueryData(key, { saved: true })
    render(
      <QueryClientProvider client={client}>
        <DeckActions
          deck={{
            id: "deck-1",
            archived,
            nameOverride: "",
            displayName: "Budew",
            keyPokemon: [],
          }}
        />
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await user.click(screen.getByRole("button", { name: action }))
    if (action === "Delete")
      await user.click(screen.getByRole("button", { name: "Delete Deck" }))
    await waitFor(() => {
      for (const key of refreshed)
        expect(client.getQueryState(key)?.isInvalidated).toBe(true)
      for (const key of choices)
        expect(client.getQueryState(key)).toBeUndefined()
    })
    expect(client.getQueryData(otherSession)).toEqual({ saved: true })
    expect(client.getQueryState(otherSession)?.isInvalidated).toBe(false)
    client.clear()
  }
)
