import { useInfiniteQuery, useQuery } from "@tanstack/react-query"
import type { finishPlayedMatch } from "@/generated/endpoints/matches/matches"
import { listDecks } from "@/generated/endpoints/decks/decks"
import {
  getPlayedMatch,
  listPlayedMatches,
} from "@/generated/endpoints/matches/matches"
import { clerkAuth } from "@/lib/clerk-auth"
import { useDeckSessionVersion } from "@/lib/decks"
import { readInSession } from "@/lib/session"

export const playedMatchKeys = {
  history: (version: number) => ["played-matches", version, "list"] as const,
  page: (version: number, page: number) =>
    [...playedMatchKeys.history(version), page] as const,
  detail: (version: number, id: string) =>
    ["played-matches", version, id] as const,
}

export const matchResults: {
  value: Parameters<typeof finishPlayedMatch>[1]["result"]
  label: string
}[] = [
  { value: "win", label: "Win" },
  { value: "loss", label: "Loss" },
  { value: "double_loss", label: "Double Loss" },
]

export function usePlayedMatches(page: number) {
  const version = useDeckSessionVersion()
  return useQuery({
    queryKey: playedMatchKeys.page(version, page),
    queryFn: ({ signal }) =>
      readInSession(version, clerkAuth.currentSessionVersion, () =>
        listPlayedMatches({ page, limit: 24 }, { signal })
      ),
  })
}

export function usePlayedMatch(id: string) {
  const version = useDeckSessionVersion()
  return useQuery({
    queryKey: playedMatchKeys.detail(version, id),
    // Background failures must not replace the editor and discard its draft.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    queryFn: ({ signal }) =>
      readInSession(version, clerkAuth.currentSessionVersion, () =>
        getPlayedMatch(id, { signal })
      ),
  })
}

export function useMatchDeckChoices(includeArchived = false) {
  const version = useDeckSessionVersion()
  return useInfiniteQuery({
    queryKey: ["decks", version, "choices", includeArchived],
    initialPageParam: 1,
    queryFn: ({ pageParam, signal }) =>
      readInSession(version, clerkAuth.currentSessionVersion, () =>
        listDecks({ page: pageParam, limit: 100, includeArchived }, { signal })
      ),
    getNextPageParam: (last) =>
      last.status === 200 &&
      last.data.meta.page * last.data.meta.limit < last.data.meta.total
        ? last.data.meta.page + 1
        : undefined,
  })
}
