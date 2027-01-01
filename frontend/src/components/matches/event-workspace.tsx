import { FieldError } from "@/components/ui/field"
import { useEffect, useState } from "react"
import { VirtualGrid } from "@/components/catalog/virtual-grid"
import { useQueryClient } from "@tanstack/react-query"
import { cn } from "cn"
import { toast } from "sonner"
import { EventForm } from "@/components/matches/event-form"
import { EventHistoryFilters } from "./event-history-filters"
import { DeletePlayDialog } from "./delete-play-dialog"
import type { PlayDeletion } from "./delete-play-dialog"
import { ResultBadge, RoundForm } from "@/components/matches/round-form"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { EventSummary } from "@/generated/models"
import { errorDetail } from "@/lib/collections"
import { formatReleaseDate } from "@/lib/date"
import { useDeckSessionVersion } from "@/lib/decks"
import { PageRequestError } from "@/lib/infinite-pages"
import { useEvent, useInfiniteEvents } from "@/lib/events"

export interface EventSelection {
  newEvent?: boolean
  eventId?: string
  roundId?: string
  editEvent?: boolean
  deckId?: string
  status?: "in_progress" | "finished"
}

export function EventWorkspace({
  selection,
  onSelect,
}: {
  selection: EventSelection
  onSelect: (selection: EventSelection) => void
}) {
  const [expandedEvents, setExpandedEvents] = useState<Record<string, boolean>>(
    {}
  )
  const [keyboardFocus, setKeyboardFocus] = useState(false)
  const version = useDeckSessionVersion()
  const client = useQueryClient()
  const filters = { deckId: selection.deckId, status: selection.status }
  const expansionKey = JSON.stringify(filters)
  const [deleting, setDeleting] = useState<PlayDeletion | null>(null)
  const query = useInfiniteEvents(filters)
  function select(next: EventSelection) {
    onSelect({ ...filters, ...next })
  }
  const editing = Boolean(selection.newEvent || selection.eventId)
  const events = query.data?.events ?? []
  const total = query.data?.total ?? 0
  const canLoadMore = query.hasNextPage && !query.isFetching
  function loadMore() {
    if (canLoadMore) void query.fetchNextPage()
  }

  function refreshEvents() {
    void client.invalidateQueries({ queryKey: ["infinite", "events", version] })
    void client.invalidateQueries({ queryKey: ["event", version] })
  }

  function saved(warning: string) {
    if (warning) toast.warning(warning, { duration: Infinity })
    else toast.success("Saved.")
    refreshEvents()
    select({})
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
        onFocusCapture={(event) =>
          setKeyboardFocus(event.target.matches(":focus-visible"))
        }
        onBlurCapture={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget))
            setKeyboardFocus(false)
        }}
        className={cn(
          "min-w-0 flex-col gap-4",
          editing ? "hidden lg:flex" : "flex"
        )}
      >
        <EventHistoryFilters selection={selection} onSelect={onSelect} />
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
        {query.isError && (
          <>
            <FieldError>
              {query.error instanceof PageRequestError
                ? query.error.message
                : "Could not load your Events."}
            </FieldError>
            {events.length === 0 && (
              <Button variant="outline" onClick={() => void query.refetch()}>
                Retry Events
              </Button>
            )}
          </>
        )}
        {!query.isPending && !query.isError && events.length === 0 && (
          <p className="text-sm text-muted-foreground">
            {selection.deckId || selection.status
              ? "No Events match these filters."
              : "No Events yet. Select New Event to choose a date and Deck. Add Rounds after a game starts."}
          </p>
        )}
        {events.length > 0 && (
          <VirtualGrid
            items={events}
            getKey={(event) => event.id}
            totalCount={total}
            columns={1}
            canLoadMore={canLoadMore && !query.isError && !keyboardFocus}
            onLoadMore={loadMore}
            renderItem={(event) => (
              <EventGroup
                event={event}
                open={
                  expandedEvents[expansionKey + event.id] ??
                  event.id === events[0]?.id
                }
                onOpenChange={(open) =>
                  setExpandedEvents((current) =>
                    (current[expansionKey + event.id] ??
                      event.id === events[0]?.id) === open
                      ? current
                      : { ...current, [expansionKey + event.id]: open }
                  )
                }
                onSelect={select}
                onDelete={setDeleting}
              />
            )}
          />
        )}
        <p role="status" className="text-sm text-muted-foreground">
          {query.data ? `${events.length} of ${total} Events loaded` : ""}
        </p>
        {query.hasNextPage && (
          <Button
            variant="outline"
            aria-disabled={!canLoadMore}
            onClick={loadMore}
            className="self-start"
          >
            {query.isFetching ? "Loading Events…" : "Load more Events"}
          </Button>
        )}
      </section>
      {deleting && (
        <DeletePlayDialog
          target={deleting}
          onClose={() => setDeleting(null)}
          onChanged={refreshEvents}
          onDeleted={() => {
            refreshEvents()
            if (
              selection.eventId === deleting.event.id &&
              (!deleting.round || selection.roundId === deleting.round.id)
            )
              select({})
            setDeleting(null)
          }}
        />
      )}
      {editing && (
        <section
          aria-label="Event editor"
          className="min-w-0 lg:border-l lg:pl-10"
        >
          {selection.newEvent ? (
            <EventForm
              key={`new:${version}`}
              onClose={() => select({})}
              onSaved={(_event, warning) => saved(warning)}
            />
          ) : (
            selection.eventId && (
              <EventEditor
                key={`${version}:${selection.eventId}:${selection.editEvent ? "event" : (selection.roundId ?? "new")}`}
                editEvent={selection.editEvent}
                eventId={selection.eventId}
                roundId={selection.roundId}
                onClose={() => select({})}
                onSaved={saved}
                onChanged={refreshEvents}
              />
            )
          )}
        </section>
      )}
    </div>
  )
}

