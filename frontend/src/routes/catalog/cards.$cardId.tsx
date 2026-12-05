import { createFileRoute, redirect, useLocation } from "@tanstack/react-router"
import { pageHead } from "@/lib/site"
import {
  getSearchCatalogCardsQueryOptions,
  useSearchCatalogCards,
} from "@/generated/endpoints/catalog/catalog"
import { Breadcrumbs } from "@/components/layout/breadcrumbs"
import { notFoundResource } from "@/components/layout/not-found"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { CardHoldings } from "@/components/catalog/card-holdings"
import { CardTile } from "@/components/catalog/card-tile"
import { CardWishlistAction } from "@/components/wishlist/add-to-wishlist"
import { Skeleton } from "@/components/ui/skeleton"

const cardParams = (cardId: string) => ({ cardId: [cardId], limit: 1 })

export const Route = createFileRoute("/catalog/cards/$cardId")({
  loader: async ({ context: { queryClient }, params }) => {
    const response = await queryClient.ensureQueryData(
      getSearchCatalogCardsQueryOptions(cardParams(params.cardId))
    )
    const card = response.status === 200 ? response.data.data?.[0] : undefined
    if (response.status === 200 && !card) throw notFoundResource("Card")
    if (card && card.id !== params.cardId) {
      throw redirect({
        to: "/catalog/cards/$cardId",
        params: { cardId: card.id },
        replace: true,
      })
    }
    return card?.name
  },
  head: ({ loaderData }) => pageHead(loaderData ?? "Card"),
  component: CardDetailPage,
})

function CardDetailPage() {
  const { cardId } = Route.useParams()
  const href = useLocation({ select: (location) => location.href })
  const query = useSearchCatalogCards(cardParams(cardId))
  const card =
    query.data?.status === 200 ? query.data.data.data?.[0] : undefined
  const cardName = card?.name ?? "Card"
  const setName = card?.expansionSet.name ?? "Expansion Set"
  const failed =
    query.isError || (query.data !== undefined && query.data.status !== 200)

  return (
    <PageContainer>
      <Breadcrumbs
        crumbs={[
          { label: "Catalog", link: { to: "/catalog" } },
          {
            label: setName,
            link: card
              ? {
                  to: "/catalog/sets/$expansionSetId",
                  params: { expansionSetId: card.expansionSet.id },
                }
              : undefined,
          },
          { label: cardName },
        ]}
      />
      <PageHeader title={cardName} />
      {query.isPending ? (
        <Skeleton
          className="aspect-[5/7] w-full max-w-xs rounded-4xl"
          aria-label="Loading card"
        />
      ) : failed ? (
        <p role="alert" className="text-sm text-destructive">
          Could not load this Card. Please try again.
        </p>
      ) : !card ? (
        <p className="text-sm text-muted-foreground">
          We couldn&apos;t find that Card.
        </p>
      ) : (
        <div className="grid gap-6 sm:grid-cols-[minmax(0,20rem)_1fr]">
          <CardTile card={card} imageVariant="detail" />
          <div className="flex flex-col gap-6">
            {/* Remount the action when the Card changes so saved/draft editor state cannot carry over. */}
            <CardWishlistAction
              key={card.id}
              card={card}
              loginRedirect={href}
            />
            <CardHoldings cardId={card.id} loginRedirect={href} />
          </div>
        </div>
      )}
    </PageContainer>
  )
}
