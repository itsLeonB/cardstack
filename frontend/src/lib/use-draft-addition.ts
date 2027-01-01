import { useCallback, useEffect, useRef, useState } from "react"
import { useForm, useStore } from "@tanstack/react-form"
import { z } from "zod"
import {
  AddCollectionEntryBody,
  addCollectionEntryBodyQuantityMax,
} from "@/generated/endpoints/inventory/inventory.zod"
import { blurValidationLogic } from "./form-validation"
import { matchScannedCard } from "@/generated/endpoints/scan/scan"
import type { CardSummary, EnvelopeMatchResult } from "@/generated/models"
import { loadDraft, saveDraft } from "./draft-addition"
import type { Mark } from "./draft-addition"
import { MAX_MATCHES_IN_FLIGHT, MatchQueue } from "./match-queue"
import { hasScanFilter, NO_SCAN_FILTER, scanFilterParams } from "./scan-filter"
import type { ScanFilter } from "./scan-filter"

const MATCH_TIMEOUT_MS = 20_000
/** How many candidates an unsure Scan keeps for its dropdown. */
export const MAX_CANDIDATES = 5

export type ScanStatus = "queued" | "loading" | "resolved" | "failed"

/**
 * One photographed card in the Draft Addition. Only `resolved` Scans are kept
 * in local storage; the photo of a pending or failed one lives in memory so
 * Retry can re-send it.
 */
export interface Scan {
  key: string
  status: ScanStatus
  quantity: number
  photo?: Blob
  /** The chosen Card; none when the matcher saw no card in the photo. */
  cardId?: string
  /** Up to MAX_CANDIDATES Cards when the matcher was not confident, top first; empty when it was. */
  candidateIds: string[]
  /** Set when the Scan is marked: it adds nothing and is set aside on confirm. */
  mark?: Mark
  reason?: string
  /** The match response as the API sent it, kept with a resolved Scan. */
  detection?: EnvelopeMatchResult
  /** Where the chosen Card sits in the Reprints list, when the user picked it from "Other prints". */
  reprintPosition?: number
  /** The Scan Filter this photo was matched with; later changes leave it alone. */
  filter?: ScanFilter
}

// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: scanRequestFields } = AddCollectionEntryBody
const emptyDraft = { scans: new Array<Scan>() }

export const scanSchema = z.custom<Scan>().superRefine((scan, context) => {
  if (scan.status !== "resolved" || scan.mark) return
  if (!scanRequestFields.cardId.min(1).safeParse(scan.cardId).success)
    context.addIssue({
      code: "custom",
      message: "Choose a card or use a mark from the card menu.",
    })
  if (!scanRequestFields.quantity.safeParse(scan.quantity).success)
    context.addIssue({
      code: "custom",
      message:
        "Enter a whole quantity from 1 to " +
        addCollectionEntryBodyQuantityMax.toLocaleString("en-US") +
        ".",
    })
})

let lastKey = 0
const newKey = () => `scan-${++lastKey}`

