import { useEffect, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { cn } from "cn"
import { EventForm } from "@/components/matches/event-form"
import { ResultBadge, RoundForm } from "@/components/matches/round-form"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { EventSummary } from "@/generated/models"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import { useEvent, useEvents } from "@/lib/events"

export interface EventSelection {
  newEvent?: boolean
  eventId?: string
  roundId?: string
}

export function EventWorkspace({
  selection,
  onSelect,
}: {
  selection: EventSelection
  onSelect: (selection: EventSelection) => void
}) {
  const [page, setPage] = useState(1)
  const [notice, setNotice] = useState("")
  const version = useDeckSessionVersion()
  const client = useQueryClient()
  const query = useEvents(page)
  const editing = Boolean(selection.newEvent || selection.eventId)
  const events = query.data?.status === 200 ? (query.data.data.data ?? []) : []
  const meta = query.data?.status === 200 ? query.data.data.meta : undefined
  const lastPage = meta ? Math.max(1, Math.ceil(meta.total / meta.limit)) : 1
  const error = errorDetail(query.data, "Could not load your Events.")
  useEffect(() => {
    if (page > lastPage && meta) setPage(lastPage)
  }, [page, lastPage, meta])

  function saved(warning: string) {
    setNotice(warning || "Saved.")
    void client.invalidateQueries({ queryKey: ["events", version] })
    void client.invalidateQueries({ queryKey: ["event", version] })
    onSelect({})
  }

  return (
    <div
      className={cn(
        "grid min-w-0 gap-8",
        editing && "lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] lg:gap-10"
      )}
    >
      <section
        aria-label="Events"
        className={cn(
          "min-w-0 flex-col gap-4",
          editing ? "hidden lg:flex" : "flex"
        )}
      >
        {notice && (
          <p role="status" className="text-sm">
            {notice}
          </p>
        )}
        {query.isPending && (
          <div
            aria-busy="true"
            aria-label="Loading Events"
            className="flex flex-col gap-3"
          >
            <Skeleton className="h-28" />
            <Skeleton className="h-28" />
          </div>
        )}
        {(query.isError || error) && (
          <>
            <p role="alert">{error ?? "Could not reach the backend."}</p>
            <Button variant="outline" onClick={() => void query.refetch()}>
              Retry Events
            </Button>
          </>
        )}
        {!query.isPending &&
          !query.isError &&
          !error &&
          events.length === 0 && (
            <p className="text-sm text-muted-foreground">
              No Events yet. Select New Event to choose a date and Deck. Add
              Rounds after a game starts.
            </p>
          )}
        {events.map((event, index) => (
          <EventGroup
            key={event.id}
            event={event}
            initiallyOpen={index === 0}
            onSelect={onSelect}
          />
        ))}
        {(page > 1 || lastPage > 1) && (
          <nav
            aria-label="Event pages"
            className="flex flex-wrap items-center justify-between gap-3"
          >
            <Button
              variant="outline"
              disabled={page === 1 || query.isFetching}
              onClick={() => setPage((current) => current - 1)}
            >
              Previous Events
            </Button>
            <p role="status" className="text-sm">
              Page {page} of {lastPage}
            </p>
            <Button
              variant="outline"
              disabled={page >= lastPage || query.isFetching}
              onClick={() => setPage((current) => current + 1)}
            >
              Next Events
            </Button>
          </nav>
        )}
      </section>
      {editing && (
        <section
          aria-label="Event editor"
          className="min-w-0 lg:border-l lg:pl-10"
        >
          {selection.newEvent ? (
            <EventForm
              key={`new:${version}`}
              onClose={() => onSelect({})}
              onSaved={(_event, warning) => saved(warning)}
            />
          ) : (
            selection.eventId && (
              <RoundEditor
                key={`${version}:${selection.eventId}:${selection.roundId ?? "new"}`}
                eventId={selection.eventId}
                roundId={selection.roundId}
                onClose={() => onSelect({})}
                onSaved={saved}
              />
            )
          )}
        </section>
      )}
    </div>
  )
}

function RoundEditor({
  eventId,
  roundId,
  onClose,
  onSaved,
}: {
  eventId: string
  roundId?: string
  onClose: () => void
  onSaved: (warning: string) => void
}) {
  const query = useEvent(eventId)
  const [loaded, setLoaded] = useState<EventSummary | null>(null)
  useEffect(() => {
    // Freeze the fresh editor snapshot so background reads cannot erase a draft.
    if (!loaded && query.isFetchedAfterMount && query.data?.status === 200)
      setLoaded(query.data.data.data)
  }, [loaded, query.isFetchedAfterMount, query.data])
  if (loaded) {
    const round = loaded.rounds?.find((item) => item.id === roundId)
    if (roundId && !round)
      return (
        <>
          <p role="alert">This Round was not found in the Event.</p>
          <Button variant="outline" onClick={onClose}>
            Back to Events
          </Button>
        </>
      )
    return (
      <RoundForm
        event={loaded}
        round={round}
        onClose={onClose}
        onSaved={(_round, warning) => onSaved(warning)}
      />
    )
  }
  const error = errorDetail(query.data, "Could not load this Event.")
  return (
    <div className="flex flex-col items-start gap-3">
      {query.fetchStatus === "paused" ? (
        <p role="status">Reconnect to load this Event before editing.</p>
      ) : query.isPending ||
        (!query.isFetchedAfterMount && !error && !query.isError) ? (
        <Skeleton className="h-64 w-full" />
      ) : (
        <>
          <p role="alert">{error ?? "Could not reach the backend."}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            Retry Event
          </Button>
        </>
      )}
      <Button variant="outline" onClick={onClose}>
        Back to Events
      </Button>
    </div>
  )
}

function EventGroup({
  event,
  initiallyOpen,
  onSelect,
}: {
  event: EventSummary
  initiallyOpen: boolean
  onSelect: (selection: EventSelection) => void
}) {
  const [open, setOpen] = useState(initiallyOpen)
  return (
    <details
      open={open}
      onToggle={(toggle) => setOpen(toggle.currentTarget.open)}
      className="min-w-0 rounded-xl border"
    >
      <summary className="cursor-pointer rounded-xl p-4 outline-offset-4 focus-visible:outline-2 focus-visible:outline-ring">
        <span className="font-semibold [overflow-wrap:anywhere] break-words">
          {event.name}
        </span>
        <span className="mt-2 flex min-w-0 flex-wrap gap-x-4 gap-y-1 text-sm">
          <time dateTime={event.date}>{event.date}</time>
          <span className="min-w-0 [overflow-wrap:anywhere] break-words">
            Recorded Deck: {event.deck.displayName} · {event.deck.id}
          </span>
        </span>
      </summary>
      <div className="flex min-w-0 flex-col gap-4 border-t p-4">
        {(event.rounds?.length ?? 0) === 0 ? (
          <p className="text-sm text-muted-foreground">
            No Rounds yet. Add a Round for a game that started.
          </p>
        ) : (
          <ol className="flex min-w-0 flex-col divide-y">
            {event.rounds?.map((round) => (
              <li
                key={round.id}
                className="flex min-w-0 flex-col gap-2 py-3 first:pt-0"
              >
                <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
                  <button
                    type="button"
                    onClick={() =>
                      onSelect({ eventId: event.id, roundId: round.id })
                    }
                    className="min-w-0 rounded-sm text-left font-medium break-words text-foreground underline underline-offset-4 outline-offset-4 focus-visible:outline-2 focus-visible:outline-ring"
                  >
                    Round {round.number} ·{" "}
                    {round.opponentDisplayName || "Unknown Key Pokémon"}
                  </button>
                  <ResultBadge result={round.result} />
                </div>
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span>Game 1</span>
                  <ResultBadge result={round.game.result} />
                </div>
              </li>
            ))}
          </ol>
        )}
        <Button
          variant="outline"
          className="self-start"
          onClick={() => onSelect({ eventId: event.id })}
        >
          Add Round
        </Button>
      </div>
    </details>
  )
}
