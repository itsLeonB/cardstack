import { useRef } from "react"
import { useQueries } from "@tanstack/react-query"
import { getSearchCatalogCardsQueryOptions } from "@/generated/endpoints/catalog/catalog"
import type { CardSummary } from "@/generated/models"

// The catalog's `cardId` filter takes at most 100 ids per request.
export const MAX_CARD_IDS_PER_REQUEST = 100

export function chunked(ids: string[]) {
  const chunks: string[][] = []
  for (let i = 0; i < ids.length; i += MAX_CARD_IDS_PER_REQUEST)
    chunks.push(ids.slice(i, i + MAX_CARD_IDS_PER_REQUEST))
  return chunks
}

/**
 * Resolves card ids to cards. `seen` holds the cards the matcher has returned
 * this visit, so a new row never flashes empty while the lookup runs.
 * `missing` says why a card is still absent: `loading`, `unavailable` (every
 * lookup answered 200 without it) or `failed` (a lookup answered non-200; the
 * generated client does not throw, so only the status tells). `retry` re-asks
 * the lookups that did not answer 200.
 */
export function useDraftCards(
  cardIds: string[],
  seen: Map<string, CardSummary>
) {
  // Sorted, so a quantity edit or a re-order keeps the same cache entry.
  // Every card answered so far. A changed id set is a new query with no data
  // yet (even a kept-previous-data option does not carry across a key change
  // in `useQueries`), so rows already read stay readable from here. Only ever
  // grows, so filling it during render is safe to repeat.
  const loaded = useRef(new Map<string, CardSummary>())
  const ids = [...new Set(cardIds)].sort()
  const results = useQueries({
    queries: chunked(ids).map((cardId) =>
      getSearchCatalogCardsQueryOptions({
        cardId,
        limit: MAX_CARD_IDS_PER_REQUEST,
      })
    ),
  })
  for (const result of results) {
    if (result.data?.status === 200) {
      for (const card of result.data.data.data ?? [])
        loaded.current.set(card.id, card)
    }
  }
  // A batch cannot link a retired ID to its replacement; resolve only those missing IDs alone.
  const unresolved = chunked(ids).flatMap((chunk, index) => {
    const response = results[index].data
    return response?.status === 200
      ? chunk.filter(
          (id) => !(response.data.data ?? []).some((card) => card.id === id)
        )
      : []
  })
  const resolved = useQueries({
    queries: unresolved.map((id) =>
      getSearchCatalogCardsQueryOptions({ cardId: [id], limit: 1 })
    ),
  })
  resolved.forEach((result, index) => {
    if (result.data?.status === 200) {
      const card = result.data.data.data?.[0]
      if (card) loaded.current.set(unresolved[index], card)
    }
  })
  const cards = new Map([...seen, ...loaded.current])
  const lookups = [...results, ...resolved]
  const failed = lookups.filter((r) => !r.isPending && r.data?.status !== 200)
  const missing: Missing = lookups.some((r) => r.isPending)
    ? "loading"
    : failed.length > 0
      ? "failed"
      : "unavailable"
  const retry = () => failed.forEach((r) => void r.refetch())
  return { cards, missing, retry }
}

export type Missing = "loading" | "unavailable" | "failed"

export const MISSING_NAME = {
  loading: "Loading…",
  unavailable: "Card unavailable",
  failed: "Could not load card",
} satisfies Record<Missing, string>
