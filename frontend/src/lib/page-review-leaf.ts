/**
 * Keeps pending Page Reviews on the Page they were saved for when a Leaf is
 * added or removed. Each Leaf is two Pages, so every Page from the changed
 * Leaf onward moves by two. Only the signed-in user's reviews of this binder
 * are touched.
 */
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
