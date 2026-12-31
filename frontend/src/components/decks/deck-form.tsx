import { useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import { z } from "zod"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { RiCloseLine } from "@remixicon/react"
import { KeyPokemonSearch } from "@/components/decks/key-pokemon-search"
import { Button, buttonVariants } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { createDeck, updateDeck } from "@/generated/endpoints/decks/decks"
import {
  CreateDeckBody,
  UpdateDeckBody,
  createDeckBodyNameOverrideMax,
} from "@/generated/endpoints/decks/decks.zod"
import type { DeckBody, DeckKeyPokemon, DeckSummary } from "@/generated/models"
import { errorDetail } from "@/lib/collections"
import { useDeckSessionVersion } from "@/lib/decks"
import { clerkAuth } from "@/lib/clerk-auth"
import { readInSession } from "@/lib/session"
import {
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"

export function DeckForm({ deck }: { deck?: DeckSummary }) {
  const [error, setError] = useState<string | null>(null)
  const searchRef = useRef<HTMLInputElement>(null)
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const version = useDeckSessionVersion()
  const mutation = useMutation({
    mutationFn: async (data: DeckBody) => {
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
    onError: () => {
      if (clerkAuth.currentSessionVersion() === version)
        setError("Could not reach the backend. Try saving again.")
    },
  })

  const formElement = useRef<HTMLFormElement>(null)
  const requestSchema = deck ? UpdateDeckBody : CreateDeckBody
  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: fields } = requestSchema
  const form = useForm({
    defaultValues: {
      nameOverride: deck?.nameOverride ?? "",
      keyPokemon: deck?.keyPokemon ?? [],
    },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    listeners: { onChange: () => setError(null) },
    onSubmitInvalid: () => {
      if (!form.getFieldMeta("keyPokemon")?.isValid) searchRef.current?.focus()
      else
        formElement.current
          ?.querySelector<HTMLElement>('[aria-invalid="true"]')
          ?.focus()
    },
    onSubmit: ({ value }) => {
      if (mutation.isPending) return
      setError(null)
      mutation.mutate(
        requestSchema.parse({
          nameOverride: value.nameOverride.trim(),
          keyPokemonCardIds: value.keyPokemon.flatMap((pokemon) =>
            pokemon.card ? [pokemon.card.id] : []
          ),
        })
      )
    },
  })
  const { keyPokemon: selected, nameOverride } = useStore(
    form.store,
    (state) => state.values
  )
  const defaultName = selected.map((pokemon) => pokemon.name).join(" / ")

  return (
    <form.Field
      name="keyPokemon"
      validators={{
        onDynamic: ({ value }: { value: DeckKeyPokemon[] }) => {
          if (value.some((pokemon) => !pokemon.card))
            return {
              message:
                "A selected Pokémon is no longer in the published catalog. Remove it or choose another before saving.",
            }
          if (
            !fields.keyPokemonCardIds.safeParse(
              value.map((pokemon) => pokemon.card!.id)
            ).success
          )
            return { message: "Choose at least one Key Pokémon." }
          return undefined
        },
      }}
      listeners={{ onChange: revalidateBlurredField }}
    >
      {(pokemonField) => (
        <div className="flex flex-col gap-8">
          <form
            ref={formElement}
            noValidate
            onSubmit={(event) => {
              event.preventDefault()
              if (!mutation.isPending) void submitValidatedForm(form)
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
                        pokemonField.handleChange(
                          selected.filter((item) => item.name !== pokemon.name)
                        )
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
              <FieldError
                id="deck-pokemon-error"
                errors={pokemonField.state.meta.errors}
              />
              <FieldGroup>
                <form.Field
                  name="nameOverride"
                  validators={{
                    onDynamic: z
                      .string()
                      .trim()
                      .pipe(fields.nameOverride.unwrap()),
                  }}
                  listeners={{ onChange: revalidateBlurredField }}
                >
                  {(field) => (
                    <Field data-invalid={!field.state.meta.isValid}>
                      <FieldLabel htmlFor="deck-name">
                        Deck name (optional)
                      </FieldLabel>
                      <Input
                        id="deck-name"
                        name={field.name}
                        value={field.state.value}
                        maxLength={createDeckBodyNameOverrideMax}
                        onBlur={field.handleBlur}
                        onChange={(event) =>
                          field.handleChange(event.target.value)
                        }
                        aria-invalid={!field.state.meta.isValid}
                        aria-describedby={
                          field.state.meta.isValid
                            ? "deck-name-help"
                            : "deck-name-help deck-name-error"
                        }
                      />
                      <FieldDescription id="deck-name-help">
                        Leave blank to use the Key Pokémon names.
                      </FieldDescription>
                      <FieldError
                        id="deck-name-error"
                        errors={field.state.meta.errors}
                      />
                    </Field>
                  )}
                </form.Field>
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
            {error && <FieldError>{error}</FieldError>}
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={mutation.isPending}>
                {mutation.isPending
                  ? "Saving..."
                  : deck
                    ? "Save changes"
                    : "Create Deck"}
              </Button>
              <Link
                to="/decks"
                className={buttonVariants({ variant: "outline" })}
              >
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
              onBlur={pokemonField.handleBlur}
              invalid={!pokemonField.state.meta.isValid}
              describedBy={
                pokemonField.state.meta.isValid
                  ? undefined
                  : "deck-pokemon-error"
              }
              selectedNames={selected.map((pokemon) => pokemon.name)}
              disabled={mutation.isPending}
              onToggle={(card) => {
                pokemonField.handleChange(
                  selected.some((pokemon) => pokemon.name === card.name)
                    ? selected.filter((pokemon) => pokemon.name !== card.name)
                    : [...selected, { name: card.name, card }]
                )
              }}
            />
          </section>
        </div>
      )}
    </form.Field>
  )
}
