import { useEffect, useRef, useState } from "react"
import { RiCloseLine } from "@remixicon/react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { KeyPokemonSearch } from "@/components/decks/key-pokemon-search"
import { Button, buttonVariants } from "@/components/ui/button"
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
import { Separator } from "@/components/ui/separator"
import {
  createPlayedMatch,
  finishPlayedMatch,
  updatePlayedMatch,
} from "@/generated/endpoints/matches/matches"
import type { PlayedMatchSummary } from "@/generated/models"
import { clerkAuth } from "@/lib/clerk-auth"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import {
  matchResults,
  playedMatchKeys,
  useMatchDeckChoices,
} from "@/lib/played-matches"
import { readInSession } from "@/lib/session"

const firstPlayers: {
  value: PlayedMatchSummary["firstPlayer"]
  label: string
}[] = [
  { value: "unknown", label: "Unknown" },
  { value: "owner", label: "You" },
  { value: "opponent", label: "Opponent" },
]

export function MatchForm({ match }: { match?: PlayedMatchSummary }) {
  const [deckId, setDeckId] = useState(match?.deck.id ?? "")
  const recordVersion = useRef(match?.version ?? 1)
  const [creationKey] = useState(() =>
    match
      ? ""
      : Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
          byte.toString(16).padStart(2, "0")
        ).join("")
  )
  const [creationUncertain, setCreationUncertain] = useState(false)
  const savedBeforeFinish = useRef(false)
  const [playedDate, setPlayedDate] = useState(() => {
    if (match) return match.playedDate
    const now = new Date()
    return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`
  })
  const [eventName, setEventName] = useState(match?.eventName ?? "")
  const [firstPlayer, setFirstPlayer] = useState(
    match?.firstPlayer ?? "unknown"
  )
  const [notes, setNotes] = useState(match?.notes ?? "")
  const [opponentName, setOpponentName] = useState(
    match?.opponentNameOverride ?? ""
  )
  const [opponentPokemon, setOpponentPokemon] = useState<string[]>(
    match?.opponentKeyPokemon ?? []
  )
  const [searchOpen, setSearchOpen] = useState(false)
  const [result, setResult] = useState<
    (typeof matchResults)[number]["value"] | null
  >(null)
  const [resultError, setResultError] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)
  const errorRef = useRef<HTMLParagraphElement>(null)
  const resultRef = useRef<HTMLButtonElement>(null)
  const version = useDeckSessionVersion()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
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

  const mutation = useMutation({
    mutationFn: async (finish: boolean) => {
      savedBeforeFinish.current = false
      const data = {
        deckId,
        playedDate,
        eventName: eventName.trim(),
        firstPlayer,
        notes,
        opponentNameOverride: opponentName.trim(),
        opponentKeyPokemon: opponentPokemon,
      }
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
      if (clerkAuth.currentSessionVersion() !== version) return
      if (
        (response.status !== 200 && response.status !== 201) ||
        !("data" in response.data)
      ) {
        setCreationUncertain(false)
        setError(
          savedBeforeFinish.current
            ? `Details saved, but Finish was not confirmed. ${errorDetail(response, "Reload this Match before trying again.") ?? "Reload this Match before trying again."}`
            : (errorDetail(response, "Could not save this Match.") ??
                "Could not save this Match.")
        )
        return
      }
      const record = response.data.data
      if (finish) await cacheMatch(record)
      if (clerkAuth.currentSessionVersion() !== version) return
      setSaved(true)
      if (!match)
        void navigate({
          to: "/matches/$matchId",
          params: { matchId: record.id },
        })
    },
    onError: () => {
      if (clerkAuth.currentSessionVersion() !== version) return
      if (!match) setCreationUncertain(true)
      setError(
        !match
          ? "Save was not confirmed. Your details are locked for a safe retry. Retry save to open the saved Match, or save it if it did not commit."
          : savedBeforeFinish.current
            ? "Details saved, but Finish was not confirmed. Reload this Match before trying again."
            : "Could not reach the backend. Try saving again."
      )
    },
  })
  const fieldsDisabled = mutation.isPending || creationUncertain

  return (
    <form
      className="flex min-w-0 flex-col gap-7"
      onChange={() => setSaved(false)}
      onSubmit={(event) => {
        event.preventDefault()
        if (mutation.isPending) return
        const submitter =
          event.nativeEvent instanceof SubmitEvent
            ? event.nativeEvent.submitter
            : null
        const finish =
          submitter instanceof HTMLButtonElement && submitter.value === "finish"
        setResultError(false)
        if (!deckId) {
          setError("Choose your Deck before saving.")
          return
        }
        if (finish && !result) {
          setError(null)
          setResultError(true)
          resultRef.current?.focus()
          return
        }
        setError(null)
        setSaved(false)
        mutation.mutate(finish)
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
          <Field>
            <FieldLabel htmlFor="match-deck">Your Deck</FieldLabel>
            <Select
              items={deckOptions}
              value={deckId || null}
              onValueChange={(value) => {
                setDeckId(value ?? "")
                setSaved(false)
              }}
            >
              <SelectTrigger id="match-deck" className="w-full">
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
                {match.deck.keyPokemon?.join(" / ")}. Later Deck edits do not
                change this record.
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
                <p role="alert">Could not load your Decks.</p>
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
          </Field>
          <Field>
            <FieldLabel htmlFor="match-date">Played date</FieldLabel>
            <Input
              id="match-date"
              type="date"
              value={playedDate}
              required
              onChange={(event) => setPlayedDate(event.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="match-event">Event name (optional)</FieldLabel>
            <Input
              id="match-event"
              value={eventName}
              maxLength={200}
              onChange={(event) => setEventName(event.target.value)}
            />
          </Field>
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
          <Field>
            <FieldLabel htmlFor="opponent-name">
              Opponent Deck name (optional)
            </FieldLabel>
            <Input
              id="opponent-name"
              value={opponentName}
              maxLength={200}
              onChange={(event) => setOpponentName(event.target.value)}
            />
          </Field>
          <div className="flex min-w-0 flex-col gap-3">
            <div>
              <p className="font-medium break-words">
                {opponentName.trim() || pokemonText || "Unknown Key Pokémon"}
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
                      setOpponentPokemon((current) =>
                        current.filter((item) => item !== name)
                      )
                      setSaved(false)
                    }}
                  >
                    <span className="break-words whitespace-normal">
                      {name}
                    </span>
                    <RiCloseLine data-icon="inline-end" aria-hidden="true" />
                  </Button>
                ))}
              </div>
            )}
          </div>
          <details
            onToggle={(event) => setSearchOpen(event.currentTarget.open)}
          >
            <summary className="cursor-pointer py-2 text-sm font-medium underline underline-offset-4">
              Choose opponent Key Pokémon
            </summary>
            {searchOpen && (
              <KeyPokemonSearch
                selectedNames={opponentPokemon}
                disabled={fieldsDisabled}
                label="Search opponent Key Pokémon"
                onToggle={(card) => {
                  setOpponentPokemon((current) =>
                    current.includes(card.name)
                      ? current.filter((name) => name !== card.name)
                      : [...current, card.name]
                  )
                  setSaved(false)
                }}
              />
            )}
          </details>
        </FieldGroup>
      </FieldSet>
      <Separator />
      <FieldSet disabled={fieldsDisabled}>
        <FieldLegend>Play notes</FieldLegend>
        <FieldGroup>
          <Field>
            <FieldLabel htmlFor="match-first">Who went first</FieldLabel>
            <Select
              items={firstPlayers}
              value={firstPlayer}
              onValueChange={(value) => {
                setFirstPlayer(value ?? "unknown")
                setSaved(false)
              }}
            >
              <SelectTrigger id="match-first" className="w-full">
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
          </Field>
          <Field>
            <FieldLabel htmlFor="match-notes">Notes (optional)</FieldLabel>
            <textarea
              id="match-notes"
              value={notes}
              maxLength={10000}
              rows={4}
              onChange={(event) => setNotes(event.target.value)}
              className="min-h-24 w-full resize-y rounded-xl border border-input bg-input/50 px-3 py-2 text-base outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring"
            />
          </Field>
        </FieldGroup>
      </FieldSet>
      {error && (
        <p
          ref={errorRef}
          role="alert"
          tabIndex={-1}
          className="text-sm font-medium outline-offset-4"
        >
          {error}
        </p>
      )}
      <p role="status" className="text-sm">
        {saved
          ? "Match saved. Still In Progress until you select Finish Match."
          : ""}
      </p>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={mutation.isPending}>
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
              <Field data-invalid={resultError}>
                <FieldLabel htmlFor="match-result">Result</FieldLabel>
                <Select
                  items={matchResults}
                  value={result}
                  onValueChange={(value) => {
                    setResult(value)
                    setResultError(false)
                  }}
                >
                  <SelectTrigger
                    ref={resultRef}
                    id="match-result"
                    aria-invalid={resultError}
                    aria-describedby={
                      resultError ? "match-result-error" : undefined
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
                {resultError && (
                  <p id="match-result-error" role="alert" className="text-sm">
                    Choose Win, Loss or Double Loss before finishing.
                  </p>
                )}
              </Field>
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