/** The Draft Addition for one Collection (remount per Collection). Matches run through a queue of at most MAX_MATCHES_IN_FLIGHT. */
export function useScanDraft(
  userId: string,
  collectionId: string,
  announce: (message: string) => void
) {
  const form = useForm({
    defaultValues: emptyDraft,
    validationLogic: blurValidationLogic,
    validators: { onSubmit: z.object({ scans: z.array(scanSchema) }) },
  })
  const scans = useStore(form.store, (state) => state.values.scans)
  // Nothing is saved before the saved Scans are back, so the empty first render cannot overwrite them.
  const [restored, setRestored] = useState(false)
  // Cards the matcher has returned this visit, so a row shows at once.
  const seen = useRef(new Map<string, CardSummary>())
  const cancelled = useRef(new Set<string>())
  const announceRef = useRef(announce)
  announceRef.current = announce
  // A Scan removed or discarded mid-match must not announce its result.
  const say = (key: string, message: string) => {
    if (!cancelled.current.has(key)) announceRef.current(message)
  }

  const patch = useCallback(
    (key: string, change: Partial<Scan>) => {
      const index = form.state.values.scans.findIndex(
        (scan) => scan.key === key
      )
      if (index < 0) return
      const name = `scans[${index}]` as const
      form.setFieldValue(name, (scan) => ({ ...scan, ...change }))
      if (
        form.getFieldMeta(name)?.isBlurred ||
        form.state.submissionAttempts > 0
      )
        void form.validateField(name, "blur")
    },
    [form]
  )

  const [queue] = useState(
    () =>
      new MatchQueue<{ photo: Blob; filter: ScanFilter }>(
        MAX_MATCHES_IN_FLIGHT,
        async (key, { photo, filter }, signal) => {
          patch(key, { status: "loading" })
          try {
            const response = await matchScannedCard(
              photo,
              scanFilterParams(filter),
              { signal }
            )
            if (response.status !== 200) throw new Error("match failed")
            const { confident, candidates, empty } = response.data.data
            for (const { card } of candidates ?? [])
              seen.current.set(card.id, card)
            const top = candidates?.[0]?.card
            if (empty) {
              patch(key, {
                status: "resolved",
                cardId: undefined,
                candidateIds: [],
                mark: "empty",
                detection: response.data,
              })
              say(key, "No card found.")
            } else if (!top) {
              // A limited search can find nothing while still showing a card.
              if (hasScanFilter(filter)) {
                patch(key, {
                  status: "resolved",
                  cardId: undefined,
                  candidateIds: [],
                  mark: "unidentified",
                  detection: response.data,
                })
                say(key, "No card found inside the filter.")
              } else {
                patch(key, { status: "failed", reason: "No card matched." })
                say(key, "Scan failed: no card matched.")
              }
            } else if (confident) {
              patch(key, {
                status: "resolved",
                cardId: top.id,
                candidateIds: [],
                detection: response.data,
              })
              say(key, `Matched ${top.name}.`)
            } else {
              patch(key, {
                status: "resolved",
                cardId: top.id,
                detection: response.data,
                candidateIds: candidates!
                  .slice(0, MAX_CANDIDATES)
                  .map((c) => c.card.id),
              })
              say(
                key,
                `Possible match: ${top.name}. Choose another card if it is wrong.`
              )
            }
          } catch {
            if (cancelled.current.has(key)) return
            patch(key, {
              status: "failed",
              reason: "Could not match this photo.",
            })
            say(key, "Scan failed: could not match this photo.")
          }
        },
        MATCH_TIMEOUT_MS
      )
  )

  useEffect(() => () => queue.cancelAll(), [queue])
  useEffect(() => {
    if (!restored) return
    void saveDraft(
      userId,
      collectionId,
      scans.flatMap((s) =>
        s.status === "resolved"
          ? [
              {
                cardId: s.cardId,
                quantity: s.quantity,
                candidateIds: s.candidateIds,
                mark: s.mark,
                photo: s.photo,
                detection: s.detection,
                reprintPosition: s.reprintPosition,
                filter: s.filter,
              },
            ]
          : []
      )
    )
  }, [userId, collectionId, restored, scans])

  useEffect(() => {
    let live = true
    void loadDraft(userId, collectionId).then((saved) => {
      if (!live) return
      const restoredScans = saved.map((s): Scan => ({
        ...s,
        key: newKey(),
        status: "resolved",
      }))
      form.setFieldValue("scans", (list) => [...list, ...restoredScans])
      setRestored(true)
    })
    return () => {
      live = false
    }
  }, [userId, collectionId])

  return {
    scans,
    form,
    seen: seen.current,
    pendingCount: scans.filter(
      (s) => s.status === "queued" || s.status === "loading"
    ).length,
    capture(photo: Blob, filter: ScanFilter) {
      const key = newKey()
      void form.insertFieldValue("scans", 0, {
        key,
        status: "queued",
        quantity: 1,
        photo,
        candidateIds: [],
        filter,
      })
      queue.add(key, { photo, filter })
    },
    retry(key: string) {
      const scan = scans.find((s) => s.key === key)
      if (!scan?.photo) return
      patch(key, { status: "queued", reason: undefined, mark: undefined })
      queue.add(key, {
        photo: scan.photo,
        filter: scan.filter ?? NO_SCAN_FILTER,
      })
    },
    remove(key: string) {
      cancelled.current.add(key)
      queue.cancel(key)
      const index = form.state.values.scans.findIndex(
        (scan) => scan.key === key
      )
      if (index >= 0) void form.removeFieldValue("scans", index)
    },
    raise(key: string) {
      const scan = form.state.values.scans.find((s) => s.key === key)
      if (scan?.status === "resolved")
        patch(key, { quantity: scan.quantity + 1 })
    },
    lower(key: string) {
      const scan = form.state.values.scans.find((s) => s.key === key)
      if (scan?.status === "resolved")
        patch(key, { quantity: Math.max(1, scan.quantity - 1) })
    },
    choose: (key: string, cardId: string, reprintPosition?: number) =>
      patch(key, { cardId, reprintPosition, mark: undefined }),
    // A mark drops the Reprint choice: the Scan no longer holds a Card.
    mark: (key: string, mark: Mark) =>
      patch(key, { mark, reprintPosition: undefined }),
    discard() {
      for (const s of scans) cancelled.current.add(s.key)
      queue.cancelAll()
      form.reset(emptyDraft, { keepDefaultValues: true })
    },
    /**
     * Takes the copies the Collection has placed out of the draft. Once a commit
     * has not failed, its marked Scans are set aside too. Returns how many Scans
     * are still in the draft, and the Scans that left it: a Scan only partly
     * placed stays, and is reported when its last copy goes.
     */
    removeCopies(placed: Record<string, number>, setAside: boolean) {
      const owed = { ...placed }
      const removed: Scan[] = []
      const remaining = scans.flatMap((s) => {
        // A marked Scan is never placed, so it takes no copies, even of its own Card.
        if (s.mark) {
          if (!setAside) return [s]
          removed.push(s)
          return []
        }
        if (s.status !== "resolved" || !s.cardId || !owed[s.cardId]) return [s]
        const taken = Math.min(owed[s.cardId], s.quantity)
        owed[s.cardId] -= taken
        if (s.quantity > taken) return [{ ...s, quantity: s.quantity - taken }]
        removed.push(s)
        return []
      })
      // Keep the hook's empty defaults stable when a partial commit leaves Scans.
      form.reset({ scans: remaining }, { keepDefaultValues: true })
      return { left: remaining.length, removed }
    },
  }
}

/** One row per Card: the quantities of its resolved, unmarked Scans, added together, in first-seen order. */
export function summedRows(scans: Scan[]) {
  const rows = new Map<string, number>()
  for (const s of scans)
    if (s.status === "resolved" && s.cardId && !s.mark)
      rows.set(s.cardId, (rows.get(s.cardId) ?? 0) + s.quantity)
  return [...rows].map(([cardId, quantity]) => ({ cardId, quantity }))
}
