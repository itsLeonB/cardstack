import { useRef, useState } from "react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { RiCloseLine } from "@remixicon/react"
import { KeyPokemonSearch } from "@/components/decks/key-pokemon-search"
import { Button, buttonVariants } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { createDeck, updateDeck } from "@/generated/endpoints/decks/decks"
import type { DeckKeyPokemon, DeckSummary } from "@/generated/models"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import { clerkAuth } from "@/lib/clerk-auth"
import { readInSession } from "@/lib/session"

export function DeckForm({ deck }: { deck?: DeckSummary }) {
  const [selected, setSelected] = useState<DeckKeyPokemon[]>(
    deck?.keyPokemon ?? []
  )
  const [nameOverride, setNameOverride] = useState(deck?.nameOverride ?? "")
  const [error, setError] = useState<string | null>(null)
  const searchRef = useRef<HTMLInputElement>(null)
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const defaultName = selected.map((pokemon) => pokemon.name).join(" / ")
  const version = useDeckSessionVersion()
  const mutation = useMutation({
    mutationFn: async () => {
      const data = {
        nameOverride: nameOverride.trim(),
        keyPokemonCardIds: selected.flatMap((pokemon) =>
          pokemon.card ? [pokemon.card.id] : []
        ),
      }
      return readInSession(
        version,
        clerkAuth.currentSessionVersion,
        async () => (deck ? updateDeck(deck.id, data) : createDeck(data))
      )
    },
    onSuccess: (response) => {
      if (clerkAuth.currentSessionVersion() !== version) return
      if (
        (response.status !== 200 && response.status !== 201) ||
        !("data" in response.data)
      ) {
        setError(
          errorDetail(response, "Could not save this Deck.") ??
            "Could not save this Deck."
        )
        return
      }
      queryClient.setQueryData(["decks", version, response.data.data.id], {
        ...response,
        status: 200,
      })
      void queryClient.invalidateQueries({
        queryKey: ["decks", version, "list"],
      })
      void navigate({ to: "/decks" })
    },
    onError: () => setError("Could not reach the backend. Try saving again."),
  })

  return (
    <div className="flex flex-col gap-8">
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (mutation.isPending) return
          if (selected.length === 0) {
            setError("Choose at least one Key Pokémon.")
            searchRef.current?.focus()
            return
          }
          if (selected.some((pokemon) => !pokemon.card)) {
            setError(
              "A selected Pokémon is no longer in the published catalog. Remove it or choose another before saving."
            )
            return
          }
          setError(null)
          mutation.mutate()
        }}
        className="flex flex-col gap-6 rounded-xl border p-4 sm:p-6"
      >
        <fieldset
          disabled={mutation.isPending}
          className="flex min-w-0 flex-col gap-4"
        >
          <legend className="mb-3 font-medium">Key Pokémon</legend>
          <p className="text-sm text-muted-foreground">
            Choose one or more Pokémon below. Different prints with the same
            full name count as one choice.
          </p>
          <div
            className="flex flex-wrap gap-2"
            aria-live="polite"
            aria-label="Selected Key Pokémon"
          >
            {selected.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No Key Pokémon selected yet.
              </p>
            ) : (
              selected.map((pokemon) => (
                <Button
                  key={pokemon.name}
                  type="button"
                  variant="secondary"
                  aria-label={`Remove ${pokemon.name}`}
                  onClick={() => {
                    setSelected((current) =>
                      current.filter((item) => item.name !== pokemon.name)
                    )
                    setError(null)
                  }}
                >
                  <span className="min-w-0 break-words whitespace-normal">
                    {pokemon.name}
                    {!pokemon.card && " (unavailable)"}
                  </span>
                  <RiCloseLine data-icon="inline-end" aria-hidden="true" />
                </Button>
              ))
            )}
          </div>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="deck-name">Deck name (optional)</FieldLabel>
              <Input
                id="deck-name"
                name="nameOverride"
                value={nameOverride}
                maxLength={200}
                onChange={(event) => setNameOverride(event.target.value)}
                aria-describedby="deck-name-help"
              />
              <FieldDescription id="deck-name-help">
                Leave blank to use the Key Pokémon names.
              </FieldDescription>
            </Field>
          </FieldGroup>
          <div className="flex min-w-0 flex-col gap-1" aria-live="polite">
            <p className="font-medium break-words">
              {nameOverride.trim() || defaultName || "Your Deck name"}
            </p>
            {nameOverride.trim() && defaultName && (
              <p className="text-sm break-words text-muted-foreground">
                {defaultName}
              </p>
            )}
          </div>
        </fieldset>
        {error && (
          <p role="alert" className="text-sm font-medium text-foreground">
            {error}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={mutation.isPending}>
            {mutation.isPending
              ? "Saving..."
              : deck
                ? "Save changes"
                : "Create Deck"}
          </Button>
          <Link to="/decks" className={buttonVariants({ variant: "outline" })}>
            Cancel
          </Link>
        </div>
      </form>

      <section
        aria-labelledby="pokemon-search-heading"
        className="flex flex-col gap-4"
      >
        <h2 id="pokemon-search-heading" className="text-lg font-medium">
          Choose Key Pokémon
        </h2>
        <KeyPokemonSearch
          inputRef={searchRef}
          selectedNames={selected.map((pokemon) => pokemon.name)}
          disabled={mutation.isPending}
          onToggle={(card) => {
            setSelected((current) =>
              current.some((pokemon) => pokemon.name === card.name)
                ? current.filter((pokemon) => pokemon.name !== card.name)
                : [...current, { name: card.name, card }]
            )
            setError(null)
          }}
        />
      </section>
    </div>
  )
}
