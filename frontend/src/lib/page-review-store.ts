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
import type { BinderPageBody } from "@/generated/models"
import type { PageCell } from "@/lib/use-page-scan"
import type { Corners, Grid } from "@/lib/page-cut"
import { transactStore } from "@/lib/indexed-db"
import { planPageReviewShift } from "@/lib/page-review-leaf"
import type { LeafChange } from "@/lib/page-review-leaf"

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
  /** Rejects old open scans after a Page insertion, even after recovery ends. */
  revision?: string
  reviewId?: string
  confirmation?: "saving" | "confirmed"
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

// Discard markers use string keys, outside the numeric Page range.
const discardedKey = (
  review: PageReviewKey & Pick<PendingPageReview, "reviewId" | "revision">
) => [
  review.userId,
  review.collectionId,
  JSON.stringify([
    "discarded",
    review.reviewId ?? [review.page, review.revision],
  ]),
]

export async function savePageReview(review: PendingPageReview): Promise<void> {
  let blocked = false
  await transact("readwrite", (store) => {
    const request = store.getAll(
      IDBKeyRange.bound(
        [review.userId, review.collectionId, -2],
        [review.userId, review.collectionId, 0]
      )
    )
    request.onsuccess = () => {
      const revision = store.get(keyOf({ ...review, page: -1 }))
      revision.onsuccess = () => {
        blocked =
          request.result.some(
            (record) => record.page === 0 || record.page === -2
          ) || revision.result?.revision !== review.revision
        const existing = store.get(keyOf(review))
        existing.onsuccess = () => {
          blocked ||=
            !!existing.result?.confirmation ||
            (!!existing.result && existing.result.reviewId !== review.reviewId)
          const discarded = store.get(discardedKey(review))
          discarded.onsuccess = () => {
            blocked ||= !!discarded.result
            if (!blocked) store.put(review)
          }
        }
      }
    }
    return request
  })
  if (blocked) throw new PageReviewBlockedError()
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

async function removeReviewVersion(
  key: PageReviewKey & Pick<PendingPageReview, "revision" | "reviewId">,
  confirmed: boolean
): Promise<void> {
  let blocked = false
  await transact("readwrite", (store) => {
    const read: IDBRequest<PendingPageReview | undefined> = store.get(
      keyOf(key)
    )
    read.onsuccess = () => {
      const review = read.result
      if (!review) return
      if (
        review.revision !== key.revision ||
        review.reviewId !== key.reviewId ||
        !!review.confirmation !== confirmed
      ) {
        blocked = !confirmed
        return
      }
      store.delete(keyOf(key))
      if (!confirmed) {
        store.put({
          userId: key.userId,
          collectionId: key.collectionId,
          page: discardedKey(key)[2],
        })
        return
      }
      // Clear the draft and invalidate old open scans in the same commit.
      const revision = crypto.randomUUID()
      const remaining: IDBRequest<PendingPageReview[]> = store.getAll(
        IDBKeyRange.bound(
          [key.userId, key.collectionId, 1],
          [key.userId, key.collectionId, Infinity]
        )
      )
      remaining.onsuccess = () => {
        for (const saved of remaining.result) store.put({ ...saved, revision })
        store.put({
          userId: key.userId,
          collectionId: key.collectionId,
          page: -1,
          revision,
        })
      }
    }
    return read
  })
  if (blocked) throw new PageReviewBlockedError()
}

export function discardPageReview(review: PendingPageReview): Promise<void> {
  return withPageReviewLock(review, () => removeReviewVersion(review, false))
}

/** The caller holds the binder lock and knows this review's PUT succeeded. */
export function cleanupPageReview(
  review: PageReviewKey & Pick<PendingPageReview, "revision" | "reviewId">
): Promise<void> {
  return removeReviewVersion(review, true)
}

export async function removePageReview(key: PageReviewKey): Promise<void> {
  await transact("readwrite", (store) => store.delete(keyOf(key)))
}

// Page zero is a binder-scoped recovery record, never a review.
export interface PageInsertion extends Omit<PageReviewKey, "page"> {
  page: 0
  boundary: number
  operationId: string
  outcome: "prepared" | "unknown" | "added" | "refused"
  request?: BinderPageBody
}

type ReviewScope = Omit<PageReviewKey, "page">

export class PageReviewBlockedError extends Error {
  constructor(
    message = "This review moved or needs recovery. Open it again from the binder."
  ) {
    super(message)
  }
}

// Remember known recovery even if this browser later refuses to open storage.
const knownInsertions = new WeakMap<IDBFactory, Map<string, PageInsertion>>()
function insertionCache() {
  let cache = knownInsertions.get(indexedDB)
  if (!cache) {
    cache = new Map<string, PageInsertion>()
    knownInsertions.set(indexedDB, cache)
  }
  return cache
}
const scopeKey = (scope: ReviewScope) =>
  JSON.stringify([scope.userId, scope.collectionId])

/** Holds ownership through the remote request; a closed tab cannot leave a live lock. */
export async function withPageReviewLock<T>(
  scope: ReviewScope,
  work: () => Promise<T>
): Promise<T> {
  if (!navigator.locks)
    throw new PageReviewBlockedError(
      "This action needs HTTPS and a browser with Web Locks support."
    )
  return navigator.locks.request(
    `cardstack-binder:${scopeKey(scope)}`,
    { ifAvailable: true },
    (lock) => {
      if (!lock)
        throw new PageReviewBlockedError(
          "Another tab is saving this binder. Try again when it finishes."
        )
      return work()
    }
  )
}

export async function loadPageReviewRevision(
  scope: ReviewScope
): Promise<string | undefined> {
  const record = await transact<{ revision: string } | undefined>(
    "readonly",
    (store) => store.get(keyOf({ ...scope, page: -1 }))
  )
  return record?.revision
}

export async function advancePageReviewRevision(
  scope: ReviewScope
): Promise<void> {
  const revision = crypto.randomUUID()
  await transact("readwrite", (store) => {
    const read = store.getAll(
      IDBKeyRange.bound(
        [scope.userId, scope.collectionId, 1],
        [scope.userId, scope.collectionId, Infinity]
      )
    )
    read.onsuccess = () => {
      for (const review of read.result) store.put({ ...review, revision })
      store.put({ ...scope, page: -1, revision })
    }
    return read
  })
}

export async function loadPageInsertion(
  scope: ReviewScope
): Promise<PageInsertion | undefined> {
  let found = await transact<PageInsertion | undefined>("readonly", (store) =>
    store.get(keyOf({ ...scope, page: 0 }))
  ).catch((reason: Error) => {
    const known = insertionCache().get(scopeKey(scope))
    if (known) return known
    throw reason
  })
  const known = insertionCache().get(scopeKey(scope))
  if (
    found?.operationId === known?.operationId &&
    (found?.outcome === "unknown" || found?.outcome === "prepared") &&
    known
  )
    found = { ...found, outcome: known.outcome }
  if (found) insertionCache().set(scopeKey(scope), found)
  else insertionCache().delete(scopeKey(scope))
  return found
}

export async function savePageInsertion(
  insertion: PageInsertion
): Promise<void> {
  await transact("readwrite", (store) => store.add(insertion))
  insertionCache().set(scopeKey(insertion), insertion)
}

export async function savePageInsertionRequest(
  expected: PageInsertion,
  request: BinderPageBody
): Promise<PageInsertion> {
  const prepared: PageInsertion = { ...expected, request, outcome: "unknown" }
  await transact("readwrite", (store) => {
    const read = store.get(keyOf(expected))
    read.onsuccess = () => {
      if (
        read.result?.operationId !== expected.operationId ||
        read.result.outcome !== "prepared"
      ) {
        store.transaction.abort()
        return
      }
      store.put(prepared)
    }
    return read
  })
  insertionCache().set(scopeKey(expected), prepared)
  return prepared
}

export async function resolvePageReviewConfirmation(
  key: PageReviewKey & Pick<PendingPageReview, "revision" | "reviewId">,
  outcome: "saved" | "not-saved"
): Promise<PendingPageReview> {
  let resolved: PendingPageReview | undefined
  await transact("readwrite", (store) => {
    const read: IDBRequest<PendingPageReview | undefined> = store.get(
      keyOf(key)
    )
    read.onsuccess = () => {
      const review = read.result
      if (
        !review ||
        review.revision !== key.revision ||
        review.reviewId !== key.reviewId ||
        review.confirmation !== "saving"
      )
        return
      resolved = {
        ...review,
        confirmation: outcome === "saved" ? "confirmed" : undefined,
        // A later Confirm must not accept a decision from this failed attempt.
        reviewId: outcome === "saved" ? review.reviewId : crypto.randomUUID(),
      }
      if (outcome === "not-saved")
        store.put({
          userId: key.userId,
          collectionId: key.collectionId,
          page: discardedKey(key)[2],
        })
      store.put(resolved)
    }
    return read
  })
  if (!resolved) throw new PageReviewBlockedError()
  return resolved
}

export async function setPageReviewConfirmation(
  key: PageReviewKey,
  confirmation: PendingPageReview["confirmation"]
): Promise<void> {
  await transact("readwrite", (store) => {
    const read = store.get(keyOf(key))
    read.onsuccess = () => {
      if (!read.result) {
        if (confirmation === "saving") store.transaction.abort()
        return
      }
      store.put({ ...read.result, confirmation })
    }
    return read
  })
}

export async function assertPageReviewReady(
  scope: ReviewScope,
  revision?: string,
  memoryOnly = false
): Promise<void> {
  if (!globalThis.indexedDB) {
    if (memoryOnly && !leafChangeCache().has(scopeKey(scope))) return
    throw new PageReviewBlockedError()
  }
  let insertion: PageInsertion | undefined
  let currentRevision: string | undefined
  try {
    insertion = await loadPageInsertion(scope)
    if (await loadLeafChange(scope)) throw new PageReviewBlockedError()
    currentRevision = await loadPageReviewRevision(scope)
  } catch {
    if (
      !memoryOnly ||
      insertionCache().has(scopeKey(scope)) ||
      leafChangeCache().has(scopeKey(scope))
    )
      throw new PageReviewBlockedError()
    return
  }
  if (insertion || currentRevision !== revision)
    throw new PageReviewBlockedError()
}

/** Applies all destinations and clears recovery in one IndexedDB transaction. */
export async function recoverPageInsertion(
  expected: PageInsertion,
  outcome = expected.outcome
): Promise<PageInsertion | undefined> {
  const scope = { userId: expected.userId, collectionId: expected.collectionId }
  let remaining: PageInsertion | undefined
  try {
    await transact("readwrite", (store) => {
      const request: IDBRequest<PageInsertion | undefined> = store.get(
        keyOf({ ...scope, page: 0 })
      )
      request.onsuccess = () => {
        const insertion = request.result
        remaining = insertion
        if (!insertion || insertion.operationId !== expected.operationId) return
        const resolved =
          insertion.outcome === "unknown" ? outcome : insertion.outcome
        if (resolved === "unknown") {
          store.transaction.abort()
          return
        }
        if (resolved === "refused" || resolved === "prepared") {
          store.delete(keyOf(insertion))
          remaining = undefined
          return
        }
        const reviews: IDBRequest<PendingPageReview[]> = store.getAll(
          IDBKeyRange.bound(
            [scope.userId, scope.collectionId, 1],
            [scope.userId, scope.collectionId, Infinity]
          )
        )
        reviews.onsuccess = () => {
          for (const review of reviews.result.reverse()) {
            store.delete(keyOf(review))
            store.put({
              ...review,
              page:
                review.page >= insertion.boundary
                  ? review.page + 1
                  : review.page,
              revision: insertion.operationId,
            })
          }
          store.put({ ...scope, page: -1, revision: insertion.operationId })
          store.delete(keyOf(insertion))
          remaining = undefined
        }
      }
      return request
    })
  } catch (error) {
    // Keep a known HTTP outcome after an aborted shift, but never recreate a consumed claim.
    const known = insertionCache().get(scopeKey(scope))
    if (known?.operationId === expected.operationId && outcome !== "unknown")
      insertionCache().set(scopeKey(scope), { ...known, outcome })
    if (outcome !== "unknown") {
      let recorded: PageInsertion | undefined
      await transact("readwrite", (store) => {
        const request: IDBRequest<PageInsertion | undefined> = store.get(
          keyOf({ ...scope, page: 0 })
        )
        request.onsuccess = () => {
          recorded = request.result
          if (
            recorded?.operationId === expected.operationId &&
            (recorded.outcome === "unknown" || recorded.outcome === "prepared")
          ) {
            recorded = { ...recorded, outcome }
            store.put(recorded)
          }
        }
        return request
      })
        .then(() => {
          if (recorded) insertionCache().set(scopeKey(scope), recorded)
          else insertionCache().delete(scopeKey(scope))
        })
        .catch(() => undefined)
    }
    throw error
  }
  if (remaining) insertionCache().set(scopeKey(scope), remaining)
  else insertionCache().delete(scopeKey(scope))
  return remaining
}

// A Leaf request has no idempotency key. Unknown outcomes need the owner's verification.
export interface LeafChangeJournal extends ReviewScope {
  page: -2
  operationId: string
  change: LeafChange
  outcome: "prepared" | "unknown" | "committed" | "refused"
}

const knownLeafChanges = new WeakMap<
  IDBFactory,
  Map<string, LeafChangeJournal>
>()
let lastLeafFactory: IDBFactory | undefined
function leafChangeCache() {
  const factory = globalThis.indexedDB ?? lastLeafFactory
  if (!factory) return new Map<string, LeafChangeJournal>()
  lastLeafFactory = factory
  let cache = knownLeafChanges.get(factory)
  if (!cache) {
    cache = new Map<string, LeafChangeJournal>()
    knownLeafChanges.set(factory, cache)
  }
  return cache
}

export async function loadLeafChange(
  scope: ReviewScope
): Promise<LeafChangeJournal | undefined> {
  let found = await transact<LeafChangeJournal | undefined>(
    "readonly",
    (store) => store.get(keyOf({ ...scope, page: -2 }))
  ).catch((reason: Error) => {
    const known = leafChangeCache().get(scopeKey(scope))
    if (known) return known
    throw reason
  })
  const known = leafChangeCache().get(scopeKey(scope))
  if (
    found?.operationId === known?.operationId &&
    found?.outcome === "unknown" &&
    known &&
    (known.outcome === "committed" || known.outcome === "refused")
  )
    found = { ...found, outcome: known.outcome }
  if (found) leafChangeCache().set(scopeKey(scope), found)
  else leafChangeCache().delete(scopeKey(scope))
  return found
}

/** The caller holds the binder lock from preparation through reconciliation. */
export async function saveLeafChange(
  journal: LeafChangeJournal,
  revision?: string
): Promise<void> {
  await transact("readwrite", (store) => {
    const read = store.getAll(
      IDBKeyRange.bound(
        [journal.userId, journal.collectionId, -2],
        [journal.userId, journal.collectionId, Infinity]
      )
    )
    read.onsuccess = () => {
      if (
        read.result.some(
          (record) =>
            record.page === 0 ||
            record.page === -2 ||
            (record.page === -1 && record.revision !== revision) ||
            record.confirmation
        ) ||
        (!read.result.some((record) => record.page === -1) &&
          revision !== undefined)
      ) {
        store.transaction.abort()
        return
      }
      store.add(journal)
    }
    return read
  })
  leafChangeCache().set(scopeKey(journal), journal)
}

/** Never recreate a consumed operation or overwrite another tab's operation. */
export async function setLeafChangeOutcome(
  expected: LeafChangeJournal,
  outcome: LeafChangeJournal["outcome"]
): Promise<LeafChangeJournal | undefined> {
  let found: LeafChangeJournal | undefined
  try {
    await transact("readwrite", (store) => {
      const read: IDBRequest<LeafChangeJournal | undefined> = store.get(
        keyOf(expected)
      )
      read.onsuccess = () => {
        found = read.result
        if (!found || found.operationId !== expected.operationId) return
        if (found.outcome !== "prepared" && found.outcome !== "unknown") return
        if (found.outcome === "unknown" && outcome === "prepared") return
        found = { ...found, outcome }
        store.put(found)
      }
      return read
    })
  } catch (error) {
    // An HTTP receipt must survive even if its durable write fails.
    const known = leafChangeCache().get(scopeKey(expected))
    if (
      known?.operationId === expected.operationId &&
      (known.outcome === "prepared" || known.outcome === "unknown")
    )
      leafChangeCache().set(scopeKey(expected), { ...known, outcome })
    throw error
  }
  if (found) leafChangeCache().set(scopeKey(expected), found)
  else leafChangeCache().delete(scopeKey(expected))
  return found
}

/** Reads drafts, vacates keys, assigns destinations, advances revision and clears the same journal atomically. */
export async function shiftLeafReviews(
  scope: ReviewScope,
  change: LeafChange,
  expected?: LeafChangeJournal
): Promise<number[]> {
  let discarded: number[] = []
  let remaining: LeafChangeJournal | undefined
  await transact("readwrite", (store) => {
    const read: IDBRequest<LeafChangeJournal | undefined> = store.get(
      keyOf({ ...scope, page: -2 })
    )
    read.onsuccess = () => {
      remaining = read.result
      if (expected) {
        if (!remaining) return
        if (remaining.operationId !== expected.operationId) {
          store.transaction.abort()
          return
        }
        const outcome =
          remaining.outcome === "unknown" &&
          (expected.outcome === "committed" || expected.outcome === "refused")
            ? expected.outcome
            : remaining.outcome
        if (outcome === "unknown") {
          store.transaction.abort()
          return
        }
        if (outcome === "prepared" || outcome === "refused") {
          store.delete(keyOf(remaining))
          remaining = undefined
          return
        }
        change = remaining.change
      } else if (remaining) {
        store.transaction.abort()
        return
      }
      const reviews: IDBRequest<PendingPageReview[]> = store.getAll(
        IDBKeyRange.bound(
          [scope.userId, scope.collectionId, 1],
          [scope.userId, scope.collectionId, Infinity]
        )
      )
      reviews.onsuccess = () => {
        if (reviews.result.some((review) => review.confirmation)) {
          store.transaction.abort()
          return
        }
        const plan = planPageReviewShift(
          reviews.result.map((review) => review.page),
          change
        )
        discarded = plan.discard
        const destinations = new Map(
          plan.renames.map(({ from, to }) => [from, to])
        )
        const revision = expected?.operationId ?? crypto.randomUUID()
        for (const review of reviews.result) store.delete(keyOf(review))
        for (const review of reviews.result) {
          if (!discarded.includes(review.page))
            store.put({
              ...review,
              page: destinations.get(review.page) ?? review.page,
              revision,
            })
        }
        store.put({ ...scope, page: -1, revision })
        if (expected) store.delete(keyOf(expected))
        remaining = undefined
      }
    }
    return read
  })
  if (expected) {
    if (remaining) leafChangeCache().set(scopeKey(scope), remaining)
    else leafChangeCache().delete(scopeKey(scope))
  }
  return discarded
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
