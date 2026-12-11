import { createFileRoute } from "@tanstack/react-router"
import { CardMatchReviews } from "@/components/admin/card-match-reviews"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_admin/card-match-reviews")({
  head: () => pageHead("Card Match Reviews"),
  component: CardMatchReviewsPage,
})

function CardMatchReviewsPage() {
  return (
    <PageContainer>
      <PageHeader
        title="Card Match Reviews"
        description="Review Card identity decisions across all current Expansion Sets. Automatic retries and metadata work stay in the catalog workflow."
      />
      <CardMatchReviews />
    </PageContainer>
  )
}
