import { useId, useState } from "react"
import { useDebouncer } from "@tanstack/react-pacer"
import { RiCheckLine } from "@remixicon/react"
import { InfiniteCardResults } from "@/components/catalog/infinite-card-results"
import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import type { CardSummary } from "@/generated/models"
import { useKeyPokemon } from "@/lib/decks"
import { useInfiniteCardResultsProps } from "@/lib/infinite-catalog-cards"

export function KeyPokemonSearch({
  selectedNames,
  onToggle,
  disabled = false,
  label = "Search Key Pokémon",
  inputRef,
  onBlur,
  invalid,
  describedBy,
}: {
  selectedNames: string[]
  onToggle: (card: CardSummary) => void
  disabled?: boolean
  label?: string
  inputRef?: React.Ref<HTMLInputElement>
  onBlur?: () => void
  invalid?: boolean
  describedBy?: string
}) {
  const id = useId()
  const [text, setText] = useState("")
  const [search, setSearch] = useState("")
  const debouncer = useDebouncer(setSearch, { wait: 250 })
  const query = useKeyPokemon(search)
  const results = useInfiniteCardResultsProps(query)

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <search>
        <Field data-invalid={invalid}>
          <FieldLabel htmlFor={id}>{label}</FieldLabel>
          <Input
            ref={inputRef}
            onBlur={onBlur}
            aria-invalid={invalid ?? false}
            aria-describedby={describedBy}
            id={id}
            type="search"
            value={text}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            placeholder="Search a printed Pokémon name"
            disabled={disabled}
            onChange={(event) => {
              setText(event.target.value)
              debouncer.maybeExecute(event.target.value)
            }}
          />
        </Field>
      </search>
      <InfiniteCardResults
        {...results}
        emptyMessage="No Pokémon found. Try another name."
        renderControl={(card) => {
          const selected = selectedNames.includes(card.name)
          return (
            <Button
              type="button"
              variant={selected ? "secondary" : "outline"}
              aria-pressed={selected}
              aria-label={`${selected ? "Selected" : "Select"} ${card.name}`}
              disabled={disabled}
              // Deck validation on search blur can move Select before mouseup.
              onMouseDown={(event) => {
                if (
                  event.button === 0 &&
                  onBlur &&
                  document.activeElement?.id === id
                )
                  event.preventDefault()
              }}
              onClick={() => onToggle(card)}
            >
              {selected && (
                <RiCheckLine data-icon="inline-start" aria-hidden="true" />
              )}
              {selected ? "Selected" : "Select"}
            </Button>
          )
        }}
      />
      {query.isError && (
        <Button
          type="button"
          variant="outline"
          className="self-start"
          onClick={() => void query.refetch()}
        >
          Retry search
        </Button>
      )}
    </div>
  )
}
