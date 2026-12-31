import { useRef, useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"
import { deleteDeck, setDeckArchived } from "@/generated/endpoints/decks/decks"
import type { DeckSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import { readInSession } from "@/lib/session"

export function DeckActions({ deck }: { deck: DeckSummary }) {
  const version = useDeckSessionVersion()
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const cancel = useRef<HTMLButtonElement>(null)
  const mutation = useMutation({
    mutationFn: async (action: "archive" | "delete") => {
      const response = await readInSession(
        version,
        clerkAuth.currentSessionVersion,
        () =>
          action === "delete"
            ? deleteDeck(deck.id)
            : setDeckArchived(deck.id, { archived: !deck.archived })
      )
      if (response.status !== 204)
        throw new Error(errorDetail(response, "Could not change this Deck."))
    },
    onSuccess: async () => {
      if (version !== clerkAuth.currentSessionVersion()) return
      setOpen(false)
      client.removeQueries({
        queryKey: ["decks", version, "choices"],
        type: "inactive",
      })
      await client.invalidateQueries({ queryKey: ["decks", version] })
    },
  })
  return (
    <div className="flex flex-col items-start gap-2">
      <div className="flex flex-wrap gap-2">
        <Button
          className="relative z-10"
          variant="outline"
          size="sm"
          disabled={mutation.isPending}
          onClick={() => mutation.mutate("archive")}
        >
          {mutation.isPending && !open
            ? "Saving…"
            : deck.archived
              ? "Restore"
              : "Archive"}
        </Button>
        <AlertDialog
          open={open}
          onOpenChange={(next) => {
            if (mutation.isPending) return
            mutation.reset()
            setOpen(next)
          }}
        >
          <AlertDialogTrigger
            render={
              <Button
                className="relative z-10"
                variant="outline"
                size="sm"
                disabled={mutation.isPending}
              />
            }
          >
            Delete
          </AlertDialogTrigger>
          <AlertDialogContent initialFocus={cancel}>
            <AlertDialogHeader>
              <AlertDialogTitle>Delete {deck.displayName}?</AlertDialogTitle>
              <AlertDialogDescription>
                This permanently removes this Deck and cannot be undone. Only a
                Deck with no Events or legacy Matches can be deleted. Archive it
                to keep it out of new Event choices without losing history.
              </AlertDialogDescription>
            </AlertDialogHeader>
            {mutation.isError && (
              <FieldError>{mutation.error.message}</FieldError>
            )}
            <AlertDialogFooter>
              <AlertDialogCancel ref={cancel} disabled={mutation.isPending}>
                Cancel
              </AlertDialogCancel>
              <AlertDialogAction
                variant="destructive"
                disabled={mutation.isPending}
                onClick={() => mutation.mutate("delete")}
              >
                {mutation.isPending ? "Deleting…" : "Delete Deck"}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
      {!open && mutation.isError && (
        <FieldError>{mutation.error.message}</FieldError>
      )}
    </div>
  )
}
