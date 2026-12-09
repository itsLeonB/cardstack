import { beforeEach, describe, expect, it, vi } from "vitest"
import { IDBFactory, IDBKeyRange, IDBObjectStore } from "fake-indexeddb"
import { Blob as NodeBlob } from "node:buffer"
import { discardMismatchedReviews } from "./page-review-leaf"
import { planPageReviewShift } from "./page-review-shift"
import type { PageReviewShift, LeafChange } from "./page-review-shift"
import {
  listPageReviews,
  loadPageReview,
  loadPageReviewWriteGeneration,
  cleanupPageReview,
  preparePageReviewConfirmation,
  shiftLeafReviews,
  savePageReview,
  savePageInsertion,
  recoverPageInsertion,
  loadLeafChange,
  saveLeafChange,
  setLeafChangeOutcome,
  loadPageReviewRevision,
  assertPageReviewReady,
} from "./page-review-store"
import type { PendingPageReview } from "./page-review-store"
import type { Corners } from "./page-cut"

// SAFETY: Node's Blob reads the same as the DOM Blob that a cell's photo is typed as.
const photo = () => new NodeBlob(["cell"]) as Blob

// A review with `cells` cells, on a binder of one row and `cells` columns.
const review = (
  page: number,
  { userId = "user-1", collectionId = "col-1", cells = 2 } = {}
): PendingPageReview => ({
  userId,
  collectionId,
  page,
  grid: { rows: 1, columns: cells },
  cells: Array.from({ length: cells }, () => ({
    photo: photo(),
    match: { status: "failed" as const },
    mark: "empty" as const,
  })),
})

// The Pages left after a plan, the way the applier runs it: discards first,
// then renames in order, where each target must be free when it is written.
async function committedLeafChange(
  scope: { userId: string; collectionId: string },
  change: LeafChange
) {
  const journal = {
    ...scope,
    page: -2 as const,
    operationId: crypto.randomUUID(),
    change,
    outcome: "committed" as const,
  }
  await saveLeafChange(journal)
  return journal
}

function applyPlan(pages: number[], plan: PageReviewShift): number[] {
  const taken = new Set(pages.filter((page) => !plan.discard.includes(page)))
  for (const { from, to } of plan.renames) {
    expect(taken.has(from)).toBe(true)
    expect(taken.has(to)).toBe(false)
    taken.delete(from)
    taken.add(to)
  }
  return [...taken].sort((a, b) => a - b)
}

describe("planPageReviewShift", () => {
  it("shifts every Page from the new Leaf's front on by two when a Leaf is added", () => {
    // A new Leaf 2 pushes Leaf 2 (Pages 3 and 4) and everything after it back.
    const plan = planPageReviewShift([1, 2, 3, 4, 5, 6], {
      kind: "add",
      leaf: 2,
    })
    expect(plan.discard).toEqual([])
    expect(applyPlan([1, 2, 3, 4, 5, 6], plan)).toEqual([1, 2, 5, 6, 7, 8])
  })

  it("leaves the Pages before an added Leaf where they are", () => {
    // A Leaf added after Leaf 2 starts at Page 5.
    const plan = planPageReviewShift([3, 4], { kind: "add", leaf: 3 })
    expect(applyPlan([3, 4], plan)).toEqual([3, 4])
  })

  it("discards the review of a removed Leaf's own Pages and shifts later ones down", () => {
    const pages = [1, 2, 3, 4, 5, 6]
    const plan = planPageReviewShift(pages, { kind: "remove", leaf: 2 })
    expect(plan.discard).toEqual([3, 4])
    expect(applyPlan(pages, plan)).toEqual([1, 2, 3, 4])
  })

  it("discards both Pages of the first Leaf when it is removed with no Leaf before it", () => {
    const plan = planPageReviewShift([1, 2, 3], { kind: "remove", leaf: 1 })
    expect(applyPlan([1, 2, 3], plan)).toEqual([1])
  })
})

beforeEach(() => {
  // A fresh in-memory database for every test.
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
})

