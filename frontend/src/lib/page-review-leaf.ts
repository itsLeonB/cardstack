import { listPageReviews, removePageReview } from "@/lib/page-review-store"

interface BinderScope {
  userId: string
  collectionId: string
}

/** Discards reviews whose cells no longer fit the Layout. */
export async function discardMismatchedReviews(
  scope: BinderScope,
  layout: { rows: number; columns: number }
): Promise<number[]> {
  const reviews = await listPageReviews(scope.userId, scope.collectionId)
  const stale = reviews.filter(
    (review) =>
      !review.confirmation &&
      review.cells.length !== layout.rows * layout.columns
  )
  for (const review of stale) {
    await removePageReview({ ...scope, page: review.page })
  }
  return stale.map((review) => review.page)
}
