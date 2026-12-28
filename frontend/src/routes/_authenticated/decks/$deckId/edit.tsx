import { createFileRoute } from "@tanstack/react-router"
import { DeckForm } from "@/components/decks/deck-form"
import { Breadcrumbs } from "@/components/layout/breadcrumbs"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { errorDetail } from "@/lib/collections"
import { useDeck } from "@/lib/decks"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/decks/$deckId/edit")({
  head: () => pageHead("Edit Deck"),
  component: EditDeckPage,
})

function EditDeckPage() {
  const { deckId } = Route.useParams()
  const query = useDeck(deckId)
  const deck = query.data?.status === 200 ? query.data.data.data : undefined
  const error = errorDetail(query.data, "Could not load this Deck.")

  return (
    <PageContainer>
      <Breadcrumbs
        crumbs={[
          { label: "Decks", link: { to: "/decks" } },
          { label: "Edit Deck" },
        ]}
      />
      <PageHeader
        title="Edit Deck"
        description="Update the name or choose different Key Pokémon."
      />
      {query.isPending && (
        <Skeleton className="h-64" aria-label="Loading Deck" />
      )}
      {(query.isError || error) && (
        <div className="flex flex-col items-start gap-3">
          <p role="alert" className="text-sm text-destructive">
            {error ?? "Could not reach the backend."}
          </p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            Retry
          </Button>
        </div>
      )}
      {deck && <DeckForm key={deck.id} deck={deck} />}
    </PageContainer>
  )
}
