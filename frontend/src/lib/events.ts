import { useInfiniteQuery, useQuery } from "@tanstack/react-query"
import { getEvent, listEvents } from "@/generated/endpoints/events/events"
import { clerkAuth } from "@/lib/clerk-auth"
import { useDeckSessionVersion } from "@/lib/decks"
import { readInSession } from "@/lib/session"
import { infinitePages, mergePages } from "@/lib/infinite-pages"

export class PlayDeletionError extends Error {}

export function useInfiniteEvents(
  filters: { deckId?: string; status?: "in_progress" | "finished" } = {}
) {
  const version = useDeckSessionVersion()
  return useInfiniteQuery({
    queryKey: ["infinite", "events", version, filters],
    ...infinitePages(
      (page, signal) =>
        readInSession(version, clerkAuth.currentSessionVersion, () =>
          listEvents({ ...filters, page, limit: 24 }, { signal })
        ),
      "Could not load your Events."
    ),
    retry: false,
    select: (data) => {
      const { rows, total } = mergePages(data.pages, (event) => event.id)
      return { events: rows, total }
    },
  })
}

export function useEvent(id: string) {
  const version = useDeckSessionVersion()
  return useQuery({
    queryKey: ["event", version, id],
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    queryFn: ({ signal }) =>
      readInSession(version, clerkAuth.currentSessionVersion, () =>
        getEvent(id, { signal })
      ),
  })
}