describe("shiftLeafReviews", () => {
  const scope = { userId: "user-1", collectionId: "col-1" }

  it("moves this user's and this binder's reviews and returns the discarded Pages", async () => {
    await savePageReview(review(3))
    await savePageReview(review(4))
    await savePageReview(review(3, { userId: "user-2" }))
    await savePageReview(review(3, { collectionId: "col-2" }))

    const discarded = await shiftLeafReviews(
      await committedLeafChange(scope, { kind: "remove", leaf: 2 })
    )

    expect(discarded).toEqual([3, 4])
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([])
    expect(
      (await listPageReviews("user-2", "col-1")).map((r) => r.page)
    ).toEqual([3])
    expect(
      (await listPageReviews("user-1", "col-2")).map((r) => r.page)
    ).toEqual([3])
  })

  it("rolls back every draft field and position when a later destination write fails", async () => {
    const earlier = { ...review(1), reviewId: "earlier", photo: photo() }
    const later = { ...review(3), reviewId: "later", photo: photo() }
    later.cells[1]!.mark = "unidentified"
    await savePageReview(earlier)
    await savePageReview(later)
    const before = await listPageReviews("user-1", "col-1")
    const put = IDBObjectStore.prototype.put
    const failure = vi
      .spyOn(IDBObjectStore.prototype, "put")
      .mockImplementation(function (this: IDBObjectStore, value, key) {
        const request = put.call(this, value, key)
        if (value.page === -1)
          request.addEventListener("success", () => this.transaction.abort(), {
            once: true,
          })
        return request
      })
    try {
      await expect(
        shiftLeafReviews(
          await committedLeafChange(scope, { kind: "add", leaf: 2 })
        )
      ).rejects.toBeDefined()
    } finally {
      failure.mockRestore()
    }
    expect(await listPageReviews("user-1", "col-1")).toEqual(before)
    expect(
      await (await listPageReviews("user-1", "col-1"))[1]?.photo?.text()
    ).toBe("cell")
  })

  it("shifts a review after an added Leaf to its new Page", async () => {
    const completed = {
      ...review(5),
      reviewId: "completed",
      confirmation: "confirmed" as const,
    }
    await savePageReview(completed)
    await cleanupPageReview(completed)
    await savePageReview({
      ...review(5),
      reviewId: "fresh",
      writeGeneration: await loadPageReviewWriteGeneration(completed),
    })

    const discarded = await shiftLeafReviews(
      await committedLeafChange(scope, { kind: "add", leaf: 2 })
    )

    expect(discarded).toEqual([])
    const [moved] = await listPageReviews("user-1", "col-1")
    expect(moved.page).toBe(7)
    expect(moved.cells).toHaveLength(2)
    expect(moved.writeGeneration).toBeUndefined()
    await savePageReview(moved)
    await preparePageReviewConfirmation(moved, "shifted-attempt")
    expect((await loadPageReview(moved))?.confirmation).toBe("saving")
  })
})

describe("Leaf change journal", () => {
  const scope = { userId: "user-1", collectionId: "col-1" }
  const prepared = {
    ...scope,
    page: -2 as const,
    operationId: "leaf-change",
    change: { kind: "remove" as const, leaf: 2 },
    outcome: "prepared" as const,
  }

  it("rolls back all drafts, revision and journal, then commits exactly once with the latest autosave", async () => {
    const earlier = {
      ...review(1),
      reviewId: "early",
      photo: photo(),
      corners: [
        { x: 0, y: 0 },
        { x: 1, y: 0 },
        { x: 1, y: 1 },
        { x: 0, y: 1 },
      ] satisfies Corners,
    }
    const removed = { ...review(3), reviewId: "removed", photo: photo() }
    const later = { ...review(5), reviewId: "late", photo: photo() }
    await savePageReview(earlier)
    await savePageReview(removed)
    await savePageReview(later)
    later.cells[0]!.match = { status: "loading" }
    later.cells[1]!.mark = "unidentified"
    await savePageReview(later)
    const before = await listPageReviews("user-1", "col-1")
    await saveLeafChange(prepared)
    await expect(savePageReview(later)).rejects.toThrow()
    await expect(
      assertPageReviewReady(scope, undefined, true)
    ).rejects.toThrow()
    await setLeafChangeOutcome(prepared, "unknown")
    const committed = (await setLeafChangeOutcome(prepared, "committed"))!
    const put = IDBObjectStore.prototype.put
    const failure = vi
      .spyOn(IDBObjectStore.prototype, "put")
      .mockImplementation(function (this: IDBObjectStore, value, key) {
        const request = put.call(this, value, key)
        if (value.page === -1)
          request.addEventListener("success", () => this.transaction.abort(), {
            once: true,
          })
        return request
      })
    try {
      await expect(shiftLeafReviews(committed)).rejects.toBeDefined()
    } finally {
      failure.mockRestore()
    }
    expect(await listPageReviews("user-1", "col-1")).toEqual(before)
    expect(await loadPageReviewRevision(scope)).toBeUndefined()
    expect(await loadLeafChange(scope)).toEqual(committed)
    expect(await shiftLeafReviews(committed)).toEqual([3])
    expect(await loadLeafChange(scope)).toBeUndefined()
    expect(await loadPageReviewRevision(scope)).toBe("leaf-change")
    expect(await listPageReviews("user-1", "col-1")).toEqual([
      { ...earlier, revision: "leaf-change" },
      { ...later, page: 3, revision: "leaf-change" },
    ])
    await expect(savePageReview(later)).rejects.toThrow()
    await expect(assertPageReviewReady(scope)).rejects.toThrow()
    await expect(
      assertPageReviewReady(scope, "leaf-change")
    ).resolves.toBeUndefined()
    await shiftLeafReviews(committed)
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([1, 3])
    expect(
      await (await listPageReviews("user-1", "col-1"))[1]?.photo?.text()
    ).toBe("cell")
    const next = { ...prepared, operationId: "new-owner" }
    await saveLeafChange(next, "leaf-change")
    await expect(shiftLeafReviews(committed)).rejects.toBeDefined()
    expect(await setLeafChangeOutcome(committed, "refused")).toEqual(next)
    expect(await loadLeafChange(scope)).toEqual(next)
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([1, 3])
  })

  it("clears a pre-request record without changing positions, but never guesses an unknown outcome", async () => {
    await savePageReview(review(5))
    await saveLeafChange(prepared)
    await shiftLeafReviews(prepared)
    expect(await loadLeafChange(scope)).toBeUndefined()
    expect(await loadPageReviewRevision(scope)).toBeUndefined()
    await saveLeafChange(prepared)
    const unknown = (await setLeafChangeOutcome(prepared, "unknown"))!
    await expect(shiftLeafReviews(prepared)).rejects.toBeDefined()
    expect(await setLeafChangeOutcome(prepared, "prepared")).toEqual(unknown)
    await expect(shiftLeafReviews(unknown)).rejects.toBeDefined()
    expect(await loadLeafChange(scope)).toEqual(unknown)
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([5])
    const refused = (await setLeafChangeOutcome(unknown, "refused"))!
    await shiftLeafReviews(refused)
    expect(await loadLeafChange(scope)).toBeUndefined()
    expect(await loadPageReviewRevision(scope)).toBeUndefined()
  })
})

