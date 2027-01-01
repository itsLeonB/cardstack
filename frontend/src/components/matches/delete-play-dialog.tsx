import { FieldError } from "@/components/ui/field"
import { useRef } from "react"
import { useMutation } from "@tanstack/react-query"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { deleteEvent, deleteRound } from "@/generated/endpoints/events/events"
import type { EventSummary, RoundSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { PlayDeletionError } from "@/lib/events"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import { readInSession } from "@/lib/session"

export interface PlayDeletion {
  event: EventSummary
  round?: RoundSummary
}

export function DeletePlayDialog({
  target,
  onClose,
  onChanged,
  onDeleted,
}: {
  target: PlayDeletion
  onClose: () => void
  onChanged: () => void
  onDeleted: () => void
}) {
  const version = useDeckSessionVersion()
  const cancel = useRef<HTMLButtonElement>(null)
  const deletion = useMutation({
    mutationFn: async () => {
      const response = await readInSession(
        version,
        clerkAuth.currentSessionVersion,
        () =>
          target.round
            ? deleteRound(target.event.id, target.round.id)
            : deleteEvent(target.event.id, {
                roundCount: target.event.roundCount,
                playedGameCount: target.event.playedGameCount,
              })
      )
      if (response.status === 404 || response.status === 409) onChanged()
      if (response.status !== 204)
        throw new PlayDeletionError(
          errorDetail(response, "Could not delete this record.")
        )
      return response
    },
  })
  const label = target.round ? "Round" : "Event"
  const games = target.round?.playedGameCount ?? target.event.playedGameCount
  const gameCount = `${games} Played ${games === 1 ? "Game" : "Games"}`
  return (
    <AlertDialog
      open
      onOpenChange={(open) => {
        if (!open && !deletion.isPending) onClose()
      }}
    >
      <AlertDialogContent initialFocus={cancel}>
        <AlertDialogHeader>
          <AlertDialogTitle>
            Delete{" "}
            {target.round ? `Round ${target.round.number}` : target.event.name}?
          </AlertDialogTitle>
          <AlertDialogDescription>
            {target.round
              ? `This permanently removes Round ${target.round.number} and ${gameCount}. Later Rounds will be renumbered. The Event and Deck will stay.`
              : `This permanently removes this Event, ${target.event.roundCount} ${target.event.roundCount === 1 ? "Round" : "Rounds"} and ${gameCount}. Your Deck will stay.`}{" "}
            This cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        {deletion.isError && (
          <FieldError>
            {deletion.error instanceof PlayDeletionError
              ? deletion.error.message
              : "Could not delete this record."}
          </FieldError>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel ref={cancel} disabled={deletion.isPending}>
            Cancel
          </AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={deletion.isPending}
            onClick={() =>
              deletion.mutate(undefined, {
                onSuccess: () => {
                  if (version === clerkAuth.currentSessionVersion()) onDeleted()
                },
              })
            }
          >
            {deletion.isPending ? "Deleting…" : `Delete ${label}`}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
