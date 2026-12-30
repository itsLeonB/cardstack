import { useState } from "react"
import { z } from "zod"
import { KeyPokemonSearch } from "@/components/decks/key-pokemon-search"
import { SaveActions } from "@/components/matches/event-form"
import { Badge } from "@/components/ui/badge"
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
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { createRound, updateRound } from "@/generated/endpoints/events/events"
import {
  CreateRoundBody,
  UpdateRoundBody,
} from "@/generated/endpoints/events/events.zod"
import type { EventSummary, RoundSummary } from "@/generated/models"
import { matchResults } from "@/lib/played-matches"
import { useEventSave } from "@/lib/use-event-save"
import { newSubmissionId } from "@/lib/submission-id"

const roundSaveSchema = z.union([CreateRoundBody, UpdateRoundBody])
const firstPlayers = [
  { value: "unknown", label: "Unknown" },
  { value: "owner", label: "Me" },
  { value: "opponent", label: "Opponent" },
]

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
}: {
  event: EventSummary
  round?: RoundSummary
  onSaved: (round: RoundSummary, warning: string) => void
  onClose: () => void
}) {
  const save = useEventSave({
    name: `${event.id}:${round?.id ?? "new-round"}`,
    schema: roundSaveSchema,
    request: async (input) =>
      "creationKey" in input
        ? await createRound(event.id, input)
        : await updateRound(event.id, round!.id, input),
    onSaved: (response, warning) => {
      if (
        (response.status === 200 || response.status === 201) &&
        "data" in response.data
      )
        onSaved(response.data.data, warning)
    },
  })
  const initial = save.restored
  const [opponentName, setOpponentName] = useState(
    initial?.opponentNameOverride ?? round?.opponentNameOverride ?? ""
  )
  const [pokemon, setPokemon] = useState(
    initial?.opponentKeyPokemon ?? round?.opponentKeyPokemon ?? []
  )
  const [firstPlayer, setFirstPlayer] = useState(
    initial?.firstPlayer ?? round?.game.firstPlayer ?? "unknown"
  )
  const [notes, setNotes] = useState(initial?.notes ?? round?.game.notes ?? "")
  const [result, setResult] = useState<
    "in_progress" | "win" | "loss" | "double_loss"
  >(initial?.result ?? round?.game.result ?? "in_progress")
  const [searchOpen, setSearchOpen] = useState(false)
  const [version] = useState(round?.game.version ?? 1)
  const readonly = round?.status === "finished" && !initial
  const disabled = readonly || save.locked || save.busy || save.blocked

  return (
    <form
      className="flex min-w-0 flex-col gap-6"
      onSubmit={(submitEvent) => {
        submitEvent.preventDefault()
        if (readonly) return
        const details = {
          opponentNameOverride: opponentName.trim(),
          opponentKeyPokemon: pokemon,
          firstPlayer,
          notes,
          result: result === "in_progress" ? undefined : result,
        }
        void save.save(
          round
            ? { ...details, version }
            : { ...details, creationKey: newSubmissionId() }
        )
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
          Event date: <time dateTime={event.date}>{event.date}</time>
        </p>
        <p className="break-words">Recorded Deck: {event.deck.displayName}</p>
        <p className="break-words">
          Key Pokémon: {event.deck.keyPokemon?.join(" / ") || "Unknown"}
        </p>
      </div>
      {readonly ? (
        <>
          <h3 className="font-medium">Game 1</h3>
          <ResultBadge result={round.game.result} />
          <dl className="grid min-w-0 gap-3 text-sm">
            <div>
              <dt className="font-medium">Opponent Deck</dt>
              <dd className="break-words">
                {round.opponentDisplayName || "Unknown Key Pokémon"}
              </dd>
            </div>
            <div>
              <dt className="font-medium">Key Pokémon</dt>
              <dd className="break-words">
                {round.opponentKeyPokemon?.join(" / ") || "Unknown"}
              </dd>
            </div>
            <div>
              <dt className="font-medium">Who went first</dt>
              <dd>
                {
                  firstPlayers.find(
                    (player) => player.value === round.game.firstPlayer
                  )?.label
                }
              </dd>
            </div>
            <div>
              <dt className="font-medium">Notes</dt>
              <dd className="break-words whitespace-pre-wrap">
                {round.game.notes || "No notes."}
              </dd>
            </div>
          </dl>
          <p className="text-sm">This Round is finished and read-only.</p>
          <Button type="button" variant="outline" onClick={onClose}>
            Back to Events
          </Button>
        </>
      ) : (
        <>
          <FieldSet disabled={disabled}>
            <FieldLegend>Opponent Deck</FieldLegend>
            <FieldDescription>
              Record only a game that started. Leave the opponent unknown if
              needed. No person name or account is needed.
            </FieldDescription>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="round-opponent">
                  Opponent Deck name (optional)
                </FieldLabel>
                <Input
                  id="round-opponent"
                  value={opponentName}
                  maxLength={200}
                  onChange={(change) => setOpponentName(change.target.value)}
                />
              </Field>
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
                        setPokemon((current) =>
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
                onToggle={(toggle) => setSearchOpen(toggle.currentTarget.open)}
              >
                <summary className="cursor-pointer rounded-sm py-2 text-sm font-medium underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-ring">
                  Choose opponent Key Pokémon
                </summary>
                {searchOpen && (
                  <KeyPokemonSearch
                    selectedNames={pokemon}
                    disabled={disabled}
                    label="Search opponent Key Pokémon"
                    onToggle={(card) =>
                      setPokemon((current) =>
                        current.includes(card.name)
                          ? current.filter((name) => name !== card.name)
                          : [...current, card.name]
                      )
                    }
                  />
                )}
              </details>
            </FieldGroup>
          </FieldSet>
          <FieldSet disabled={disabled}>
            <FieldLegend>Game 1</FieldLegend>
            <FieldGroup>
              <Field>
                <FieldLabel id="round-first-label">Who went first</FieldLabel>
                <ToggleGroup
                  aria-labelledby="round-first-label"
                  aria-describedby="round-first-help"
                  variant="outline"
                  size="lg"
                  disabled={disabled}
                  value={firstPlayer === "unknown" ? [] : [firstPlayer]}
                  onValueChange={(values) =>
                    setFirstPlayer(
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
              </Field>
              <Field>
                <FieldLabel htmlFor="round-notes">Notes (optional)</FieldLabel>
                <textarea
                  id="round-notes"
                  rows={4}
                  maxLength={10000}
                  value={notes}
                  onChange={(change) => setNotes(change.target.value)}
                  className="min-h-24 w-full resize-y rounded-xl border border-input bg-input/50 px-3 py-2 text-base outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring"
                />
              </Field>
              <Field>
                <FieldLabel id="round-result-label">Result</FieldLabel>
                <ToggleGroup
                  aria-labelledby="round-result-label"
                  aria-describedby="round-result-help"
                  variant="outline"
                  size="lg"
                  className="flex-wrap"
                  disabled={disabled}
                  value={result === "in_progress" ? [] : [result]}
                  onValueChange={(values) =>
                    setResult(
                      matchResults.find((item) => item.value === values[0])
                        ?.value ?? "in_progress"
                    )
                  }
                >
                  {matchResults.map((item) => (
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
                  No selection means In Progress. Select again to clear. Saving
                  Win, Loss or Double Loss finishes this Round and makes it
                  read-only. Double Loss means both players lose.
                </FieldDescription>
              </Field>
              <ResultBadge
                result={result === "in_progress" ? undefined : result}
              />
            </FieldGroup>
          </FieldSet>
          <SaveActions save={save} label="Save Round" onClose={onClose} />
        </>
      )}
      <p className="max-w-prose text-sm text-muted-foreground">
        For personal tracking, not tournament rulings. Follow event staff rules
        on phone use during play.
      </p>
    </form>
  )
}
