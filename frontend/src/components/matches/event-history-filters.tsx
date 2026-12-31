import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type { EventSelection } from "./event-workspace"
import { useMatchDeckChoices } from "@/lib/played-matches"

export function EventHistoryFilters({
  selection,
  onSelect,
}: {
  selection: EventSelection
  onSelect: (selection: EventSelection) => void
}) {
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
  if (
    selection.deckId &&
    !options.some((option) => option.value === selection.deckId)
  )
    options.push({ value: selection.deckId, label: "Saved Deck" })
  const failed =
    choices.isError || choices.data?.pages.some((page) => page.status !== 200)
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end gap-3">
        <Field className="min-w-0 sm:w-64">
          <FieldLabel htmlFor="history-deck">Filter by Deck</FieldLabel>
          <Select
            value={selection.deckId ?? "all"}
            onValueChange={(value) =>
              onSelect({
                ...selection,
                deckId: value === "all" || !value ? undefined : value,
              })
            }
          >
            <SelectTrigger id="history-deck" className="w-full">
              <SelectValue>
                {(value: string) =>
                  options.find((option) => option.value === value)?.label ??
                  "All Decks"
                }
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="all">All Decks</SelectItem>
                {options.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
        </Field>
        <Field className="min-w-0 sm:w-48">
          <FieldLabel htmlFor="history-status">Round status</FieldLabel>
          <Select
            value={selection.status ?? "all"}
            onValueChange={(value) =>
              onSelect({
                ...selection,
                status:
                  value === "in_progress" || value === "finished"
                    ? value
                    : undefined,
              })
            }
          >
            <SelectTrigger id="history-status" className="w-full">
              <SelectValue>
                {(value: string) =>
                  value === "finished"
                    ? "Finished"
                    : value === "in_progress"
                      ? "In Progress"
                      : "All Rounds"
                }
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="all">All Rounds</SelectItem>
                <SelectItem value="in_progress">In Progress</SelectItem>
                <SelectItem value="finished">Finished</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
        </Field>
        {(selection.deckId || selection.status) && (
          <Button
            variant="outline"
            onClick={() =>
              onSelect({ ...selection, deckId: undefined, status: undefined })
            }
          >
            Clear filters
          </Button>
        )}
      </div>
      {failed && (
        <div className="flex flex-wrap items-center gap-3">
          <p role="alert">Could not load Deck filters.</p>
          <Button variant="outline" onClick={() => void choices.refetch()}>
            Retry Decks
          </Button>
        </div>
      )}
      {choices.hasNextPage && (
        <Button
          variant="outline"
          className="self-start"
          disabled={choices.isFetching}
          onClick={() => void choices.fetchNextPage()}
        >
          Load more Decks
        </Button>
      )}
    </div>
  )
}
