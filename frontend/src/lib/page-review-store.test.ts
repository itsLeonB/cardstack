import { beforeEach, describe, expect, it, vi } from "vitest"
import { IDBFactory, IDBKeyRange, IDBObjectStore } from "fake-indexeddb"
import { Blob as NodeBlob } from "node:buffer"
import {
  assertPageReviewReady,
  loadPageReviewWriteGeneration,
  listPageReviews,
  loadPageInsertion,
  savePageInsertion,
  recoverPageInsertion,
  loadPageReview,
  removePageReview,
  renamePageReview,
  savePageReview,
  preparePageReviewConfirmation,
  discardPageReview,
  cleanupPageReview,
  resolvePageReviewConfirmation,
  setPageReviewConfirmation,
} from "./page-review-store"
import type { PendingPageReview } from "./page-review-store"
import { transactStore } from "@/lib/indexed-db"

// jsdom's Blob does not survive the in-memory IndexedDB's structured clone, so
// photos here are Node's Blob, which does and is what a browser's Blob is to IndexedDB.
// SAFETY: Node's Blob reads the same as the DOM Blob that a cell's photo is typed as.
const photo = () => new NodeBlob(["cell"]) as Blob

const review = (page: number, collectionId = "col-1"): PendingPageReview => ({
  userId: "user-1",
  collectionId,
  page,
  grid: { rows: 1, columns: 2 },
  cells: [
    {
      photo: photo(),
      match: { status: "matched", confident: true, candidates: [] },
      cardId: "card-1",
    },
    {
      photo: photo(),
      match: { status: "failed" },
      mark: "empty",
    },
  ],
})

const key = (page: number, userId = "user-1", collectionId = "col-1") => ({
  userId,
  collectionId,
  page,
})

beforeEach(() => {
  // A fresh in-memory database for every test.
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
})

