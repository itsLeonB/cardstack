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
  const discarded: number[] = []
  for (const review of stale) {
    if (await removePageReview(review)) discarded.push(review.page)
  }
  return discarded
}
