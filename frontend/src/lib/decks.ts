import { useSyncExternalStore } from "react"
import { useQuery, useInfiniteQuery } from "@tanstack/react-query"
import {
  getDeck,
  listDecks,
  searchDeckKeyPokemon,
} from "@/generated/endpoints/decks/decks"
import type { CardSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { infinitePages, mergePages } from "@/lib/infinite-pages"
import { readInSession } from "@/lib/session"

export function useDeckSessionVersion() {
  return useSyncExternalStore(
    clerkAuth.subscribeSession,
    clerkAuth.currentSessionVersion,
    clerkAuth.currentSessionVersion
  )
}

export function useDecks(page = 1) {
  const version = useDeckSessionVersion()
  return useQuery({
    queryKey: ["decks", version, "list", page],
    queryFn: ({ signal }) =>
      readInSession(version, clerkAuth.currentSessionVersion, () =>
        listDecks({ page, limit: 24 }, { signal })
      ),
  })
}

export function useDeck(id: string) {
  const version = useDeckSessionVersion()
  return useQuery({
    queryKey: ["decks", version, id],
    queryFn: ({ signal }) =>
      readInSession(version, clerkAuth.currentSessionVersion, () =>
        getDeck(id, { signal })
      ),
  })
}

export function useKeyPokemon(search: string) {
  return useInfiniteQuery({
    queryKey: ["infinite", "deck-pokemon", search],
    ...infinitePages(
      (page, signal) =>
        searchDeckKeyPokemon({ search, page, limit: 60 }, { signal }),
      "Could not search Key Pokémon."
    ),
    select: (data) => {
      const { rows, total } = mergePages(
        data.pages,
        (card: CardSummary) => card.name
      )
      return { cards: rows, total }
    },
    staleTime: 60_000,
  })
}