describe("page review store", () => {
  it.each(["prepared", "unknown", "added", "refused"] as const)(
    "does not downgrade a recorded unknown outcome from cached %s",
    async (outcome) => {
      const cached = {
        ...key(0),
        page: 0 as const,
        operationId: "shared",
        boundary: 1,
        outcome,
      }
      await savePageInsertion(cached)
      // Another tab records submission without updating this tab's cache.
      await transactStore(
        "cardstack-page-reviews",
        "reviews",
        ["userId", "collectionId", "page"],
        "readwrite",
        (store) => store.put({ ...cached, outcome: "unknown" })
      )
      const loaded = await loadPageInsertion(cached)
      expect(loaded?.outcome).toBe(
        outcome === "added" || outcome === "refused" ? outcome : "unknown"
      )
    }
  )

  it("finishes one confirmed review without invalidating edits on another Page", async () => {
    const completed = {
      ...review(1),
      reviewId: "completed",
      confirmation: "confirmed" as const,
    }
    const editing = { ...review(2), reviewId: "unrelated" }
    await savePageReview(completed)
    await savePageReview(editing)
    await cleanupPageReview(completed)
    await expect(
      assertPageReviewReady(completed, undefined, false, { page: 1 })
    ).rejects.toThrow(/moved|recovery/)
    await assertPageReviewReady(editing, undefined, false, { page: 2 })
    const fresh: PendingPageReview = { ...review(1), reviewId: "fresh" }
    await expect(savePageReview(fresh)).rejects.toThrow(/moved|recovery/)
    fresh.writeGeneration = await loadPageReviewWriteGeneration(fresh)
    await assertPageReviewReady(fresh, undefined, false, {
      page: 1,
      generation: fresh.writeGeneration,
    })
    await savePageReview(fresh)
    await expect(
      preparePageReviewConfirmation(
        { ...fresh, writeGeneration: undefined },
        "stale"
      )
    ).rejects.toThrow(/moved|recovery/)
    await preparePageReviewConfirmation(fresh, "fresh-attempt")
    await savePageReview({
      ...editing,
      cells: editing.cells.map((cell) => ({ ...cell, mark: "empty" as const })),
    })
    expect(
      (await loadPageReview(editing))?.cells.every(
        (cell) => cell.mark === "empty"
      )
    ).toBe(true)
    await preparePageReviewConfirmation(editing, "unrelated-attempt")
    expect((await loadPageReview(editing))?.confirmation).toBe("saving")
    await expect(
      savePageReview({ ...completed, confirmation: undefined })
    ).rejects.toThrow(/moved|recovery/)
  })

  it.each(["attempt", "generation"])(
    "preserves a newer Confirm %s when stale cleanup uses the same review identity",
    async (changed) => {
      const current = {
        ...review(1),
        reviewId: "same-review",
        confirmation: "confirmed" as const,
        confirmationAttemptId: "new-attempt",
      }
      await savePageReview(current)
      const before = await loadPageReview(current)
      await cleanupPageReview({
        ...current,
        confirmationAttemptId:
          changed === "attempt" ? "old-attempt" : "new-attempt",
        writeGeneration:
          changed === "generation" ? "old-generation" : undefined,
      })
      expect(await loadPageReview(current)).toEqual(before)
      await assertPageReviewReady(current, undefined, false, { page: 1 })
    }
  )

  it("atomically protects the final Confirm snapshot from autosaves", async () => {
    const original = { ...review(3), reviewId: "same-review" }
    await savePageReview(original)
    const final: PendingPageReview = {
      ...original,
      grid: { rows: 2, columns: 1 },
      cells: original.cells.map((cell) => ({
        ...cell,
        mark: "unidentified" as const,
      })),
      photo: photo(),
      corners: [
        { x: 0, y: 0 },
        { x: 1, y: 0 },
        { x: 1, y: 1 },
        { x: 0, y: 1 },
      ],
    }
    const before = savePageReview({ ...original, cells: [] })
    const prepare = preparePageReviewConfirmation(final, "attempt-1")
    const after = savePageReview({ ...original, cells: [] })
    const outcomes = await Promise.allSettled([before, prepare, after])
    expect(outcomes.map((outcome) => outcome.status)).toEqual([
      "fulfilled",
      "fulfilled",
      "rejected",
    ])
    expect(await loadPageReview(original)).toEqual({
      ...final,
      confirmation: "saving",
      confirmationAttemptId: "attempt-1",
    })
  })

  it.each([undefined, "confirmed"] as const)(
    "rejects a stale HTTP marker (%s) even when the review identity is reused",
    async (outcome) => {
      const original = { ...review(3), reviewId: "same-review" }
      await savePageReview(original)
      await preparePageReviewConfirmation(original, "attempt-1")
      const first = (await loadPageReview(original))!
      await setPageReviewConfirmation(first, undefined)
      await preparePageReviewConfirmation(original, "attempt-2")
      const newer = await loadPageReview(original)
      await expect(
        setPageReviewConfirmation(first, outcome)
      ).rejects.toBeDefined()
      await expect(
        resolvePageReviewConfirmation(first, "saved")
      ).rejects.toThrow(/moved|recovery/)
      expect(await loadPageReview(original)).toEqual(newer)
    }
  )

  it("never clears a committed marker when a late failure uses the same attempt", async () => {
    const original = { ...review(3), reviewId: "same-review" }
    await savePageReview(original)
    await preparePageReviewConfirmation(original, "attempt-1")
    const attempt = (await loadPageReview(original))!
    await setPageReviewConfirmation(attempt, "confirmed")
    const committed = await loadPageReview(original)
    await expect(
      setPageReviewConfirmation(attempt, undefined)
    ).rejects.toBeDefined()
    expect(await loadPageReview(original)).toEqual(committed)
  })

  it("leaves legacy uncertain reviews protected without an attempt receipt", async () => {
    const legacy = { ...review(3), confirmation: "saving" as const }
    await savePageReview(legacy)
    await expect(
      resolvePageReviewConfirmation(legacy, "not-saved")
    ).rejects.toThrow(/moved|recovery/)
    expect(await loadPageReview(legacy)).toEqual(legacy)
  })

  it("keeps a discarded identity invalid while a fresh review can save", async () => {
    const discarded = { ...review(3), reviewId: "discarded" }
    await savePageReview(discarded)
    await discardPageReview(discarded)
    expect(await loadPageReview(discarded)).toBeUndefined()
    await expect(savePageReview(discarded)).rejects.toThrow(/moved|recovery/)
    const fresh = { ...review(3), reviewId: "fresh" }
    await savePageReview(fresh)
    expect((await loadPageReview(fresh))?.reviewId).toBe("fresh")
  })

  it("keeps a resolved attempt invalid after its replacement is discarded", async () => {
    const original = {
      ...review(3),
      reviewId: "old-attempt",
      confirmationAttemptId: "attempt-1",
      confirmation: "saving" as const,
    }
    await savePageReview(original)
    const editing = await resolvePageReviewConfirmation(original, "not-saved")
    await discardPageReview(editing)
    await expect(
      savePageReview({ ...original, confirmation: undefined })
    ).rejects.toThrow(/moved|recovery/)
    expect(await loadPageReview(original)).toBeUndefined()
  })

  it("makes owner resolution conditional on the same saving review and invalidates old decisions", async () => {
    const original = {
      ...review(3),
      reviewId: "first-attempt",
      confirmationAttemptId: "attempt-1",
      confirmation: "saving" as const,
    }
    await savePageReview(original)
    const editing = await resolvePageReviewConfirmation(original, "not-saved")
    expect((await loadPageReview(key(3)))?.confirmation).toBeUndefined()
    expect(editing.reviewId).not.toBe(original.reviewId)
    await preparePageReviewConfirmation(editing, "attempt-2")
    const nextAttempt = (await loadPageReview(key(3)))!
    await expect(
      resolvePageReviewConfirmation(original, "saved")
    ).rejects.toThrow(/moved|recovery/)
    expect(await loadPageReview(key(3))).toEqual(nextAttempt)
    await resolvePageReviewConfirmation(nextAttempt, "saved")
    expect((await loadPageReview(key(3)))?.confirmation).toBe("confirmed")
    await expect(
      resolvePageReviewConfirmation(editing, "not-saved")
    ).rejects.toThrow(/moved|recovery/)
    expect((await loadPageReview(key(3)))?.confirmation).toBe("confirmed")
  })

  it.each(["missing", "editing", "reviewId", "revision", "attemptId"])(
    "leaves a %s review unchanged by a stale resolution",
    async (changed) => {
      const original = {
        ...review(3),
        reviewId: "expected",
        confirmationAttemptId: "active-attempt",
        confirmation: "saving" as const,
      }
      if (changed !== "missing")
        await savePageReview({
          ...original,
          ...(changed === "editing" && { confirmation: undefined }),
          ...(changed === "reviewId" && { reviewId: "replacement" }),
        })
      const before = await loadPageReview(key(3))
      await expect(
        resolvePageReviewConfirmation(
          {
            ...original,
            ...(changed === "revision" && { revision: "old-revision" }),
            ...(changed === "attemptId" && {
              confirmationAttemptId: "old-attempt",
            }),
          },
          "not-saved"
        )
      ).rejects.toThrow(/moved|recovery/)
      expect(await loadPageReview(key(3))).toEqual(before)
    }
  )

  it("claims a binder exclusively until recovery and never replays a consumed operation", async () => {
    await savePageReview(review(3))
    const first = {
      ...key(0),
      page: 0 as const,
      operationId: "first",
      boundary: 2,
      outcome: "unknown" as const,
    }
    const second = { ...first, operationId: "second" }
    const claims = await Promise.allSettled([
      savePageInsertion(first),
      savePageInsertion(second),
    ])
    expect(claims.map((claim) => claim.status).sort()).toEqual([
      "fulfilled",
      "rejected",
    ])
    const claimed = (await loadPageInsertion(first))!
    await Promise.all([
      recoverPageInsertion(claimed, "added"),
      recoverPageInsertion(claimed, "added"),
    ])
    await recoverPageInsertion(claimed, "added")
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([4])
    const next = { ...first, operationId: "third" }
    await savePageInsertion(next)
    await recoverPageInsertion(claimed, "added")
    expect((await loadPageInsertion(next))?.operationId).toBe("third")
    await recoverPageInsertion(next, "refused")
  })

  it("clears a consumed claim from memory even when storage fails immediately after commit", async () => {
    const insertion = {
      ...key(0),
      page: 0 as const,
      boundary: 2,
      operationId: "committed",
      outcome: "unknown" as const,
    }
    await savePageInsertion(insertion)
    const remove = IDBObjectStore.prototype.delete
    const spy = vi
      .spyOn(IDBObjectStore.prototype, "delete")
      .mockImplementation(function (this: IDBObjectStore, recordKey) {
        this.transaction.addEventListener(
          "complete",
          () => {
            vi.spyOn(indexedDB, "open").mockImplementation(() => {
              throw new Error("Storage closed")
            })
          },
          { once: true }
        )
        return remove.call(this, recordKey)
      })
    try {
      expect(await recoverPageInsertion(insertion, "refused")).toBeUndefined()
      await expect(loadPageInsertion(insertion)).rejects.toThrow(
        "Storage closed"
      )
    } finally {
      spy.mockRestore()
      vi.restoreAllMocks()
    }
  })

  it("returns and caches another tab's newer claim without a post-commit read", async () => {
    const first = {
      ...key(0),
      page: 0 as const,
      boundary: 2,
      operationId: "old",
      outcome: "unknown" as const,
    }
    const next = { ...first, operationId: "new" }
    await savePageInsertion(first)
    // Another realm has its own cache but writes the same browser database.
    await new Promise<void>((resolve, reject) => {
      const open = indexedDB.open("cardstack-page-reviews", 1)
      open.onsuccess = () => {
        const db = open.result
        const tx = db.transaction("reviews", "readwrite")
        tx.objectStore("reviews").put(next)
        tx.oncomplete = () => {
          db.close()
          resolve()
        }
        tx.onabort = () => {
          db.close()
          reject(tx.error)
        }
      }
      open.onerror = () => reject(open.error)
    })
    const get = IDBObjectStore.prototype.get
    vi.spyOn(IDBObjectStore.prototype, "get").mockImplementationOnce(function (
      this: IDBObjectStore,
      recordKey
    ) {
      this.transaction.addEventListener(
        "complete",
        () => {
          vi.spyOn(indexedDB, "open").mockImplementation(() => {
            throw new Error("Storage closed")
          })
        },
        { once: true }
      )
      return get.call(this, recordKey)
    })
    try {
      expect(await recoverPageInsertion(first, "added")).toEqual(next)
      expect(await loadPageInsertion(first)).toEqual(next)
    } finally {
      vi.restoreAllMocks()
    }
  })

  it("retries aborted recovery without losing or shifting reviews twice", async () => {
    const completed = {
      ...review(3),
      reviewId: "completed",
      confirmation: "confirmed" as const,
    }
    await savePageReview(completed)
    await cleanupPageReview(completed)
    const draft = {
      ...review(3),
      reviewId: "fresh",
      writeGeneration: await loadPageReviewWriteGeneration(completed),
    }
    await savePageReview(draft)
    const insertion = {
      ...key(0),
      page: 0 as const,
      boundary: 2,
      operationId: "abort",
      outcome: "unknown" as const,
    }
    await savePageInsertion(insertion)
    const put = IDBObjectStore.prototype.put
    const abort = vi
      .spyOn(IDBObjectStore.prototype, "put")
      .mockImplementationOnce(function (
        this: IDBObjectStore,
        value,
        recordKey
      ) {
        const request = put.call(this, value, recordKey)
        request.addEventListener("success", () => this.transaction.abort(), {
          once: true,
        })
        return request
      })
    await expect(recoverPageInsertion(insertion, "added")).rejects.toBeDefined()
    abort.mockRestore()
    expect(await loadPageReview(draft)).toEqual(draft)
    expect(await loadPageInsertion(insertion)).toEqual({
      ...insertion,
      outcome: "added",
    })
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([3])
    await recoverPageInsertion(insertion, "added")
    await recoverPageInsertion(insertion, "added")
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([4])
    const shifted = (await loadPageReview(key(4)))!
    expect(shifted.writeGeneration).toBeUndefined()
    await savePageReview(shifted)
    await preparePageReviewConfirmation(shifted, "shifted-attempt")
    expect((await loadPageReview(shifted))?.confirmation).toBe("saving")
    await expect(savePageReview(draft)).rejects.toThrow(/moved|recovery/)
  })

  it("saves a review and loads it back by user, Collection and Page", async () => {
    await savePageReview(review(3))

    const loaded = await loadPageReview(key(3))
    expect(loaded?.page).toBe(3)
    expect(loaded?.grid).toEqual({ rows: 1, columns: 2 })
    expect(loaded?.cells).toHaveLength(2)
    expect(loaded?.cells[0].photo).toBeInstanceOf(NodeBlob)
    expect(loaded?.cells[0].cardId).toBe("card-1")
    expect(loaded?.cells[1].mark).toBe("empty")
    expect(await loadPageReview(key(4))).toBeUndefined()
  })

  it("overwrites the review for the same key, so the last save wins", async () => {
    await savePageReview(review(3))
    await savePageReview({ ...review(3), cells: [] })

    expect((await loadPageReview(key(3)))?.cells).toEqual([])
  })

  it("keeps another user's review and another binder's review apart", async () => {
    await savePageReview(review(3))

    expect(await loadPageReview(key(3, "user-2"))).toBeUndefined()
    expect(await loadPageReview(key(3, "user-1", "col-2"))).toBeUndefined()
  })

  it("lists one binder's reviews for one user, in Page order", async () => {
    await savePageReview(review(5))
    await savePageReview(review(2))
    await savePageReview(review(2, "col-2"))
    await savePageReview({ ...review(9), userId: "user-2" })

    const listed = await listPageReviews("user-1", "col-1")
    expect(listed.map((r) => r.page)).toEqual([2, 5])
  })

  it("removes a review, and removing a missing one is not an error", async () => {
    await savePageReview(review(3))

    await removePageReview(review(3))
    await removePageReview(review(3))
    expect(await loadPageReview(key(3))).toBeUndefined()
  })

  it("moves a review to another Page number", async () => {
    await savePageReview(review(3))

    await renamePageReview(key(3), 4)
    expect(await loadPageReview(key(3))).toBeUndefined()
    expect((await loadPageReview(key(4)))?.cells).toHaveLength(2)
  })

  it("rejects when IndexedDB is missing, so the caller can fall back", async () => {
    vi.stubGlobal("indexedDB", undefined)

    await expect(savePageReview(review(3))).rejects.toThrow()
    await expect(loadPageReview(key(3))).rejects.toThrow()
  })
})
