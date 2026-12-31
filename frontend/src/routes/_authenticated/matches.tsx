import { useEffect, useState } from "react"
import { z } from "zod"
import {
  createFileRoute,
  Link,
  Outlet,
  useLocation,
} from "@tanstack/react-router"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { Button, buttonVariants } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ResultBadge } from "@/components/matches/round-form"
import { errorDetail } from "@/lib/collections"
import { formatReleaseDate } from "@/lib/date"
import { useDeckSessionVersion } from "@/lib/decks"
import { usePlayedMatches } from "@/lib/played-matches"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/matches")({
  head: () => pageHead("Matches"),
  component: MatchesLayout,
  validateSearch: z.object({
    newEvent: z.boolean().optional().catch(undefined),
    eventId: z.string().optional().catch(undefined),
    roundId: z.string().optional().catch(undefined),
    editEvent: z.boolean().optional().catch(undefined),
    deckId: z.uuid().optional().catch(undefined),
    status: z.enum(["in_progress", "finished"]).optional().catch(undefined),
  }).parse,
})

function MatchesLayout() {
  const version = useDeckSessionVersion()
  return <MatchesWorkspace key={version} />
}

function MatchesWorkspace() {
  const pathname = useLocation({ select: (location) => location.pathname })
  const legacy = pathname !== "/matches" && pathname !== "/matches/"
  const [historyOpen, setHistoryOpen] = useState(false)
  return (
    <PageContainer variant="wide">
      <PageHeader
        title="Matches"
        description="Record started games in BO1 or BO3 Rounds, grouped by Event. Each Event keeps its date and saved Deck."
        actions={
          <Link
            from={Route.fullPath}
            to="/matches"
            search={({ deckId, status }) => ({
              deckId,
              status,
              newEvent: true,
            })}
            className={buttonVariants()}
          >
            New Event
          </Link>
        }
      />
      {legacy && (
        <Link
          to="/matches"
          className="mb-6 inline-block text-sm text-foreground underline underline-offset-4"
        >
          Back to Events
        </Link>
      )}
      <Outlet />
      <details
        className="mt-10 min-w-0 border-t pt-4"
        open={historyOpen}
        onToggle={(event) => setHistoryOpen(event.currentTarget.open)}
      >
        <summary className="cursor-pointer rounded-sm py-2 font-medium outline-offset-4 focus-visible:outline-2 focus-visible:outline-ring">
          Earlier standalone Matches
        </summary>
        {historyOpen && <LegacyMatchesHistory />}
      </details>
    </PageContainer>
  )
}

function LegacyMatchesHistory() {
  const [page, setPage] = useState(1)
  const query = usePlayedMatches(page)
  const meta = query.data?.status === 200 ? query.data.data.meta : undefined
  const lastPage = meta ? Math.max(1, Math.ceil(meta.total / meta.limit)) : 1
  const matches = query.data?.status === 200 ? (query.data.data.data ?? []) : []
  const error = errorDetail(query.data, "Could not load your Matches.")
  useEffect(() => {
    if (meta && page > lastPage) setPage(lastPage)
  }, [meta, page, lastPage])
  return (
    <section
      aria-label="Standalone Match history"
      className="flex min-w-0 flex-col items-start gap-4 pt-4"
    >
      <p className="text-sm text-muted-foreground">
        These records stay separate from Events. Open one to review it or resume
        an In Progress Match.
      </p>
      {query.isPending && <Skeleton className="h-28 w-full" />}
      {(query.isError || error) && (
        <>
          <p role="alert">{error ?? "Could not reach the backend."}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            Retry Matches
          </Button>
        </>
      )}
      {!query.isPending && !query.isError && !error && matches.length === 0 && (
        <p className="text-sm">No standalone Matches.</p>
      )}
      <ul className="flex w-full min-w-0 flex-col divide-y">
        {matches.map((match) => (
          <li
            key={match.id}
            className="flex min-w-0 flex-wrap items-center justify-between gap-3 py-3"
          >
            <Link
              to="/matches/$matchId"
              params={{ matchId: match.id }}
              className="min-w-0 rounded-sm text-foreground underline underline-offset-4 outline-offset-4 focus-visible:outline-2 focus-visible:outline-ring"
            >
              <span className="break-words">
                {match.deck.displayName} vs{" "}
                {match.opponentDisplayName || "Unknown Key Pokémon"}
              </span>
              <span className="ml-2 text-sm">
                {formatReleaseDate(match.playedDate)}
              </span>
            </Link>
            <ResultBadge
              result={match.status === "finished" ? match.result : undefined}
            />
          </li>
        ))}
      </ul>
      {(page > 1 || lastPage > 1) && (
        <nav
          aria-label="Match pages"
          className="flex flex-wrap items-center gap-3"
        >
          <Button
            variant="outline"
            disabled={page === 1 || query.isFetching}
            onClick={() => setPage((current) => current - 1)}
          >
            Previous
          </Button>
          <p role="status" className="text-sm">
            Page {page} of {lastPage}
          </p>
          <Button
            variant="outline"
            disabled={page >= lastPage || query.isFetching}
            onClick={() => setPage((current) => current + 1)}
          >
            Next
          </Button>
        </nav>
      )}
    </section>
  )
}
