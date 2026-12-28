import { useEffect, useState } from "react"
import {
  createFileRoute,
  Link,
  Outlet,
  useLocation,
} from "@tanstack/react-router"
import { cn } from "cn"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { Badge } from "@/components/ui/badge"
import { Button, buttonVariants } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import { matchResults, usePlayedMatches } from "@/lib/played-matches"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/matches")({
  head: () => pageHead("Matches"),
  component: MatchesLayout,
})

function MatchesLayout() {
  const version = useDeckSessionVersion()
  return <MatchesWorkspace key={version} />
}

function MatchesWorkspace() {
  const [page, setPage] = useState(1)
  const pathname = useLocation({ select: (location) => location.pathname })
  const editing = pathname !== "/matches" && pathname !== "/matches/"
  const query = usePlayedMatches(page)
  const meta = query.data?.status === 200 ? query.data.data.meta : undefined
  const lastPage = meta
    ? Math.max(1, Math.ceil(meta.total / meta.limit))
    : undefined
  const matches = query.data?.status === 200 ? (query.data.data.data ?? []) : []
  const error = errorDetail(query.data, "Could not load your Matches.")
  useEffect(() => {
    if (lastPage !== undefined && page > lastPage) setPage(lastPage)
  }, [lastPage, page])

  return (
    <PageContainer variant="wide">
      <PageHeader
        title="Matches"
        description="One played game, one private record. Save now; finish when the result is known."
        actions={
          <Link to="/matches/new" className={buttonVariants()}>
            New Match
          </Link>
        }
      />
      <div className="grid min-w-0 gap-8 lg:grid-cols-[minmax(15rem,1fr)_minmax(0,2fr)] lg:gap-10">
        <section
          aria-label="Match history"
          className={cn(
            "min-w-0 flex-col gap-4",
            editing ? "hidden lg:flex" : "flex"
          )}
        >
          <h2 className="text-lg font-medium">History</h2>
          {query.isPending && (
            <div
              aria-busy="true"
              aria-label="Loading Matches"
              className="flex flex-col gap-3"
            >
              <Skeleton className="h-28" />
              <Skeleton className="h-28" />
            </div>
          )}
          {(query.isError || error) && (
            <div className="flex flex-col items-start gap-3">
              <p role="alert">{error ?? "Could not reach the backend."}</p>
              <Button variant="outline" onClick={() => void query.refetch()}>
                Retry Matches
              </Button>
            </div>
          )}
          {!query.isPending &&
            !query.isError &&
            !error &&
            (matches.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No Matches yet. Select New Match to record a game you played.
              </p>
            ) : (
              <ul className="flex flex-col gap-3">
                {matches.map((match) => (
                  <li
                    key={match.id}
                    className="relative flex min-w-0 flex-col gap-3 rounded-xl border p-4 hover:bg-muted/50 has-[[aria-current=page]]:bg-muted"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <time
                        dateTime={match.playedDate}
                        className="text-sm tabular-nums"
                      >
                        {match.playedDate}
                      </time>
                      <Badge variant="secondary">
                        {match.status === "finished"
                          ? "Finished"
                          : "In Progress"}
                      </Badge>
                    </div>
                    <h3 className="font-medium break-words">
                      <Link
                        to="/matches/$matchId"
                        params={{ matchId: match.id }}
                        className="outline-none after:absolute after:inset-0 after:rounded-xl focus-visible:after:ring-3 focus-visible:after:ring-ring/50"
                      >
                        {match.deck.displayName}{" "}
                        <span className="font-normal">vs</span>{" "}
                        {match.opponentDisplayName || "Unknown Key Pokémon"}
                      </Link>
                    </h3>
                    {match.eventName && (
                      <p className="text-sm break-words text-muted-foreground">
                        {match.eventName}
                      </p>
                    )}
                    {match.status === "finished" && (
                      <p className="text-sm font-medium">
                        {
                          matchResults.find(
                            (item) => item.value === match.result
                          )?.label
                        }
                      </p>
                    )}
                  </li>
                ))}
              </ul>
            ))}
          {(page > 1 || (lastPage !== undefined && lastPage > 1)) && (
            <nav
              aria-label="Match pages"
              className="flex flex-wrap items-center justify-between gap-2"
            >
              <Button
                variant="outline"
                disabled={page === 1 || query.isFetching}
                onClick={() => setPage((current) => current - 1)}
              >
                Previous
              </Button>
              <p role="status" className="text-sm">
                Page {page}
                {lastPage !== undefined && ` of ${lastPage}`}
              </p>
              <Button
                variant="outline"
                disabled={
                  lastPage === undefined || page >= lastPage || query.isFetching
                }
                onClick={() => setPage((current) => current + 1)}
              >
                Next
              </Button>
            </nav>
          )}
        </section>
        <div
          className={cn(
            "min-w-0 lg:border-l lg:pl-10",
            !editing && "hidden lg:block"
          )}
        >
          {editing && (
            <Link
              to="/matches"
              className="mb-6 inline-block text-sm text-foreground underline underline-offset-4 lg:hidden"
            >
              Back to Matches
            </Link>
          )}
          <Outlet />
        </div>
      </div>
    </PageContainer>
  )
}
