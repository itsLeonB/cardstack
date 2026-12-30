import { useQuery } from "@tanstack/react-query"
import { getEvent, listEvents } from "@/generated/endpoints/events/events"
import { clerkAuth } from "@/lib/clerk-auth"
import { useDeckSessionVersion } from "@/lib/decks"
import { readInSession } from "@/lib/session"

export function useEvents(page: number) {
  const version = useDeckSessionVersion()
  return useQuery({
    queryKey: ["events", version, page],
    queryFn: ({ signal }) =>
      readInSession(version, clerkAuth.currentSessionVersion, () =>
        listEvents({ page, limit: 24 }, { signal })
      ),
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
