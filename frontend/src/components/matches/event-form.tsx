import { useState } from "react"
import { Link } from "@tanstack/react-router"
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
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { createEvent, updateEvent } from "@/generated/endpoints/events/events"
import {
  CreateEventBody,
  UpdateEventBody,
} from "@/generated/endpoints/events/events.zod"
import type { EventSummary } from "@/generated/models"
import { z } from "zod"
import { useMatchDeckChoices } from "@/lib/played-matches"
import { useEventSave } from "@/lib/use-event-save"
import { newSubmissionId } from "@/lib/submission-id"

const eventSaveSchema = z.union([CreateEventBody, UpdateEventBody])
const keepDeck = "keep"

export function EventForm({
  event,
  onSaved,
  onClose,
}: {
  event?: EventSummary
  onSaved: (event: EventSummary, warning: string) => void
  onClose: () => void
}) {
  const save = useEventSave({
    name: event ? `${event.id}:event` : "new-event",
    schema: eventSaveSchema,
    request: async (input) =>
      "creationKey" in input
        ? await createEvent(input)
        : await updateEvent(event!.id, input),
    onSaved: (response, warning) => {
      if (
        (response.status === 200 || response.status === 201) &&
        "data" in response.data
      )
        onSaved(response.data.data, warning)
    },
  })
  const [confirming, setConfirming] = useState(false)
  const [version] = useState(event?.version ?? 1)
  const [name, setName] = useState(save.restored?.name ?? event?.name ?? "")
  const [date, setDate] = useState(() => {
    const today = new Date()
    const localDate = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}-${String(today.getDate()).padStart(2, "0")}`
    return save.restored?.date ?? event?.date ?? localDate
  })
  const [deckId, setDeckId] = useState(save.restored?.deckId ?? "")
  const choices = useMatchDeckChoices()
  const decks =
    choices.data?.pages.flatMap((page) =>
      page.status === 200 ? (page.data.data ?? []) : []
    ) ?? []
  const options = decks.map((deck, index) => {
    const duplicates = decks.filter(
      (item) => item.displayName === deck.displayName
    )
    const build = decks
      .slice(0, index + 1)
      .filter((item) => item.displayName === deck.displayName).length
    return {
      value: deck.id,
      label:
        duplicates.length > 1
          ? `${deck.displayName} · Build ${build}`
          : deck.displayName,
    }
  })
  if (deckId && !options.some((option) => option.value === deckId))
    options.push({ value: deckId, label: "Saved Deck" })
  // Editing keeps the recorded details unless the player picks a Deck.
  if (event)
    options.unshift({
      value: keepDeck,
      label: `Keep recorded: ${event.deck.displayName}`,
    })
  const choicesError =
    choices.isError || choices.data?.pages.some((page) => page.status !== 200)

  function send() {
    const details = { name: name.trim(), date }
    void save.save(
      event
        ? { ...details, version, deckId: deckId || undefined }
        : { ...details, creationKey: newSubmissionId(), deckId }
    )
  }

  return (
    <form
      className="flex min-w-0 flex-col gap-6"
      onSubmit={(submitEvent) => {
        submitEvent.preventDefault()
        if (!event && !deckId) return
        // A locked form is retrying a change the player already confirmed.
        if (deckId && event?.rounds?.length && !save.locked) setConfirming(true)
        else send()
      }}
    >
      <h2 className="text-xl font-semibold">
        {event ? "Edit Event" : "New Event"}
      </h2>
      <FieldSet disabled={save.locked || save.busy || save.blocked}>
        <FieldLegend className="sr-only">Event details</FieldLegend>
        <FieldGroup>
          <Field>
            <FieldLabel htmlFor="event-name">Event name</FieldLabel>
            <Input
              id="event-name"
              value={name}
              required
              maxLength={200}
              onChange={(change) => setName(change.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="event-date">Event date</FieldLabel>
            <Input
              id="event-date"
              type="date"
              value={date}
              required
              onChange={(change) => setDate(change.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="event-deck">Your Deck</FieldLabel>
            <Select
              items={options}
              value={deckId || (event ? keepDeck : null)}
              required
              onValueChange={(value) =>
                setDeckId(value === keepDeck ? "" : (value ?? ""))
              }
            >
              <SelectTrigger id="event-deck" className="w-full">
                <SelectValue
                  placeholder={
                    choices.isPending
                      ? "Loading Decks…"
                      : "Choose a personal Deck"
                  }
                />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {options.map((option) => (
                    <SelectItem key={option.value} value={option.value}>
                      <span className="break-words whitespace-normal">
                        {option.label}
                      </span>
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <FieldDescription>
              The date and Deck apply to all Rounds in this Event.
            </FieldDescription>
            {!choices.isPending && !choicesError && decks.length === 0 && (
              <FieldDescription>
                Create a personal Deck first.{" "}
                <Link
                  to="/decks/new"
                  className="text-foreground underline underline-offset-4"
                >
                  New Deck
                </Link>
              </FieldDescription>
            )}
            {choicesError && (
              <>
                <p role="alert">Could not load your Decks.</p>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => void choices.refetch()}
                >
                  Retry Decks
                </Button>
              </>
            )}
            {choices.hasNextPage && (
              <Button
                type="button"
                variant="outline"
                disabled={choices.isFetchingNextPage}
                onClick={() => void choices.fetchNextPage()}
              >
                Load more Decks
              </Button>
            )}
          </Field>
        </FieldGroup>
      </FieldSet>
      <SaveActions
        save={save}
        label={event ? "Save changes" : "Save Event"}
        onClose={onClose}
      />
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Replace the Event Deck?</AlertDialogTitle>
            <AlertDialogDescription>
              This changes your Deck for every Round and Played Game already
              recorded in this Event.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setConfirming(false)
                send()
              }}
            >
              Replace Deck
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </form>
  )
}

export function SaveActions({
  save,
  label,
  onClose,
}: {
  save: {
    busy: boolean
    blocked: boolean
    locked: boolean
    conflict: boolean
    error: string
    discard: (onDiscard: () => void) => void
  }
  label: string
  onClose: () => void
}) {
  return (
    <>
      {save.error && (
        <p role="alert" className="text-sm font-medium">
          {save.error}
        </p>
      )}
      {save.conflict && (
        <Button
          type="button"
          variant="outline"
          onClick={() => save.discard(onClose)}
        >
          Discard draft
        </Button>
      )}
      <div className="flex flex-wrap gap-3">
        <Button
          type="submit"
          disabled={save.busy || save.blocked || save.conflict}
        >
          {save.busy ? "Saving…" : save.locked ? "Retry save" : label}
        </Button>
        <Button type="button" variant="outline" onClick={onClose}>
          Back to Events
        </Button>
      </div>
    </>
  )
}