function EventEditor({
  eventId,
  roundId,
  editEvent,
  onClose,
  onSaved,
  onChanged,
}: {
  eventId: string
  roundId?: string
  editEvent?: boolean
  onClose: () => void
  onSaved: (warning: string) => void
  onChanged: () => void
}) {
  const query = useEvent(eventId)
  const [loaded, setLoaded] = useState<EventSummary | null>(null)
  useEffect(() => {
    // Freeze the fresh editor snapshot so background reads cannot erase a draft.
    if (
      !loaded &&
      !query.isError &&
      query.isFetchedAfterMount &&
      query.data?.status === 200
    )
      setLoaded(query.data.data.data)
  }, [loaded, query.isError, query.isFetchedAfterMount, query.data])
  if (loaded) {
    if (editEvent)
      return (
        <EventForm
          event={loaded}
          onClose={onClose}
          onSaved={(_event, warning) => onSaved(warning)}
        />
      )
    const recorded = loaded.rounds?.find((item) => item.id === roundId)
    const current =
      query.data?.status === 200
        ? query.data.data.data.rounds?.find((item) => item.id === roundId)
        : undefined
    const round = recorded && {
      ...recorded,
      number: current?.number ?? recorded.number,
    }
    if (roundId && !round)
      return (
        <>
          <FieldError>This Round was not found in the Event.</FieldError>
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
        onChanged={onChanged}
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
          <FieldError>{error ?? "Could not reach the backend."}</FieldError>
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
  open,
  onOpenChange,
  onSelect,
  onDelete,
}: {
  event: EventSummary
  open: boolean
  onOpenChange: (open: boolean) => void
  onSelect: (selection: EventSelection) => void
  onDelete: (target: PlayDeletion) => void
}) {
  return (
    <details
      open={open}
      onToggle={(toggle) => onOpenChange(toggle.currentTarget.open)}
      className="min-w-0 rounded-xl border"
    >
      <summary className="cursor-pointer rounded-xl p-4 outline-offset-4 focus-visible:outline-2 focus-visible:outline-ring">
        <span className="font-semibold [overflow-wrap:anywhere] break-words">
          {event.name}
        </span>
        <span className="mt-2 flex min-w-0 flex-wrap gap-x-4 gap-y-1 text-sm">
          <time dateTime={event.date}>{formatReleaseDate(event.date)}</time>
          <span className="min-w-0 [overflow-wrap:anywhere] break-words">
            Played with {event.deck.displayName}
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
                  <div className="flex flex-wrap items-center gap-2">
                    <ResultBadge result={round.result} />
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => onDelete({ event, round })}
                    >
                      Delete Round {round.number}
                    </Button>
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span>{round.playedGameCount === 1 ? "BO1" : "BO3"}</span>
                  {round.games?.map((game) => (
                    <span
                      key={game.id}
                      className="inline-flex items-center gap-2"
                    >
                      <span>Game {game.number}</span>
                      <ResultBadge result={game.result} />
                    </span>
                  ))}
                </div>
              </li>
            ))}
          </ol>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="outline" onClick={() => onDelete({ event })}>
            Delete Event
          </Button>
          <Button
            variant="outline"
            onClick={() => onSelect({ eventId: event.id, editEvent: true })}
          >
            Edit Event
          </Button>
          <Button
            variant="outline"
            onClick={() => onSelect({ eventId: event.id })}
          >
            Add Round
          </Button>
        </div>
      </div>
    </details>
  )
}
