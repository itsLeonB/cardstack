import { useEffect, useState } from "react"
import { createFileRoute } from "@tanstack/react-router"
import { MatchForm } from "@/components/matches/match-form"
import { FieldError } from "@/components/ui/field"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { errorDetail } from "@/lib/collections"
import { formatReleaseDate } from "@/lib/date"
import { matchResults, usePlayedMatch } from "@/lib/played-matches"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/matches/$matchId")({
  head: () => pageHead("Match"),
  component: MatchPage,
})

function MatchPage() {
  const { matchId } = Route.useParams()
  const query = usePlayedMatch(matchId)
  const [loadedId, setLoadedId] = useState<string | null>(null)
  useEffect(() => {
    if (query.isSuccess && query.isFetchedAfterMount) setLoadedId(matchId)
  }, [matchId, query.isSuccess, query.isFetchedAfterMount])
  const error = errorDetail(query.data, "Could not load this Match.")
  if (loadedId !== matchId && query.fetchStatus === "paused")
    return <p role="status">Reconnect to load this Match before editing.</p>
  if (query.isPending || (loadedId !== matchId && !query.isError && !error))
    return <Skeleton className="h-72" aria-label="Loading Match" />
  if (query.isError || error || query.data?.status !== 200)
    return (
      <div className="flex flex-col items-start gap-3">
        <FieldError>{error ?? "Could not load this Match."}</FieldError>
        <Button variant="outline" onClick={() => void query.refetch()}>
          Retry Match
        </Button>
      </div>
    )
  const match = query.data.data.data
  if (match.status === "in_progress")
    return <MatchForm key={match.id} match={match} />
  return (
    <article className="flex min-w-0 flex-col gap-6">
      <div className="flex flex-col gap-2">
        <p className="text-sm font-medium">Finished</p>
        <h2 className="text-2xl font-semibold">
          {matchResults.find((item) => item.value === match.result)?.label}
        </h2>
        <p className="text-sm text-muted-foreground">
          This Match is read-only.
        </p>
      </div>
      <dl className="grid min-w-0 gap-6">
        <div>
          <dt className="text-sm text-muted-foreground">Your recorded Deck</dt>
          <dd className="font-medium break-words">{match.deck.displayName}</dd>
          {match.deck.nameOverride && (
            <dd className="text-sm break-words text-muted-foreground">
              {match.deck.keyPokemon?.join(" / ")}
            </dd>
          )}
        </div>
        <div>
          <dt className="text-sm text-muted-foreground">Opponent Deck</dt>
          <dd className="font-medium break-words">
            {match.opponentDisplayName || "Unknown Key Pokémon"}
          </dd>
          {match.opponentNameOverride && (
            <dd className="text-sm break-words text-muted-foreground">
              {match.opponentKeyPokemon?.join(" / ") || "Unknown Key Pokémon"}
            </dd>
          )}
        </div>
        <div>
          <dt className="text-sm text-muted-foreground">Played date</dt>
          <dd>
            <time dateTime={match.playedDate}>
              {formatReleaseDate(match.playedDate)}
            </time>
          </dd>
        </div>
        {match.eventName && (
          <div>
            <dt className="text-sm text-muted-foreground">Event</dt>
            <dd className="break-words">{match.eventName}</dd>
          </div>
        )}
        <div>
          <dt className="text-sm text-muted-foreground">Who went first</dt>
          <dd>
            {match.firstPlayer === "owner"
              ? "You"
              : match.firstPlayer === "opponent"
                ? "Opponent"
                : "Unknown"}
          </dd>
        </div>
        {match.notes && (
          <div>
            <dt className="text-sm text-muted-foreground">Notes</dt>
            <dd className="break-words whitespace-pre-wrap">{match.notes}</dd>
          </div>
        )}
      </dl>
    </article>
  )
}
