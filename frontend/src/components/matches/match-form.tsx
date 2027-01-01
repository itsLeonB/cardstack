import { useEffect, useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import type { z } from "zod"
import { RiCloseLine } from "@remixicon/react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { KeyPokemonSearch } from "@/components/decks/key-pokemon-search"
import { Button, buttonVariants } from "@/components/ui/button"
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
import { Separator } from "@/components/ui/separator"
import {
  createPlayedMatch,
  finishPlayedMatch,
  updatePlayedMatch,
} from "@/generated/endpoints/matches/matches"
import type {
  CreatePlayedMatchInputBody,
  PlayedMatchSummary,
} from "@/generated/models"
import {
  CreatePlayedMatchBody,
  UpdatePlayedMatchBody,
  FinishPlayedMatchBody,
} from "@/generated/endpoints/matches/matches.zod"
import {
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"
import { clerkAuth } from "@/lib/clerk-auth"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import {
  matchResults,
  playedMatchKeys,
  useMatchDeckChoices,
} from "@/lib/played-matches"
import { readInSession } from "@/lib/session"

// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: matchFields } = UpdatePlayedMatchBody.omit({ version: true })
// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: finishFields } = FinishPlayedMatchBody
const fields = {
  ...matchFields,
  deckId: matchFields.deckId.min(1, "Choose your Deck before saving."),
  playedDate: matchFields.playedDate.unwrap(),
}

const firstPlayers: {
  value: PlayedMatchSummary["firstPlayer"]
  label: string
}[] = [
  { value: "unknown", label: "Unknown" },
  { value: "owner", label: "You" },
  { value: "opponent", label: "Opponent" },
]

const unconfirmedCreateMessage =
  "Save was not confirmed. Your details are locked for a safe retry. Retry save to open the saved Match, or save it if it did not commit."

function sameCreationDetails(
  record: PlayedMatchSummary,
  input: Omit<CreatePlayedMatchInputBody, "creationKey">
) {
  return (
    record.deck.id === input.deckId &&
    record.playedDate === input.playedDate &&
    record.eventName === (input.eventName ?? "") &&
    record.firstPlayer === (input.firstPlayer ?? "unknown") &&
    record.notes === (input.notes ?? "") &&
    record.opponentNameOverride === (input.opponentNameOverride ?? "") &&
    JSON.stringify(record.opponentKeyPokemon ?? []) ===
      JSON.stringify(input.opponentKeyPokemon ?? [])
  )
}

export function MatchForm({ match }: { match?: PlayedMatchSummary }) {
  const sessionId = clerkAuth.currentSessionId()
  const storageKey = sessionId
    ? `cardstack:pending-match:v1:${sessionId}`
    : null
  const [pending] = useState(() => {
    try {
      const raw =
        !match && storageKey ? sessionStorage.getItem(storageKey) : null
      return {
        draft: raw ? CreatePlayedMatchBody.parse(JSON.parse(raw)) : null,
        failed: false,
      }
    } catch {
      return { draft: null, failed: true }
    }
  })
  const recordVersion = useRef(match?.version ?? 1)
  const submittedCreation = useRef<string | null>(null)
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  const [creationKey] = useState(() =>
    match
      ? ""
      : (pending.draft?.creationKey ??
        Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
          byte.toString(16).padStart(2, "0")
        ).join(""))
  )
  const [creationUncertain, setCreationUncertain] = useState(
    Boolean(pending.draft)
  )
  const savedBeforeFinish = useRef(false)
  const [searchOpen, setSearchOpen] = useState(false)
  const [error, setError] = useState<string | null>(
    pending.failed
      ? "Could not restore safe retry data. Check browser storage and reload before saving."
      : pending.draft
        ? unconfirmedCreateMessage
        : null
  )
  const [saved, setSaved] = useState(false)
  const [conflictingMatchId, setConflictingMatchId] = useState<string | null>(
    null
  )
  const errorRef = useRef<HTMLDivElement>(null)
  const version = useDeckSessionVersion()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const finishIntent = useRef(false)
  const formElement = useRef<HTMLFormElement>(null)
  const form = useForm({
    defaultValues: {
      deckId: match?.deck.id ?? pending.draft?.deckId ?? "",
      playedDate:
        match?.playedDate ??
        pending.draft?.playedDate ??
        (() => {
          const now = new Date()
          return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`
        })(),
      eventName: match?.eventName ?? pending.draft?.eventName ?? "",
      firstPlayer:
        match?.firstPlayer ?? pending.draft?.firstPlayer ?? "unknown",
      notes: match?.notes ?? pending.draft?.notes ?? "",
      opponentNameOverride:
        match?.opponentNameOverride ??
        pending.draft?.opponentNameOverride ??
        "",
      opponentKeyPokemon:
        match?.opponentKeyPokemon ?? pending.draft?.opponentKeyPokemon ?? [],
      // SAFETY: Start without a result; the generated enum validates selections.
      result: null as z.infer<typeof FinishPlayedMatchBody>["result"] | null,
    },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    listeners: { onChange: () => setSaved(false) },
    onSubmitInvalid: () =>
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: () => saveMatch(),
  })
  const {
    deckId,
    playedDate,
    eventName,
    firstPlayer,
    notes,
    opponentNameOverride: opponentName,
    opponentKeyPokemon: opponentPokemon,
    result,
  } = useStore(form.store, (state) => state.values)
  const choices = useMatchDeckChoices()
  const decks =
    choices.data?.pages.flatMap((page) =>
      page.status === 200 ? (page.data.data ?? []) : []
    ) ?? []
  const deckOptions = decks.map((deck) => ({
    value: deck.id,
    label:
      match?.deck.id === deck.id ? match.deck.displayName : deck.displayName,
  }))
  if (match && !deckOptions.some((deck) => deck.value === match.deck.id)) {
    deckOptions.unshift({ value: match.deck.id, label: match.deck.displayName })
  }
  const duplicateLabels = new Set(
    deckOptions
      .filter(
        (option, index) =>
          deckOptions.findIndex((other) => other.label === option.label) !==
          index
      )
      .map((option) => option.label)
  )
  for (const option of deckOptions) {
    if (duplicateLabels.has(option.label))
      option.label = `${option.label} · ${option.value}`
  }
  const choicesError =
    choices.isError || choices.data?.pages.some((page) => page.status !== 200)
  const pokemonText = opponentPokemon.join(" / ")

  useEffect(() => {
    if (error) errorRef.current?.focus()
  }, [error])

  function clearPendingCreation() {
    try {
      if (
        storageKey &&
        sessionStorage.getItem(storageKey) === submittedCreation.current
      ) {
        sessionStorage.removeItem(storageKey)
      }
    } catch {
      // A retained draft can replay safely; cleanup must not hide a confirmed save.
    }
  }

  async function cacheMatch(record: PlayedMatchSummary) {
    await queryClient.cancelQueries({
      queryKey: playedMatchKeys.detail(version, record.id),
      exact: true,
    })
    if (clerkAuth.currentSessionVersion() !== version) return
    queryClient.setQueryData(playedMatchKeys.detail(version, record.id), {
      status: 200,
      data: { data: record },
      headers: new Headers(),
    })
    void queryClient.invalidateQueries({
      queryKey: playedMatchKeys.history(version),
    })
  }

  const data = {
    deckId,
    playedDate,
    eventName: eventName.trim(),
    firstPlayer,
    notes,
    opponentNameOverride: opponentName.trim(),
    opponentKeyPokemon: opponentPokemon,
  }
  const mutation = useMutation({
    mutationFn: async (finish: boolean) => {
      savedBeforeFinish.current = false
      const response = await readInSession(
        version,
        clerkAuth.currentSessionVersion,
        async () =>
          match
            ? updatePlayedMatch(match.id, {
                ...data,
                version: recordVersion.current,
              })
            : createPlayedMatch({ ...data, creationKey })
      )
      if (
        (response.status === 200 || response.status === 201) &&
        "data" in response.data
      ) {
        if (!match && sameCreationDetails(response.data.data, data))
          clearPendingCreation()
        recordVersion.current = response.data.data.version
        await cacheMatch(response.data.data)
        savedBeforeFinish.current = finish
      }
      if (finish && match && result && response.status === 200) {
        return readInSession(version, clerkAuth.currentSessionVersion, () =>
          finishPlayedMatch(match.id, {
            result,
            version: recordVersion.current,
          })
        )
      }
      return response
    },
    onSuccess: async (response, finish) => {
      if (!mounted.current || clerkAuth.currentSessionVersion() !== version)
        return
      if (
        (response.status !== 200 && response.status !== 201) ||
        !("data" in response.data)
      ) {
        if (
          !match &&
          response.status === 400 &&
          "code" in response.data &&
          response.data.code === "match_input_rejected"
        ) {
          clearPendingCreation()
          setCreationUncertain(false)
        }
        setError(
          savedBeforeFinish.current
            ? `Details saved, but Finish was not confirmed. ${errorDetail(response, "Reload this Match before trying again.") ?? "Reload this Match before trying again."}`
            : (errorDetail(response, "Could not save this Match.") ??
                "Could not save this Match.")
        )
        return
      }
      const record = response.data.data
      if (!match && !sameCreationDetails(record, data)) {
        setConflictingMatchId(record.id)
        setError(
          "This Match was already saved with different details. Your draft is still here. Open the saved Match to review it before changing it."
        )
        return
      }
      if (finish) await cacheMatch(record)
      if (!mounted.current || clerkAuth.currentSessionVersion() !== version)
        return
      setSaved(true)
      if (!match)
        void navigate({
          to: "/matches/$matchId",
          params: { matchId: record.id },
        })
    },
    onError: () => {
      if (!mounted.current || clerkAuth.currentSessionVersion() !== version)
        return
      if (!match) setCreationUncertain(true)
      setError(
        !match
          ? unconfirmedCreateMessage
          : savedBeforeFinish.current
            ? "Details saved, but Finish was not confirmed. Reload this Match before trying again."
            : "Could not reach the backend. Try saving again."
      )
    },
  })
  function saveMatch() {
    if (
      mutation.isPending ||
      pending.failed ||
      clerkAuth.currentSessionVersion() !== version
    )
      return
    const finish = finishIntent.current
    setError(null)
    setSaved(false)
    if (!match) {
      const checked = CreatePlayedMatchBody.safeParse({
        ...data,
        creationKey,
      })
      if (!checked.success) {
        setError(
          "Check the Match details before saving. Follow the field limits and choose at most 100 opponent Key Pokémon."
        )
        return
      }
      try {
        if (!storageKey) {
          setError("Your session changed. Reload before saving.")
          return
        }
        submittedCreation.current = JSON.stringify(checked.data)
        sessionStorage.setItem(storageKey, submittedCreation.current)
        setCreationUncertain(true)
      } catch {
        setError(
          "Could not keep a safe retry. Enable browser storage before saving."
        )
        return
      }
    }

    if (match)
      UpdatePlayedMatchBody.parse({ ...data, version: recordVersion.current })
    mutation.mutate(finish)
  }
  const fieldsDisabled =
    mutation.isPending || creationUncertain || pending.failed

  return (
    <form
      ref={formElement}
      noValidate
      className="flex min-w-0 flex-col gap-7"
      onSubmit={(event) => {
        event.preventDefault()
        const submitter =
          event.nativeEvent instanceof SubmitEvent
            ? event.nativeEvent.submitter
            : null
        finishIntent.current =
          submitter instanceof HTMLButtonElement && submitter.value === "finish"
        void submitValidatedForm(form)
      }}
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <h2 className="text-xl font-semibold">
          {match ? "Match details" : "New Match"}
        </h2>
        {match && <span className="text-sm font-medium">In Progress</span>}
      </div>
      <FieldSet disabled={fieldsDisabled}>
        <FieldLegend className="sr-only">Game details</FieldLegend>
        <FieldGroup>
          <form.Field
            name="deckId"
            validators={{ onDynamic: fields.deckId }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="match-deck">Your Deck</FieldLabel>
                <Select
                  items={deckOptions}
                  value={deckId || null}
                  onValueChange={(value) => {
                    field.handleChange(value ?? "")
                  }}
                >
                  <SelectTrigger
                    id="match-deck"
                    name={field.name}
                    onBlur={field.handleBlur}
                    aria-invalid={!field.state.meta.isValid}
                    aria-describedby={
                      field.state.meta.isValid ? undefined : "match-deck-error"
                    }
                    className="w-full"
                  >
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
                      {deckOptions.map((deck) => (
                        <SelectItem key={deck.value} value={deck.value}>
                          <span className="min-w-0 break-words whitespace-normal">
                            {deck.label}
                          </span>
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                {match && deckId === match.deck.id && (
                  <FieldDescription>
                    Recorded Deck: {match.deck.displayName}. Key Pokémon:{" "}
                    {match.deck.keyPokemon?.join(" / ")}. Later Deck edits do
                    not change this record.
                  </FieldDescription>
                )}
                {!choices.isPending &&
                  !choicesError &&
                  decks.length === 0 &&
                  !match && (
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
                  <div className="flex flex-col items-start gap-2">
                    <FieldError>Could not load your Decks.</FieldError>
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => void choices.refetch()}
                    >
                      Retry Decks
                    </Button>
                  </div>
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

                <FieldError
                  id="match-deck-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="playedDate"
            validators={{ onDynamic: fields.playedDate }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="match-date">Played date</FieldLabel>
                <Input
                  className="text-foreground"
                  id="match-date"
                  name={field.name}
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "match-date-error"
                  }
                  type="date"
                  value={playedDate}
                  required
                  onChange={(event) => field.handleChange(event.target.value)}
                />

                <FieldError
                  id="match-date-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="eventName"
            validators={{ onDynamic: fields.eventName }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="match-event">
                  Event name (optional)
                </FieldLabel>
                <Input
                  className="text-foreground"
                  id="match-event"
                  name={field.name}
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "match-event-error"
                  }
                  value={eventName}
                  maxLength={200}
                  onChange={(event) => field.handleChange(event.target.value)}
                />

                <FieldError
                  id="match-event-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
        </FieldGroup>
      </FieldSet>
      <Separator />
      <FieldSet disabled={fieldsDisabled}>
        <FieldLegend>Opponent Deck</FieldLegend>
        <FieldDescription>
          No opponent account or person name is needed. Leave Key Pokémon empty
          if unknown.
        </FieldDescription>
        <FieldGroup>
          <form.Field
            name="opponentNameOverride"
            validators={{ onDynamic: fields.opponentNameOverride }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="opponent-name">
                  Opponent Deck name (optional)
                </FieldLabel>
                <Input
                  className="text-foreground"
                  id="opponent-name"
                  name={field.name}
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "opponent-name-error"
                  }
                  value={opponentName}
                  maxLength={200}
                  onChange={(event) => field.handleChange(event.target.value)}
                />

                <FieldError
                  id="opponent-name-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="opponentKeyPokemon"
            validators={{ onDynamic: fields.opponentKeyPokemon }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field
                role="group"
                aria-label="Opponent Key Pokémon"
                tabIndex={-1}
                data-invalid={!field.state.meta.isValid}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  field.state.meta.isValid
                    ? undefined
                    : "opponent-pokemon-error"
                }
                onBlur={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget))
                    field.handleBlur()
                }}
              >
                <div className="flex min-w-0 flex-col gap-3">
                  <div>
                    <p className="font-medium break-words">
                      {opponentName.trim() ||
                        pokemonText ||
                        "Unknown Key Pokémon"}
                    </p>
                    {opponentName.trim() && (
                      <p className="text-sm break-words text-muted-foreground">
                        {pokemonText || "Unknown Key Pokémon"}
                      </p>
                    )}
                  </div>
                  {opponentPokemon.length > 0 && (
                    <div className="flex flex-wrap gap-2">
                      {opponentPokemon.map((name) => (
                        <Button
                          key={name}
                          type="button"
                          variant="secondary"
                          aria-label={`Remove ${name}`}
                          onClick={() => {
                            field.handleChange(
                              opponentPokemon.filter((item) => item !== name)
                            )
                          }}
                        >
                          <span className="break-words whitespace-normal">
                            {name}
                          </span>
                          <RiCloseLine
                            data-icon="inline-end"
                            aria-hidden="true"
                          />
                        </Button>
                      ))}
                    </div>
                  )}
                </div>
                <details
                  onToggle={(event) => setSearchOpen(event.currentTarget.open)}
                >
                  <summary
                    aria-invalid={!field.state.meta.isValid}
                    aria-describedby={
                      field.state.meta.isValid
                        ? undefined
                        : "opponent-pokemon-error"
                    }
                    className="cursor-pointer rounded-sm border border-transparent px-2 py-2 text-sm font-medium underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-ring aria-invalid:border-destructive"
                  >
                    Choose opponent Key Pokémon
                  </summary>
                  {searchOpen && (
                    <KeyPokemonSearch
                      selectedNames={opponentPokemon}
                      disabled={fieldsDisabled}
                      label="Search opponent Key Pokémon"
                      onToggle={(card) => {
                        field.handleChange(
                          opponentPokemon.includes(card.name)
                            ? opponentPokemon.filter(
                                (name) => name !== card.name
                              )
                            : [...opponentPokemon, card.name]
                        )
                      }}
                    />
                  )}
                </details>
                <FieldError
                  id="opponent-pokemon-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
        </FieldGroup>
      </FieldSet>
      <Separator />
      <FieldSet disabled={fieldsDisabled}>
        <FieldLegend>Play notes</FieldLegend>
        <FieldGroup>
          <form.Field
            name="firstPlayer"
            validators={{ onDynamic: fields.firstPlayer }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="match-first">Who went first</FieldLabel>
                <Select
                  items={firstPlayers}
                  value={firstPlayer}
                  onValueChange={(value) => {
                    field.handleChange(value ?? "unknown")
                  }}
                >
                  <SelectTrigger
                    id="match-first"
                    name={field.name}
                    onBlur={field.handleBlur}
                    aria-invalid={!field.state.meta.isValid}
                    aria-describedby={
                      field.state.meta.isValid ? undefined : "match-first-error"
                    }
                    className="w-full"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      {firstPlayers.map((player) => (
                        <SelectItem key={player.value} value={player.value}>
                          {player.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>

                <FieldError
                  id="match-first-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="notes"
            validators={{ onDynamic: fields.notes }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="match-notes">Notes (optional)</FieldLabel>
                <textarea
                  id="match-notes"
                  name={field.name}
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "match-notes-error"
                  }
                  value={notes}
                  maxLength={10000}
                  rows={4}
                  onChange={(event) => field.handleChange(event.target.value)}
                  className="min-h-24 w-full resize-y rounded-xl border border-input bg-input/50 px-3 py-2 text-base text-foreground outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring aria-invalid:border-destructive aria-invalid:ring-destructive/20"
                />

                <FieldError
                  id="match-notes-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
        </FieldGroup>
      </FieldSet>
      {error && (
        <FieldError
          ref={errorRef}
          role="alert"
          tabIndex={-1}
          className="outline-offset-4"
        >
          {error}
        </FieldError>
      )}
      {conflictingMatchId && (
        <div className="flex flex-wrap items-center gap-3">
          <Link
            to="/matches/$matchId"
            params={{ matchId: conflictingMatchId }}
            className="text-foreground underline underline-offset-4"
          >
            Open saved Match
          </Link>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              try {
                if (
                  !storageKey ||
                  sessionStorage.getItem(storageKey) !==
                    submittedCreation.current
                ) {
                  setError(
                    "The pending Match changed. Reload before discarding it."
                  )
                  return
                }
                sessionStorage.removeItem(storageKey)
                void navigate({ to: "/matches" })
              } catch {
                setError(
                  "Could not discard this draft. Check browser storage and try again."
                )
              }
            }}
          >
            Discard corrected draft
          </Button>
        </div>
      )}
      <p role="status" className="text-sm">
        {saved
          ? "Match saved. Still In Progress until you select Finish Match."
          : ""}
      </p>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={mutation.isPending || pending.failed}>
          {mutation.isPending
            ? "Saving…"
            : creationUncertain
              ? "Retry save"
              : match
                ? "Save changes"
                : "Save Match"}
        </Button>
        <Link to="/matches" className={buttonVariants({ variant: "outline" })}>
          Back to Matches
        </Link>
      </div>
      {match && (
        <>
          <Separator />
          <FieldSet disabled={fieldsDisabled}>
            <FieldLegend>Finish this Match</FieldLegend>
            <FieldDescription>
              Only finish a game that started. Double Loss means both players
              lose. Notes are optional for every result.
            </FieldDescription>
            <FieldGroup>
              <form.Field
                name="result"
                validators={{
                  onDynamic: finishFields.result
                    .nullable()
                    .refine(
                      (value) => !finishIntent.current || value !== null,
                      "Choose Win, Loss or Double Loss before finishing."
                    ),
                }}
                listeners={{ onChange: revalidateBlurredField }}
              >
                {(field) => (
                  <Field data-invalid={!field.state.meta.isValid}>
                    <FieldLabel htmlFor="match-result">Result</FieldLabel>
                    <Select
                      items={matchResults}
                      value={result}
                      onValueChange={(value) => {
                        field.handleChange(value)
                      }}
                    >
                      <SelectTrigger
                        id="match-result"
                        name={field.name}
                        onBlur={field.handleBlur}
                        aria-invalid={!field.state.meta.isValid}
                        aria-describedby={
                          field.state.meta.isValid
                            ? undefined
                            : "match-result-error"
                        }
                        className="w-full"
                      >
                        <SelectValue placeholder="Choose a result" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectGroup>
                          {matchResults.map((item) => (
                            <SelectItem key={item.value} value={item.value}>
                              {item.label}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                    <FieldError
                      id="match-result-error"
                      errors={field.state.meta.errors}
                    />
                  </Field>
                )}
              </form.Field>
            </FieldGroup>
            <p className="text-sm text-muted-foreground">
              Finish saves your current details and makes this Match read-only.
            </p>
            <Button
              type="submit"
              name="intent"
              value="finish"
              variant="outline"
              className="self-start"
              disabled={mutation.isPending}
            >
              Finish Match
            </Button>
          </FieldSet>
        </>
      )}
      <p className="max-w-prose text-sm text-muted-foreground">
        For personal tracking, not tournament rulings. Follow event staff rules
        on phone use during sanctioned play.
      </p>
    </form>
  )
}
