import { useEffect, useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import { useMutation } from "@tanstack/react-query"
import { toast } from "sonner"
import { z } from "zod"
import { KeyPokemonSearch } from "@/components/decks/key-pokemon-search"
import { SaveActions } from "@/lib/event-save-actions"
import { Badge } from "@/components/ui/badge"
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
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import {
  addPlayedGame,
  createRound,
  deletePlayedGame,
  updateRound,
} from "@/generated/endpoints/events/events"
import {
  AddPlayedGameBody,
  AddPlayedGameResponse,
  CreateRoundResponse,
  CreateRoundBody,
  UpdateRoundBody,
} from "@/generated/endpoints/events/events.zod"
import type {
  EventSummary,
  PlayedGameSummary,
  RoundSummary,
} from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { PlayDeletionError } from "@/lib/events"
import { errorDetail } from "@/lib/collections"
import { formatReleaseDate } from "@/lib/date"
import { useDeckSessionVersion } from "@/lib/decks"
import { readInSession } from "@/lib/session"
import { matchResults } from "@/lib/played-matches"
import { useEventSave } from "@/lib/use-event-save"
import { newSubmissionId } from "@/lib/submission-id"
import {
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"

const roundSaveSchema = z.union([CreateRoundBody, UpdateRoundBody])
// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: roundFields } = CreateRoundBody.omit({ creationKey: true })

type RoundSave = ReturnType<
  typeof useEventSave<z.infer<typeof roundSaveSchema>, RoundSummary>
>

export function ResultBadge({ result }: { result?: string }) {
  return (
    <Badge variant={result === "win" ? "win" : result ? "loss" : "secondary"}>
      {matchResults.find((item) => item.value === result)?.label ??
        "In Progress"}
    </Badge>
  )
}

export function RoundForm({
  event,
  round,
  onSaved,
  onClose,
  onChanged,
}: {
  event: EventSummary
  round?: RoundSummary
  onSaved: (round: RoundSummary, warning: string) => void
  onClose: () => void
  onChanged: () => void
}) {
  const save = useEventSave({
    name: `${event.id}:${round?.id ?? "new-round"}`,
    schema: roundSaveSchema,
    responseSchema: CreateRoundResponse,
    request: async (input) =>
      "creationKey" in input
        ? await createRound(event.id, input)
        : await updateRound(event.id, round!.id, input),
    onSaved,
  })
  const pendingGameId =
    save.restored && "gameId" in save.restored
      ? save.restored.gameId
      : undefined
  const [record, setRecord] = useState(round)
  const [selectedId, setSelectedId] = useState(pendingGameId ?? round?.game.id)
  const [focusGame, setFocusGame] = useState(false)
  const game =
    record?.games?.find((item) => item.id === selectedId) ?? record?.game
  if (
    save.locked &&
    record &&
    pendingGameId &&
    !record.games?.some((item) => item.id === pendingGameId)
  )
    return (
      <div className="flex flex-col items-start gap-3">
        <FieldError>
          This Played Game no longer exists. Your pending correction is kept.
          Return to Events or discard this draft.
        </FieldError>
        {save.error && <FieldError>{save.error}</FieldError>}
        <Button type="button" variant="outline" onClick={onClose}>
          Back to Events
        </Button>
        <Button
          type="button"
          variant="outline"
          onClick={() => save.discard(onClose)}
        >
          Discard draft
        </Button>
      </div>
    )
  return (
    <RoundEditor
      key={`${game?.id ?? "new"}:${record?.game.version ?? 1}`}
      event={event}
      save={save}
      round={record && { ...record, number: round?.number ?? record.number }}
      game={game}
      focusGame={focusGame}
      onSelectGame={(id) => {
        setSelectedId(id)
        setFocusGame(true)
      }}
      onRoundChanged={(next, nextSelected, warning) => {
        setRecord(next)
        setSelectedId(nextSelected)
        setFocusGame(true)
        onChanged()
        if (warning) toast.warning(warning, { duration: Infinity })
      }}
      onClose={onClose}
    />
  )
}

function RoundEditor({
  event,
  round,
  save,
  onClose,
  game,
  focusGame,
  onSelectGame,
  onRoundChanged,
}: {
  event: EventSummary
  round?: RoundSummary
  game?: PlayedGameSummary
  focusGame: boolean
  save: RoundSave
  onSelectGame: (id: string) => void
  onRoundChanged: (
    round: RoundSummary,
    selectedId: string,
    warning?: string
  ) => void
  onClose: () => void
}) {
  const selectedGame = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (focusGame) selectedGame.current?.focus()
  }, [focusGame])
  const [initial] = useState(() => (save.locked ? save.restored : null))
  const formElement = useRef<HTMLFormElement>(null)
  const fields = {
    ...roundFields,
    opponentNameOverride: z
      .string()
      .trim()
      .pipe(roundFields.opponentNameOverride.unwrap()),
    opponentKeyPokemon: roundFields.opponentKeyPokemon.unwrap().unwrap(),
    firstPlayer: roundFields.firstPlayer.unwrap(),
    notes: roundFields.notes.unwrap(),
  }
  const form = useForm({
    defaultValues: {
      opponentNameOverride:
        initial?.opponentNameOverride ?? round?.opponentNameOverride ?? "",
      opponentKeyPokemon:
        initial?.opponentKeyPokemon ?? round?.opponentKeyPokemon ?? [],
      firstPlayer: initial?.firstPlayer ?? game?.firstPlayer ?? "unknown",
      notes: initial?.notes ?? game?.notes ?? "",
      result: initial?.result ?? game?.result,
    },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: async ({ value }) => {
      if (add.locked || add.busy || add.blocked || deletion.isPending) return
      const details = z.object(fields).parse(value)
      await save.save(
        round
          ? { ...details, version, gameId: game?.id }
          : { ...details, creationKey: newSubmissionId() }
      )
    },
  })
  const {
    opponentNameOverride: opponentName,
    opponentKeyPokemon: pokemon,
    firstPlayer,
    result,
  } = useStore(form.store, (state) => state.values)
  const pristine = useStore(form.store, (state) => state.isDefaultValue)
  const dirty = Boolean(round && (!pristine || initial))
  const [searchOpen, setSearchOpen] = useState(false)
  const [version] = useState(round?.game.version ?? 1)
  const finished = Boolean(game?.result)
  const sessionVersion = useDeckSessionVersion()
  const [deleting, setDeleting] = useState(false)
  const cancel = useRef<HTMLButtonElement>(null)
  const add = useEventSave({
    name: `${event.id}:${round?.id ?? "new-round"}:add-game`,
    schema: AddPlayedGameBody,
    responseSchema: AddPlayedGameResponse,
    request: (input) => addPlayedGame(event.id, round!.id, input),
    onSaved: (next, warning) => onRoundChanged(next, next.addedGameId, warning),
  })
  const deletion = useMutation({
    mutationFn: () =>
      readInSession(
        sessionVersion,
        clerkAuth.currentSessionVersion,
        async () => {
          const response = await deletePlayedGame(
            event.id,
            round!.id,
            game!.id,
            { version }
          )
          if (response.status !== 200)
            throw new PlayDeletionError(
              errorDetail(response, "Could not delete this Played Game.")
            )
          return response.data.data
        }
      ),
  })
  const disabled =
    save.locked ||
    save.busy ||
    save.blocked ||
    add.locked ||
    add.busy ||
    add.blocked ||
    deletion.isPending
  const games = round?.games ?? []
  const wins = games.filter((item) => item.result === "win").length
  const losses = games.filter((item) => item.result === "loss").length
  const canAdd =
    games.length === 1
      ? game?.result !== "double_loss"
      : games.length === 2 && wins === 1 && losses === 1

  return (
    <form
      ref={formElement}
      noValidate
      className="flex min-w-0 flex-col gap-6"
      onSubmit={(e) => {
        e.preventDefault()
        if (save.locked) void save.retry()
        else void submitValidatedForm(form)
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-xl font-semibold">
          {round ? `Round ${round.number}` : "Add Round"}
        </h2>
        {round && <ResultBadge result={round.result} />}
      </div>
      <div className="flex min-w-0 flex-col gap-1 text-sm">
        <p className="font-medium break-words">{event.name}</p>
        <p>
          Event date:{" "}
          <time dateTime={event.date}>{formatReleaseDate(event.date)}</time>
        </p>
        <p className="break-words">Played with {event.deck.displayName}</p>
        <p className="break-words">
          Key Pokémon: {event.deck.keyPokemon?.join(" / ") || "Unknown"}
        </p>
      </div>
      {round && game && (
        <div className="flex min-w-0 flex-col gap-3">
          <p className="text-sm font-medium tabular-nums">
            {games.length === 1 ? "BO1" : "BO3"} · {wins}–{losses}
          </p>
          <ToggleGroup
            aria-label="Played Game"
            variant="outline"
            size="lg"
            className="flex-wrap"
            disabled={disabled || dirty}
            value={[game.id]}
            onValueChange={(values) => {
              if (values[0]) onSelectGame(values[0])
            }}
          >
            {games.map((item) => (
              <ToggleGroupItem
                key={item.id}
                ref={item.id === game.id ? selectedGame : undefined}
                value={item.id}
                type="button"
              >
                Game {item.number} ·{" "}
                {matchResults.find((choice) => choice.value === item.result)
                  ?.label ?? "In Progress"}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
          <div className="flex flex-wrap gap-3">
            <Button
              type="button"
              variant="outline"
              disabled={
                add.busy ||
                add.blocked ||
                add.conflict ||
                save.locked ||
                save.busy ||
                save.blocked ||
                deletion.isPending ||
                dirty ||
                (!add.locked && !canAdd)
              }
              onClick={() =>
                void add.save({ version, creationKey: newSubmissionId() })
              }
            >
              {add.busy
                ? "Adding…"
                : add.locked
                  ? "Retry Add Game"
                  : "Add Game"}
            </Button>
            <Button
              type="button"
              variant="outline"
              disabled={disabled || dirty || games.length === 1}
              onClick={() => setDeleting(true)}
            >
              Delete Game {game.number}
            </Button>
          </div>
          {dirty && (
            <p className="text-sm text-muted-foreground">
              Save Round before switching, adding or deleting games.
            </p>
          )}
          {games.length === 1 && game.result === "double_loss" && (
            <p className="text-sm">
              Correct Game 1’s Double Loss to Win or Loss and save before adding
              Game 2.
            </p>
          )}
          {games.length === 2 && !canAdd && (
            <p className="text-sm text-muted-foreground">
              {round.status === "finished"
                ? "This Round is decided. No more games can be added."
                : "Game 3 is available after a 1–1 score."}
            </p>
          )}
          {add.error && <FieldError>{add.error}</FieldError>}
          {add.conflict && (
            <Button
              type="button"
              variant="outline"
              onClick={() => add.discard(onClose)}
            >
              Discard Add Game draft
            </Button>
          )}
        </div>
      )}
      <FieldSet disabled={disabled}>
        <FieldLegend>Opponent Deck</FieldLegend>
        <FieldDescription>
          Record only a game that started. Leave the opponent unknown if needed.
          No person name or account is needed.
        </FieldDescription>
        <FieldGroup>
          <form.Field
            name="opponentNameOverride"
            validators={{ onDynamic: fields.opponentNameOverride }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="round-opponent">
                  Opponent Deck name (optional)
                </FieldLabel>
                <Input
                  id="round-opponent"
                  name={field.name}
                  value={field.state.value}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid
                      ? undefined
                      : "round-opponent-error"
                  }
                  onBlur={field.handleBlur}
                  onChange={(change) => field.handleChange(change.target.value)}
                />
                <FieldError
                  id="round-opponent-error"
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
              <Field data-invalid={!field.state.meta.isValid}>
                <p className="font-medium break-words">
                  {opponentName.trim() ||
                    pokemon.join(" / ") ||
                    "Unknown Key Pokémon"}
                </p>
                {pokemon.length > 0 && (
                  <div className="flex flex-wrap gap-2">
                    {pokemon.map((name) => (
                      <Button
                        key={name}
                        type="button"
                        variant="secondary"
                        aria-label={`Remove ${name}`}
                        onClick={() =>
                          form.setFieldValue("opponentKeyPokemon", (current) =>
                            current.filter((item) => item !== name)
                          )
                        }
                      >
                        <span className="break-words whitespace-normal">
                          {name}
                        </span>
                      </Button>
                    ))}
                  </div>
                )}
                <details
                  onBlur={(e) => {
                    if (!e.currentTarget.contains(e.relatedTarget))
                      field.handleBlur()
                  }}
                  onToggle={(toggle) =>
                    setSearchOpen(toggle.currentTarget.open)
                  }
                >
                  <summary
                    aria-invalid={!field.state.meta.isValid}
                    aria-describedby={
                      field.state.meta.isValid
                        ? undefined
                        : "round-pokemon-error"
                    }
                    className="cursor-pointer rounded-sm border border-transparent px-2 py-2 text-sm font-medium underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-ring aria-invalid:border-destructive"
                  >
                    Choose opponent Key Pokémon
                  </summary>
                  {searchOpen && (
                    <KeyPokemonSearch
                      selectedNames={pokemon}
                      disabled={disabled}
                      label="Search opponent Key Pokémon"
                      onToggle={(card) =>
                        form.setFieldValue("opponentKeyPokemon", (current) =>
                          current.includes(card.name)
                            ? current.filter((name) => name !== card.name)
                            : [...current, card.name]
                        )
                      }
                    />
                  )}
                </details>
                <FieldError
                  id="round-pokemon-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
        </FieldGroup>
      </FieldSet>
      <FieldSet disabled={disabled}>
        <FieldLegend>Game {game?.number ?? 1}</FieldLegend>
        <FieldGroup>
          <form.Field
            name="firstPlayer"
            validators={{ onDynamic: fields.firstPlayer }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel id="round-first-label">Who went first</FieldLabel>
                <ToggleGroup
                  aria-labelledby="round-first-label"
                  aria-describedby={
                    field.state.meta.isValid
                      ? "round-first-help"
                      : "round-first-help round-first-error"
                  }
                  aria-invalid={!field.state.meta.isValid}
                  onBlur={field.handleBlur}
                  variant="outline"
                  size="lg"
                  disabled={disabled}
                  value={firstPlayer === "unknown" ? [] : [firstPlayer]}
                  onValueChange={(values) =>
                    field.handleChange(
                      values[0] === "owner" || values[0] === "opponent"
                        ? values[0]
                        : "unknown"
                    )
                  }
                >
                  <ToggleGroupItem value="owner" type="button">
                    Me
                  </ToggleGroupItem>
                  <ToggleGroupItem value="opponent" type="button">
                    Opponent
                  </ToggleGroupItem>
                </ToggleGroup>
                <FieldDescription id="round-first-help">
                  {firstPlayer === "unknown"
                    ? "Unknown"
                    : "Select again to clear."}
                </FieldDescription>
                <FieldError
                  id="round-first-error"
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
                <FieldLabel htmlFor="round-notes">Notes (optional)</FieldLabel>
                <textarea
                  id="round-notes"
                  rows={4}
                  name={field.name}
                  value={field.state.value}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "round-notes-error"
                  }
                  onBlur={field.handleBlur}
                  onChange={(change) => field.handleChange(change.target.value)}
                  className="min-h-24 w-full resize-y rounded-xl border border-input bg-input/50 px-3 py-2 text-base outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20"
                />
                <FieldError
                  id="round-notes-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="result" validators={{ onDynamic: fields.result }}>
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel id="round-result-label">Result</FieldLabel>
                <ToggleGroup
                  aria-labelledby="round-result-label"
                  aria-describedby={
                    field.state.meta.isValid
                      ? "round-result-help"
                      : "round-result-help round-result-error"
                  }
                  aria-invalid={!field.state.meta.isValid}
                  onBlur={field.handleBlur}
                  variant="outline"
                  size="lg"
                  className="flex-wrap"
                  disabled={disabled}
                  value={result ? [result] : []}
                  onValueChange={(values) => {
                    const next = matchResults.find(
                      (item) => item.value === values[0]
                    )?.value
                    // A finished Played Game can change its result but not lose it.
                    if (next || !finished) form.setFieldValue("result", next)
                  }}
                >
                  {matchResults
                    .filter(
                      (item) => games.length < 2 || item.value !== "double_loss"
                    )
                    .map((item) => (
                      <ToggleGroupItem
                        key={item.value}
                        value={item.value}
                        type="button"
                      >
                        {item.label}
                      </ToggleGroupItem>
                    ))}
                </ToggleGroup>
                <FieldDescription id="round-result-help">
                  {finished
                    ? "Choose another result to correct this Played Game."
                    : games.length < 2
                      ? "No selection means In Progress. Select again to clear. Saving a result finishes this Round."
                      : "No selection means this Played Game is In Progress. Select again to clear."}{" "}
                  {games.length < 2
                    ? "Double Loss means both players lose."
                    : "BO3 accepts Win and Loss only. The Round finishes at two wins with no unfinished game."}
                </FieldDescription>
                <FieldError
                  id="round-result-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <ResultBadge result={result} />
        </FieldGroup>
      </FieldSet>
      <SaveActions
        save={{
          ...save,
          blocked:
            save.blocked ||
            add.locked ||
            add.busy ||
            add.blocked ||
            deletion.isPending,
        }}
        label="Save Round"
        onClose={onClose}
      />
      {round && game && deleting && (
        <AlertDialog
          open
          onOpenChange={(open) => {
            if (!open && !deletion.isPending) setDeleting(false)
          }}
        >
          <AlertDialogContent initialFocus={cancel}>
            <AlertDialogHeader>
              <AlertDialogTitle>Delete Game {game.number}?</AlertDialogTitle>
              <AlertDialogDescription>
                This permanently removes only Game {game.number}, including its
                notes and result. Remaining games will be renumbered and the
                Round result will update.
                {games.length === 2 ? " The Round will return to BO1." : ""} The
                Event and Decks will stay. This cannot be undone.
              </AlertDialogDescription>
            </AlertDialogHeader>
            {deletion.isError && (
              <FieldError>
                {deletion.error instanceof PlayDeletionError
                  ? deletion.error.message
                  : "Could not delete this Played Game."}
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
                    onSuccess: (next) => {
                      if (
                        sessionVersion === clerkAuth.currentSessionVersion()
                      ) {
                        const remaining = next.games ?? [next.game]
                        onRoundChanged(
                          next,
                          remaining[
                            Math.min(game.number - 1, remaining.length - 1)
                          ].id
                        )
                      }
                    },
                  })
                }
              >
                {deletion.isPending ? "Deleting…" : "Delete Game"}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
      <p className="max-w-prose text-sm text-muted-foreground">
        For personal tracking, not tournament rulings. Follow event staff rules
        on phone use during play.
      </p>
    </form>
  )
}