describe("recoverPageInsertion", () => {
  it("keeps adjacent reviews distinct, with their progress and photos, without touching another owner or binder", async () => {
    const scope = { userId: "user-1", collectionId: "col-1" }
    const earlier = review(1)
    const completed = {
      ...review(2),
      reviewId: "completed",
      confirmation: "confirmed" as const,
    }
    await savePageReview(completed)
    await cleanupPageReview(completed)
    const pending = {
      ...review(2),
      reviewId: "fresh",
      writeGeneration: await loadPageReviewWriteGeneration(completed),
    }
    pending.cells[0]!.match = { status: "loading" }
    pending.cells[1]!.mark = "unidentified"
    const later = review(3)
    later.photo = photo()
    await savePageReview(earlier)
    await savePageReview(pending)
    await savePageReview(later)
    await savePageReview(review(2, { userId: "user-2" }))
    await savePageReview(review(2, { collectionId: "col-2" }))

    const insertion = {
      ...scope,
      page: 0 as const,
      boundary: 2,
      operationId: "shift",
      outcome: "unknown" as const,
    }
    await savePageInsertion(insertion)
    await recoverPageInsertion(insertion, "added")

    const moved = await listPageReviews("user-1", "col-1")
    expect(
      moved.map((r) => ({
        page: r.page,
        cells: r.cells.map((c) => ({ match: c.match, mark: c.mark })),
      }))
    ).toEqual([
      {
        page: 1,
        cells: [
          { match: { status: "failed" }, mark: "empty" },
          { match: { status: "failed" }, mark: "empty" },
        ],
      },
      {
        page: 3,
        cells: [
          { match: { status: "loading" }, mark: "empty" },
          { match: { status: "failed" }, mark: "unidentified" },
        ],
      },
      {
        page: 4,
        cells: [
          { match: { status: "failed" }, mark: "empty" },
          { match: { status: "failed" }, mark: "empty" },
        ],
      },
    ])
    expect(await moved[2]?.photo?.text()).toBe("cell")
    expect(moved[1].writeGeneration).toBeUndefined()
    await savePageReview(moved[1])
    await preparePageReviewConfirmation(moved[1], "shifted-attempt")
    expect((await loadPageReview(moved[1]))?.confirmation).toBe("saving")
    expect(
      (await listPageReviews("user-2", "col-1")).map((r) => r.page)
    ).toEqual([2])
    expect(
      (await listPageReviews("user-1", "col-2")).map((r) => r.page)
    ).toEqual([2])
  })
})

