/**
 * Pending Page Reviews in the browser's IndexedDB, which holds their photos.
 * A review is keyed by the signed-in user's id, the binder's Collection and the
 * Page number, so another login on the same browser never sees it. A save
 * overwrites the review for its key, so two tabs on one review are last write
 * wins. Nothing expires; a review ends with a successful Confirm or a Discard.
 *
 * - savePageReview(review): create or overwrite the review for its key.
 * - loadPageReview(key): the review, or undefined.
 * - listPageReviews(userId, collectionId): one binder's reviews, in Page order.
 * - removePageReview(key): delete it; removing a missing one is not an error.
 * - renamePageReview(key, page): move it to another Page number, for a Leaf
 *   added or removed. The target Page must be free, so shift the highest first.
 *
 * Every call rejects when IndexedDB cannot be used (no IndexedDB, private mode,
 * quota). Callers then fall back to a memory-only review.
 */
import type { PageCell } from "@/lib/use-page-scan"
import type { Corners, Grid } from "@/lib/page-cut"
import { transactStore } from "@/lib/indexed-db"

const DB_NAME = "cardstack-page-reviews"
const STORE = "reviews"
// The fields of a record are its key, so a review is found by its three values.
const KEY_PATH = ["userId", "collectionId", "page"]

export interface PageReviewKey {
  userId: string
  collectionId: string
  page: number
}

export interface PendingPageReview extends PageReviewKey {
  grid: Grid
  cells: PageCell[]
  /** The downscaled Page photo the cells were cut from. Absent on a review saved before it was kept. */
  photo?: Blob
  /** The corners the photo was cut with. Absent on a review saved before the photo was kept. */
  corners?: Corners
}

function transact<T>(
  mode: IDBTransactionMode,
  work: (store: IDBObjectStore) => IDBRequest<T>
): Promise<T> {
  return transactStore(DB_NAME, STORE, KEY_PATH, mode, work)
}

const keyOf = ({ userId, collectionId, page }: PageReviewKey) => [
  userId,
  collectionId,
  page,
]

export async function savePageReview(review: PendingPageReview): Promise<void> {
  await assertPageReviewReady(review)
  await transact("readwrite", (store) => store.put(review))
}

export function loadPageReview(
  key: PageReviewKey
): Promise<PendingPageReview | undefined> {
  return transact("readonly", (store) => store.get(keyOf(key)))
}

export function listPageReviews(
  userId: string,
  collectionId: string
): Promise<PendingPageReview[]> {
  const range = IDBKeyRange.bound(
    [userId, collectionId, 1],
    [userId, collectionId, Infinity]
  )
  return transact("readonly", (store) => store.getAll(range))
}

export async function removePageReview(key: PageReviewKey): Promise<void> {
  await transact("readwrite", (store) => store.delete(keyOf(key)))
}

// Page zero is a binder-scoped recovery record, never a review.
export interface PageInsertion extends Omit<PageReviewKey, "page"> {
  page: 0
  boundary: number
  outcome: "unknown" | "added" | "refused"
}

type ReviewScope = Omit<PageReviewKey, "page">

export function loadPageInsertion(
  scope: ReviewScope
): Promise<PageInsertion | undefined> {
  return transact("readonly", (store) =>
    store.get(keyOf({ ...scope, page: 0 }))
  )
}

export async function savePageInsertion(
  insertion: PageInsertion
): Promise<void> {
  await transact("readwrite", (store) => store.put(insertion))
}

export async function assertPageReviewReady(scope: ReviewScope): Promise<void> {
  if (!globalThis.indexedDB) return
  if (await loadPageInsertion(scope))
    throw new Error("Recover pending scans in the binder before confirming.")
}

/** Applies all destinations and clears recovery in one IndexedDB transaction. */
export async function recoverPageInsertion(scope: ReviewScope): Promise<void> {
  await transact("readwrite", (store) => {
    const request: IDBRequest<PageInsertion | undefined> = store.get(
      keyOf({ ...scope, page: 0 })
    )
    request.onsuccess = () => {
      const insertion = request.result
      if (!insertion) return
      const resolved = insertion.outcome
      if (resolved === "unknown") {
        store.transaction.abort()
        return
      }
      if (resolved === "refused") {
        store.delete(keyOf(insertion))
        return
      }
      const reviews: IDBRequest<PendingPageReview[]> = store.getAll(
        IDBKeyRange.bound(
          [scope.userId, scope.collectionId, insertion.boundary],
          [scope.userId, scope.collectionId, Infinity]
        )
      )
      reviews.onsuccess = () => {
        for (const review of reviews.result.reverse()) {
          store.delete(keyOf(review))
          store.put({ ...review, page: review.page + 1 })
        }
        store.delete(keyOf(insertion))
      }
    }
    return request
  })
}

export async function renamePageReview(
  key: PageReviewKey,
  page: number
): Promise<void> {
  if (key.page === page) return
  const review = await loadPageReview(key)
  if (!review) return
  await transact("readwrite", (store) => {
    store.put({ ...review, page })
    return store.delete(keyOf(key))
  })
}
