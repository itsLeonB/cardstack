import { useEffect, useState } from "react"
import { createFileRoute, Link } from "@tanstack/react-router"
import { RiStackLine } from "@remixicon/react"
import { DeckActions } from "@/components/decks/deck-actions"
import { Badge } from "@/components/ui/badge"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { Button, buttonVariants } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { errorDetail } from "@/lib/collections"
import { useDecks } from "@/lib/decks"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_authenticated/decks/")({
  head: () => pageHead("Decks"),
  component: DecksPage,
})

function DecksPage() {
  const [page, setPage] = useState(1)
  const query = useDecks(page)
  const meta = query.data?.status === 200 ? query.data.data.meta : undefined
  const lastPage = meta
    ? Math.max(1, Math.ceil(meta.total / meta.limit))
    : undefined
  useEffect(() => {
    if (lastPage !== undefined && page > lastPage) setPage(lastPage)
  }, [lastPage, page])
  const decks = query.data?.status === 200 ? (query.data.data.data ?? []) : []
  const error = errorDetail(query.data, "Could not load your Decks.")

  return (
    <PageContainer>
      <PageHeader
        title="Decks"
        description="Your private playing builds. Separate from the cards you own."
        actions={
          <Link to="/decks/new" className={buttonVariants()}>
            New Deck
          </Link>
        }
      />
      {query.isPending && (
        <div
          aria-busy="true"
          aria-label="Loading Decks"
          className="flex flex-col gap-3"
        >
          <Skeleton className="h-24" />
          <Skeleton className="h-24" />
        </div>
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
      {!query.isPending &&
        !query.isError &&
        !error &&
        (decks.length === 0 ? (
          <section
            className="flex flex-col items-start gap-3 rounded-xl border border-dashed p-6 sm:p-8"
            aria-labelledby="empty-decks-title"
          >
            <RiStackLine
              aria-hidden="true"
              className="size-8 text-muted-foreground"
            />
            <h2 id="empty-decks-title" className="text-lg font-medium">
              Build your first Deck
            </h2>
            <p className="max-w-prose text-sm text-muted-foreground">
              Choose the Key Pokémon that define your build. You do not need to
              own the cards, and there is no card list to fill in.
            </p>
            <Link
              to="/decks/new"
              className={buttonVariants({ variant: "outline" })}
            >
              Choose Key Pokémon
            </Link>
          </section>
        ) : (
          <ul className="flex flex-col gap-3">
            {decks.map((deck) => (
              <li
                key={deck.id}
                className="relative flex min-w-0 flex-col gap-1 rounded-xl border p-5 transition-colors hover:bg-muted/50"
              >
                <h2 className="font-medium break-words">
                  <Link
                    to="/decks/$deckId/edit"
                    params={{ deckId: deck.id }}
                    className="outline-none after:absolute after:inset-0 after:rounded-xl focus-visible:after:ring-3 focus-visible:after:ring-ring/50"
                  >
                    {deck.displayName}
                  </Link>
                </h2>
                {deck.archived && <Badge variant="secondary">Archived</Badge>}
                {deck.nameOverride && (
                  <p className="text-sm break-words text-muted-foreground">
                    {(deck.keyPokemon ?? [])
                      .map((pokemon) => pokemon.name)
                      .join(" / ")}
                  </p>
                )}
                <DeckActions deck={deck} />
              </li>
            ))}
          </ul>
        ))}
      {(page > 1 || (meta && meta.total > meta.limit)) && (
        <nav
          aria-label="Deck pages"
          className="flex flex-wrap items-center justify-between gap-3"
        >
          <Button
            type="button"
            variant="outline"
            disabled={page === 1 || query.isFetching}
            onClick={() => setPage((current) => current - 1)}
          >
            Previous
          </Button>
          <p className="text-sm" role="status">
            Page {page}
            {lastPage !== undefined && ` of ${lastPage}`}
          </p>
          <Button
            type="button"
            variant="outline"
            disabled={
              lastPage === undefined || page >= lastPage || query.isFetching
            }
            onClick={() => setPage((current) => current + 1)}
          >
            Next
          </Button>
        </nav>
      )}
    </PageContainer>
  )
}
