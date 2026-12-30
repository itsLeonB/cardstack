import { useState } from "react"
import { Link } from "@tanstack/react-router"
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
import { createEvent } from "@/generated/endpoints/events/events"
import { CreateEventBody } from "@/generated/endpoints/events/events.zod"
import type { EventSummary } from "@/generated/models"
import { useMatchDeckChoices } from "@/lib/played-matches"
import { useEventSave } from "@/lib/use-event-save"
import { newSubmissionId } from "@/lib/submission-id"

export function EventForm({
  onSaved,
  onClose,
}: {
  onSaved: (event: EventSummary, warning: string) => void
  onClose: () => void
}) {
  const save = useEventSave({
    name: "new-event",
    schema: CreateEventBody,
    request: createEvent,
    onSaved: (response, warning) => {
      if (response.status === 201) onSaved(response.data.data, warning)
    },
  })
  const [name, setName] = useState(save.restored?.name ?? "")
  const [date, setDate] = useState(() => {
    const today = new Date()
    const localDate = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}-${String(today.getDate()).padStart(2, "0")}`
    return save.restored?.date ?? localDate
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
  const choicesError =
    choices.isError || choices.data?.pages.some((page) => page.status !== 200)

  return (
    <form
      className="flex min-w-0 flex-col gap-6"
      onSubmit={(event) => {
        event.preventDefault()
        if (!deckId) return
        void save.save({
          creationKey: newSubmissionId(),
          name: name.trim(),
          date,
          deckId,
        })
      }}
    >
      <h2 className="text-xl font-semibold">New Event</h2>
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
              onChange={(event) => setName(event.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="event-date">Event date</FieldLabel>
            <Input
              id="event-date"
              type="date"
              value={date}
              required
              onChange={(event) => setDate(event.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="event-deck">Your Deck</FieldLabel>
            <Select
              items={options}
              value={deckId || null}
              required
              onValueChange={(value) => setDeckId(value ?? "")}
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
              The date and saved Deck stay fixed for all Rounds in this Event.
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
      <SaveActions save={save} label="Save Event" onClose={onClose} />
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