describe("discardMismatchedReviews", () => {
  const scope = { userId: "user-1", collectionId: "col-1" }

  it.each(["replacement", "saving", "confirmed", "revision", "generation"])(
    "preserves a %s row written after the Layout cleanup lists reviews",
    async (changed) => {
      const original = { ...review(1), reviewId: "listed" }
      await savePageReview(original)
      const current: PendingPageReview = { ...original }
      if (changed === "replacement") current.reviewId = "replacement"
      if (changed === "saving" || changed === "confirmed")
        current.confirmation = changed
      if (changed === "revision") current.revision = "new-revision"
      if (changed === "generation") current.writeGeneration = "new-generation"
      const getAll = IDBObjectStore.prototype.getAll
      const race = vi
        .spyOn(IDBObjectStore.prototype, "getAll")
        .mockImplementationOnce(function (this: IDBObjectStore, range) {
          const request = getAll.call(this, range)
          request.addEventListener(
            "success",
            () => {
              this.transaction.db
                .transaction("reviews", "readwrite")
                .objectStore("reviews")
                .put(current)
            },
            { once: true }
          )
          return request
        })
      try {
        expect(
          await discardMismatchedReviews(scope, { rows: 1, columns: 3 })
        ).toEqual([])
      } finally {
        race.mockRestore()
      }
      expect(await loadPageReview(original)).toEqual(current)
    }
  )

  it("discards this binder's reviews whose cell count is not rows x columns", async () => {
    const old = { ...review(1, { cells: 2 }), reviewId: "retired" }
    await savePageReview(old)
    await savePageReview(review(2, { cells: 3 }))
    await savePageReview(review(3, { cells: 2, userId: "user-2" }))

    // The Layout is now 1 row by 3 columns.
    const discarded = await discardMismatchedReviews(scope, {
      rows: 1,
      columns: 3,
    })

    expect(discarded).toEqual([1])
    await expect(savePageReview(old)).rejects.toThrow(/moved|recovery/)
    const fresh = { ...old, reviewId: "fresh", cells: old.cells.slice(0, 1) }
    await savePageReview(fresh)
    await preparePageReviewConfirmation(fresh, "fresh-attempt")
    expect((await loadPageReview(fresh))?.confirmation).toBe("saving")
    // The fresh review remains protected while Confirm is in flight.
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([1, 2])
    expect(
      (await listPageReviews("user-2", "col-1")).map((r) => r.page)
    ).toEqual([3])
  })
})

describe("shiftLeafReviews keeps the Page photo with its review", () => {
  const scope = { userId: "user-1", collectionId: "col-1" }
  const corners: Corners = [
    { x: 0.1, y: 0.1 },
    { x: 0.9, y: 0.1 },
    { x: 0.9, y: 0.9 },
    { x: 0.1, y: 0.9 },
  ]
  // A review whose Page photo says which Page it was saved for, so a move can be checked.
  const withPhoto = (page: number): PendingPageReview => ({
    ...review(page),
    // SAFETY: Node's Blob reads the same as the DOM Blob that a Page photo is typed as.
    photo: new NodeBlob([`page-${page}`]) as Blob,
    corners,
  })
  // The Pages left in this binder, with the text of each Page photo and its corners.
  async function reviewsLeft() {
    const reviews = await listPageReviews(scope.userId, scope.collectionId)
    return Promise.all(
      reviews.map(async (r) => ({
        page: r.page,
        photo: await r.photo?.text(),
        corners: r.corners,
      }))
    )
  }

  it("moves the shifted reviews to their new Pages with their photos and corners", async () => {
    await savePageReview(withPhoto(1))
    await savePageReview(withPhoto(3))
    await savePageReview(withPhoto(4))

    const discarded = await shiftLeafReviews(
      await committedLeafChange(scope, { kind: "add", leaf: 2 })
    )

    expect(discarded).toEqual([])
    expect(await reviewsLeft()).toEqual([
      { page: 1, photo: "page-1", corners },
      { page: 5, photo: "page-3", corners },
      { page: 6, photo: "page-4", corners },
    ])
  })

  it("drops a removed Leaf's own Pages and moves the later reviews with their photos and corners", async () => {
    for (const page of [1, 2, 3, 4, 5, 6]) {
      await savePageReview(withPhoto(page))
    }

    const discarded = await shiftLeafReviews(
      await committedLeafChange(scope, { kind: "remove", leaf: 2 })
    )

    expect(discarded).toEqual([3, 4])
    expect(await reviewsLeft()).toEqual([
      { page: 1, photo: "page-1", corners },
      { page: 2, photo: "page-2", corners },
      { page: 3, photo: "page-5", corners },
      { page: 4, photo: "page-6", corners },
    ])
  })
})
