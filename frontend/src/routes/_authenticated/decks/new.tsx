import { createFileRoute } from "@tanstack/react-router"
import { DeckForm } from "@/components/decks/deck-form"
import { Breadcrumbs } from "@/components/layout/breadcrumbs"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/decks/new")({
  head: () => pageHead("New Deck"),
  component: NewDeckPage,
})

function NewDeckPage() {
  return (
    <PageContainer>
      <Breadcrumbs
        crumbs={[
          { label: "Decks", link: { to: "/decks" } },
          { label: "New Deck" },
        ]}
      />
      <PageHeader
        title="New Deck"
        description="Choose the Key Pokémon for your Indonesian Standard build. Selection does not check format legality."
      />
      <DeckForm />
    </PageContainer>
  )
}
