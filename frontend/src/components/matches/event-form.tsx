import { useRef, useState } from "react"
import { revalidateLogic, useForm } from "@tanstack/react-form"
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
  FieldError,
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
import { buildDeckOptions } from "@/lib/decks"
import { useMatchDeckChoices } from "@/lib/played-matches"
import { useEventSave } from "@/lib/use-event-save"
import { SaveActions } from "@/lib/event-save-actions"
import { newSubmissionId } from "@/lib/submission-id"

const eventSaveSchema = z.union([CreateEventBody, UpdateEventBody])
const keepDeck = "keep"
// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: eventFields } = CreateEventBody.omit({ creationKey: true })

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
    onSaved,
  })
  const [confirming, setConfirming] = useState(false)
  const [version] = useState(event?.version ?? 1)
  const formElement = useRef<HTMLFormElement>(null)
  const today = new Date()
  const localDate = [
    today.getFullYear(),
    String(today.getMonth() + 1).padStart(2, "0"),
    String(today.getDate()).padStart(2, "0"),
  ].join("-")
  const fields = {
    ...eventFields,
    name: z
      .string()
      .trim()
      .min(1, "Enter an Event name.")
      .pipe(eventFields.name),
    deckId: eventFields.deckId.refine(
      (value) => Boolean(event) || Boolean(value),
      "Choose a personal Deck."
    ),
  }
  const form = useForm({
    defaultValues: {
      name: save.restored?.name ?? event?.name ?? "",
      date: save.restored?.date ?? event?.date ?? localDate,
      deckId: save.restored?.deckId ?? "",
    },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: async () => {
      if (form.state.values.deckId && event?.rounds?.length) setConfirming(true)
      else await send()
    },
  })
  const choices = useMatchDeckChoices()
  const decks =
    choices.data?.pages.flatMap((page) =>
      page.status === 200 ? (page.data.data ?? []) : []
    ) ?? []
  const options = buildDeckOptions(decks)
  if (event)
    options.unshift({
      value: keepDeck,
      label: `Keep recorded: ${event.deck.displayName}`,
    })
  const choicesError =
    choices.isError || choices.data?.pages.some((page) => page.status !== 200)

  async function send() {
    if (save.locked) {
      await save.retry()
      return
    }
    const details = z.object(fields).parse(form.state.values)
    await save.save(
      event
        ? {
            ...details,
            version,
            deckId: details.deckId || undefined,
            saveKey: newSubmissionId(),
          }
        : { ...details, creationKey: newSubmissionId() }
    )
  }
  function retry() {
    if (save.restored?.deckId && event?.rounds?.length) {
      setConfirming(true)
      return Promise.resolve()
    }
    return save.retry()
  }

  return (
    <form
      ref={formElement}
      noValidate
      className="flex min-w-0 flex-col gap-6"
      onSubmit={(e) => {
        e.preventDefault()
        if (save.locked) void retry()
        else void form.handleSubmit()
      }}
    >
      <h2 className="text-xl font-semibold">
        {event ? "Edit Event" : "New Event"}
      </h2>
      <FieldSet disabled={save.locked || save.busy || save.blocked}>
        <FieldLegend className="sr-only">Event details</FieldLegend>
        <FieldGroup>
          <form.Field
            name="name"
            validators={{ onDynamic: fields.name }}
            listeners={{
              onChange: ({ fieldApi }) => {
                if (fieldApi.state.meta.isBlurred)
                  void fieldApi.validate("blur")
              },
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="event-name">Event name</FieldLabel>
                <Input
                  id="event-name"
                  name={field.name}
                  value={field.state.value}
                  required
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "event-name-error"
                  }
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                />
                <FieldError
                  id="event-name-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="date"
            validators={{ onDynamic: fields.date }}
            listeners={{
              onChange: ({ fieldApi }) => {
                if (fieldApi.state.meta.isBlurred)
                  void fieldApi.validate("blur")
              },
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="event-date">Event date</FieldLabel>
                <Input
                  id="event-date"
                  name={field.name}
                  type="date"
                  value={field.state.value}
                  required
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "event-date-error"
                  }
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                />
                <FieldError
                  id="event-date-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="deckId"
            validators={{ onDynamic: fields.deckId }}
            listeners={{
              onChange: ({ fieldApi }) => {
                if (fieldApi.state.meta.isBlurred)
                  void fieldApi.validate("blur")
              },
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="event-deck">Your Deck</FieldLabel>
                <Select
                  items={options}
                  name={field.name}
                  value={field.state.value || (event ? keepDeck : null)}
                  onValueChange={(value) =>
                    field.handleChange(value === keepDeck ? "" : (value ?? ""))
                  }
                >
                  <SelectTrigger
                    id="event-deck"
                    className="w-full"
                    aria-required="true"
                    aria-invalid={!field.state.meta.isValid}
                    aria-describedby={
                      field.state.meta.isValid
                        ? "event-deck-help"
                        : "event-deck-help event-deck-error"
                    }
                    onBlur={field.handleBlur}
                  >
                    <SelectValue
                      placeholder={
                        choices.isPending
                          ? "Loading Decks…"
                          : "Choose a personal Deck"
                      }
                    >
                      {field.state.value
                        ? (options.find(
                            (option) => option.value === field.state.value
                          )?.label ?? "Saved Deck")
                        : undefined}
                    </SelectValue>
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
                <FieldDescription id="event-deck-help">
                  The date and Deck apply to all Rounds in this Event.
                </FieldDescription>
                <FieldError
                  id="event-deck-error"
                  errors={field.state.meta.errors}
                />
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
                    <FieldError>Could not load your Decks.</FieldError>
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
            )}
          </form.Field>
        </FieldGroup>
      </FieldSet>
      <SaveActions
        save={{ ...save, retry }}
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
                void send()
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
