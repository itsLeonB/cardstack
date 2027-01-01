import { FieldError } from "@/components/ui/field"
import { useEffect, useRef, useState } from "react"
import {
  keepPreviousData,
  useIsMutating,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import type { MutationFilters } from "@tanstack/react-query"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  getBinderPage,
  getGetBinderPageQueryKey,
  getClearBinderSlotMutationKey,
  getMarkBinderSlotUnidentifiedMutationKey,
  getMoveBinderSlotMutationKey,
  getPlaceBinderCardMutationKey,
  getPlaceBinderCardsMutationKey,
  getReplaceBinderPageMutationKey,
  useAddBinderLeaf,
  useAddBinderPage,
  useRemoveBinder,
  useRemoveBinderLeaf,
  useUpdateBinderGrid,
} from "@/generated/endpoints/binder/binder"
import type {
  BinderPage,
  BinderSlot,
  BinderSlotTarget,
} from "@/generated/models"
import { BinderLayoutForm } from "@/components/collections/binder-layout-form"
import type { BinderLayoutValues } from "@/components/collections/binder-layout-form"
import { BinderMoveBanner } from "@/components/collections/binder-move-banner"
import { BinderPageGrid } from "@/components/collections/binder-page-grid"
import { SlotPanel } from "@/components/collections/binder-slot-panel"
import { useBinderMove } from "@/components/collections/use-binder-move"
import { PageScanScreen } from "@/components/scan/page-scan"
import { PendingReviewBanner } from "@/components/scan/pending-review-banner"
import { PendingReviewNotice } from "@/components/scan/pending-review-notice"
import { ScanThisPageButton } from "@/components/scan/scan-this-page-button"
import { invalidatePendingReviews } from "@/lib/use-pending-reviews"
import {
  listPageReviews,
  PageReviewBlockedError,
  withPageReviewLock,
  loadPageInsertion,
  loadPageReviewRevision,
  loadPageReviewWriteGeneration,
  assertPageReviewReady,
  savePageInsertion,
  savePageInsertionRequest,
  recoverPageInsertion,
  loadLeafChange,
  saveLeafChange,
  setLeafChangeOutcome,
  shiftLeafReviews,
} from "@/lib/page-review-store"
import type {
  LeafChangeJournal,
  PageInsertion,
  PendingPageReview,
} from "@/lib/page-review-store"
import { discardMismatchedReviews } from "@/lib/page-review-leaf"
import type { LeafChange } from "@/lib/page-review-shift"
import { useSession } from "@/lib/session"
import { authLostHandled } from "@/lib/http"
import { errorDetail, NETWORK_ERROR } from "@/lib/collections"
import {
  invalidateBinder,
  pageOf,
  refreshAfterRemoveBinder,
  slotKey,
} from "@/lib/binder"
import type { SlotRef } from "@/lib/binder"

// A swipe shorter than this is a scroll or a tap, not a page turn.
const SWIPE_MIN_PX = 50

function insertionRefused(status: number, code?: string) {
  return (
    status >= 400 &&
    status < 500 &&
    status !== 401 &&
    status !== 403 &&
    code !== "binder_page_insertion_conflict"
  )
}

/** Turns through one binder Page at a time, with its Leaf actions. */
export function BinderView({
  collectionId,
  jumpTo,
  onJumpApplied,
}: {
  collectionId: string
  /** A Slot to show: turns to its Page and highlights it. A new object per tap. */
  jumpTo?: BinderSlotTarget | null
  /** Clears `jumpTo` once applied, so a remount does not jump again. */
  onJumpApplied?: () => void
}) {
  const queryClient = useQueryClient()
  const slotWriteKeys = [
    getClearBinderSlotMutationKey(),
    getMarkBinderSlotUnidentifiedMutationKey(),
    getMoveBinderSlotMutationKey(),
    getPlaceBinderCardMutationKey(),
    getPlaceBinderCardsMutationKey(),
    getReplaceBinderPageMutationKey(),
  ]
  const slotWriteFilter: MutationFilters = {
    predicate: (mutation) => {
      if (
        !slotWriteKeys.some(
          (key) => key[0] === mutation.options.mutationKey?.[0]
        )
      )
        return false
      // SAFETY: each matching generated binder mutation requires a Collection id.
      return (mutation.state.variables as { id: string }).id === collectionId
    },
  }
  const slotWritesPending = useIsMutating(slotWriteFilter) > 0
  const [requestedPage, setRequestedPage] = useState(1)
  const [jumpText, setJumpText] = useState("")
  const [jumpError, setJumpError] = useState<string | null>(null)
  const [leafError, setLeafError] = useState<string | null>(null)
  const [editingLayout, setEditingLayout] = useState(false)
  const [layoutError, setLayoutError] = useState<string | null>(null)
  const [confirmingRemove, setConfirmingRemove] = useState(false)
  const [scanning, setScanning] = useState(false)
  const [resuming, setResuming] = useState<PendingPageReview>()
  // Bumped once the stored reviews change, so the banner reads them again.
  const [reviewsVersion, setReviewsVersion] = useState(0)
  const { user } = useSession()
  const userId = user?.id
  // Set once the Layout is gone, so the Page queries stop before the
  // Collection refetch unmounts this view.
  const [detached, setDetached] = useState(false)
  const touchStart = useRef<{ x: number; y: number } | null>(null)
  // The Slot whose actions are open. Only the Page it was tapped on shows it.
  const [selectedSlot, setSelectedSlot] = useState<SlotRef | null>(null)
  // The tapped tile, so focus can go back to it when the panel closes.
  const openerRef = useRef<HTMLButtonElement | null>(null)
  // A Slot a jump brought into view. It is only highlighted, not opened.
  const [highlighted, setHighlighted] = useState<SlotRef | null>(null)
  const pageRef = useRef<HTMLElement>(null)
  // Set by a jump, so the Slot takes focus once its Page is on screen.
  const jumpFocus = useRef(false)

  // Keep the previous Page on screen while the next one loads, so a turn does
  // not flash the grid away.
  const query = useQuery({
    queryKey: getGetBinderPageQueryKey(collectionId, requestedPage),
    queryFn: async ({ signal }) => {
      // The revision belongs to this fetched view, not the later source tap.
      const revision =
        userId && globalThis.indexedDB
          ? await loadPageReviewRevision({ userId, collectionId }).catch(
              () => undefined
            )
          : undefined
      const writeGeneration =
        userId && globalThis.indexedDB
          ? await loadPageReviewWriteGeneration(
              { userId, collectionId, page: requestedPage },
              revision
            ).catch(() => undefined)
          : undefined
      const response = await getBinderPage(collectionId, requestedPage, {
        signal,
      })
      if (authLostHandled(response)) return null
      return { ...response, revision, writeGeneration }
    },
    placeholderData: keepPreviousData,
    enabled: !detached,
  })
  const { moving, moveError, startMove, cancelMove, moveTo } =
    useBinderMove(collectionId)
  const binderPage =
    query.data?.status === 200 ? query.data.data.data : undefined
  const totalPages = binderPage
    ? pageOf(binderPage.layout.leafCount, "back")
    : 0
  const loadError = errorDetail(query.data ?? undefined, NETWORK_ERROR)
  const currentPage = binderPage?.page ?? requestedPage

  const [addingPage, setAddingPage] = useState(false)
  const [changingLeaf, setChangingLeaf] = useState(false)
  const [insertion, setInsertion] = useState<PageInsertion>()
  const [reviewsChecked, setReviewsChecked] = useState(false)
  const [leafChange, setLeafChange] = useState<LeafChangeJournal>()
  const [leafViewStale, setLeafViewStale] = useState(false)
  const [refreshingLeaf, setRefreshingLeaf] = useState(false)
  const [leafInspection, setLeafInspection] = useState<{
    operationId?: string
    page: BinderPage
  }>()
  const leafInspectionReady =
    !leafViewStale &&
    !!binderPage &&
    leafInspection?.operationId === leafChange?.operationId &&
    leafInspection?.page === binderPage
  const reviewsBlocked =
    !reviewsChecked ||
    insertion !== undefined ||
    leafChange !== undefined ||
    changingLeaf

  const rows = binderPage?.layout.rows
  const columns = binderPage?.layout.columns
  const pageUnavailable = !binderPage && (query.isError || query.data != null)
  useEffect(() => {
    setReviewsChecked(false)
    if (!userId) {
      setLeafChange(undefined)
      setReviewsChecked(true)
      return
    }
    if (!globalThis.indexedDB) {
      let current = true
      void loadLeafChange({ userId, collectionId })
        .catch(() => undefined)
        .then((found) => {
          if (!current) return
          setLeafChange(found)
          setReviewsChecked(true)
        })
      return () => {
        current = false
      }
    }
    if ((rows === undefined || columns === undefined) && !pageUnavailable)
      return
    let current = true
    const show = async (found: PageInsertion | undefined) => {
      const pendingLeaf = await loadLeafChange({ userId, collectionId }).catch(
        () => undefined
      )
      if (!current) return
      setLeafChange(pendingLeaf)
      setInsertion(found)
      setReviewsChecked(true)
    }
    withPageReviewLock({ userId, collectionId }, async () => {
      const found = await loadPageInsertion({ userId, collectionId })
      const pendingLeaf = await loadLeafChange({ userId, collectionId })
      if (current) setLeafChange(pendingLeaf)
      if (found || pendingLeaf || rows === undefined || columns === undefined)
        return found
      const pages = await discardMismatchedReviews(
        { userId, collectionId },
        { rows, columns }
      )
      if (pages.length > 0) {
        toast.info(
          `Discarded the pending review of Page ${pages.join(" and Page ")}: the Layout changed.`
        )
        setReviewsVersion((version) => version + 1)
        void invalidatePendingReviews(queryClient)
      }
      return undefined
    }).then(show, () => {
      void loadPageInsertion({ userId, collectionId }).then(show, () => {
        if (current) void show(undefined)
      })
    })
    return () => {
      current = false
    }
  }, [queryClient, userId, collectionId, rows, columns, pageUnavailable])

  async function recoverInsertion() {
    if (!userId || !insertion) return
    setAddingPage(true)
    try {
      const expired = await withPageReviewLock(insertion, async () => {
        await loadPageReviewRevision(insertion)
        const current = await loadPageInsertion(insertion)
        if (!current || current.operationId !== insertion.operationId) {
          setInsertion(current)
          return
        }
        let resolved = current.outcome
        if (resolved === "unknown") {
          if (!current.request)
            throw new PageReviewBlockedError(
              "This older operation has no saved request. Keep it blocked; it cannot be retried safely."
            )
          const response = await addPageMutation.mutateAsync({
            id: collectionId,
            data: current.request,
          })
          if (authLostHandled(response)) return true
          if (
            response.status !== 201 &&
            !insertionRefused(
              response.status,
              "code" in response.data ? response.data.code : undefined
            )
          )
            throw new PageReviewBlockedError(
              "The server result is not known. Recover pending scans to retry the same operation safely."
            )
          resolved = response.status === 201 ? "added" : "refused"
          if (response.status !== 201)
            toast.error(errorDetail(response, "Could not add a Page.") ?? "")
        }
        setInsertion({ ...current, outcome: resolved })
        setInsertion(await recoverPageInsertion(current, resolved))
      })
      if (expired) return
      invalidateBinder(queryClient, collectionId)
      setLeafError(null)
      setReviewsVersion((version) => version + 1)
      void invalidatePendingReviews(queryClient)
    } catch (reason) {
      setLeafError(
        reason instanceof PageReviewBlockedError
          ? reason.message
          : "Could not recover pending scans. Try again."
      )
    } finally {
      setAddingPage(false)
    }
  }
  const addPageMutation = useAddBinderPage()
  const addLeafMutation = useAddBinderLeaf()
  const removeLeafMutation = useRemoveBinderLeaf()
  const updateGridMutation = useUpdateBinderGrid()
  const removeBinderMutation = useRemoveBinder()

  // The entries list sits below the binder, so the grid scrolls back up to it.
  useEffect(() => {
    if (!jumpTo) return
    jumpFocus.current = true
    setRequestedPage(jumpTo.page)
    setHighlighted(jumpTo)
    pageRef.current?.scrollIntoView({ block: "center" })
    onJumpApplied?.()
  }, [jumpTo, onJumpApplied])

  // Waits for the jumped-to Page: the previous one stays on screen while the
  // next one loads.
  useEffect(() => {
    if (!jumpFocus.current || !binderPage) return
    if (highlighted?.page !== binderPage.page) return
    jumpFocus.current = false
    pageRef.current
      ?.querySelector<HTMLElement>('[aria-pressed="true"]')
      ?.focus()
  }, [binderPage, highlighted])

  // Steps from the requested Page, not the shown one, so two quick taps move
  // two Pages even before the first has loaded.
  function stepPage(delta: number) {
    setRequestedPage((page) => Math.min(Math.max(page + delta, 1), totalPages))
  }

  function handleJump(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setJumpError(null)
    const page = Number(jumpText)
    if (!Number.isInteger(page) || page < 1 || page > totalPages) {
      setJumpError(`Enter a Page from 1 to ${totalPages}.`)
      return
    }
    setRequestedPage(page)
  }

  function handleTouchStart(event: React.TouchEvent) {
    const touch = event.touches[0]
    touchStart.current = touch ? { x: touch.clientX, y: touch.clientY } : null
  }

  function handleTouchEnd(event: React.TouchEvent) {
    const start = touchStart.current
    touchStart.current = null
    const end = event.changedTouches[0]
    if (!start || !end) return
    const dx = end.clientX - start.x
    const dy = end.clientY - start.y
    // A mostly vertical drag is a scroll, not a page turn.
    if (Math.abs(dx) < SWIPE_MIN_PX || Math.abs(dx) <= Math.abs(dy)) return
    stepPage(dx < 0 ? 1 : -1)
  }

  // Pages renumber after a Leaf change, so a Slot picked or highlighted before
  // it no longer names the same Slot.
  function clearSlotMarks() {
    cancelMove()
    setHighlighted(null)
    setSelectedSlot(null)
  }

  // Renumbers the stored reviews of this binder. Without IndexedDB there are none.
  async function refreshLeafView(operationId?: string) {
    setRefreshingLeaf(true)
    setLeafViewStale(true)
    setLeafInspection(undefined)
    try {
      const revision = userId
        ? await loadPageReviewRevision({ userId, collectionId }).catch(
            () => undefined
          )
        : undefined
      let writeGeneration =
        userId && requestedPage === 1
          ? await loadPageReviewWriteGeneration(
              { userId, collectionId, page: 1 },
              revision
            ).catch(() => undefined)
          : undefined
      const first = await getBinderPage(collectionId, 1)
      if (first.status !== 200) return
      const page = Math.min(
        requestedPage,
        pageOf(first.data.data.layout.leafCount, "back")
      )
      if (page !== 1 && userId)
        writeGeneration = await loadPageReviewWriteGeneration(
          { userId, collectionId, page },
          revision
        ).catch(() => undefined)
      const response =
        page === 1 ? first : await getBinderPage(collectionId, page)
      if (response.status !== 200) return
      const queryKey = getGetBinderPageQueryKey(collectionId, page)
      await queryClient.cancelQueries({ queryKey, exact: true })
      const fresh = { ...response, revision, writeGeneration }
      const refreshed = queryClient.setQueryData<typeof fresh>(queryKey, fresh)
      if (!refreshed) return
      setRequestedPage((selected) =>
        Math.min(selected, pageOf(first.data.data.layout.leafCount, "back"))
      )
      clearSlotMarks()
      setLeafInspection({ operationId, page: refreshed.data.data })
      setLeafViewStale(false)
    } catch {
      // Keep Refresh available when recovery committed but the saved binder cannot load.
    } finally {
      setRefreshingLeaf(false)
    }
  }

  async function recoverLeafChange(verified?: "committed" | "refused") {
    if (
      !leafChange ||
      changingLeaf ||
      refreshingLeaf ||
      (verified && !leafInspectionReady)
    )
      return
    setChangingLeaf(true)
    setLeafError(null)
    let recovered = false
    try {
      await withPageReviewLock(leafChange, async () => {
        let current = await loadLeafChange(leafChange)
        if (!current || current.operationId !== leafChange.operationId) {
          setLeafChange(current)
          return
        }
        if (current.outcome === "unknown") {
          if (!verified || leafInspection?.operationId !== current.operationId)
            throw new PageReviewBlockedError(
              "The Leaf result is not known. Verify whether the change saved before resolving it."
            )
          current = await setLeafChangeOutcome(current, verified)
          if (!current || current.operationId !== leafChange.operationId) {
            setLeafChange(current)
            return
          }
        }
        setLeafChange(current)
        await shiftLeafReviews(current)
        recovered = true
        setLeafChange(undefined)
        clearSlotMarks()
      })
      if (!recovered) return
      invalidateBinder(queryClient, collectionId)
      await refreshLeafView()
      setReviewsVersion((version) => version + 1)
      void invalidatePendingReviews(queryClient)
    } catch (reason) {
      setLeafError(
        reason instanceof PageReviewBlockedError
          ? reason.message
          : "Could not recover the Leaf change. Try again."
      )
    } finally {
      setChangingLeaf(false)
    }
  }

  async function addPage(placement: "before" | "after") {
    if (
      !binderPage ||
      !userId ||
      addingPage ||
      reviewsBlocked ||
      queryClient.isMutating(slotWriteFilter) > 0
    )
      return
    setAddingPage(true)
    setLeafError(null)
    const boundary = binderPage.page + (placement === "after" ? 1 : 0)
    const scope = { userId, collectionId }
    let saved = false
    let acquired = false
    try {
      await withPageReviewLock(scope, async () => {
        acquired = true
        let prepared: PageInsertion | undefined
        let attempted = false
        try {
          await assertPageReviewReady(scope, query.data?.revision)
          prepared = {
            ...scope,
            page: 0,
            boundary,
            operationId: crypto.randomUUID(),
            outcome: "prepared",
          }
          await savePageInsertion(prepared)
          setInsertion(prepared)
          // Claim first: autosave cannot add a final-Page review after this snapshot.
          const fresh = await getBinderPage(collectionId, binderPage.page)
          if (authLostHandled(fresh)) {
            setInsertion(await recoverPageInsertion(prepared, "refused"))
            return
          }
          if (fresh.status !== 200)
            throw new PageReviewBlockedError(
              errorDetail(fresh, "Could not read the current binder.") ?? ""
            )
          const reviews = await listPageReviews(userId, collectionId)
          if (reviews.some((review) => review.confirmation))
            throw new PageReviewBlockedError(
              "Finish cleaning up the confirmed scan before adding a Page."
            )
          if (queryClient.isMutating(slotWriteFilter) > 0)
            throw new PageReviewBlockedError(
              "Finish saving Slot changes before adding a Page."
            )
          const request = {
            operationId: prepared.operationId,
            expectedLeafCount: fresh.data.data.layout.leafCount,
            page: binderPage.page,
            placement,
            reserveLastPage: reviews.some(
              (review) => review.page === fresh.data.data.layout.leafCount * 2
            ),
          }
          prepared = await savePageInsertionRequest(prepared, request)
          setInsertion(prepared)
          attempted = true
          const response = await addPageMutation.mutateAsync({
            id: collectionId,
            data: prepared.request!,
          })
          if (authLostHandled(response)) return
          if (response.status !== 201) {
            if (
              !insertionRefused(
                response.status,
                "code" in response.data ? response.data.code : undefined
              )
            )
              throw new PageReviewBlockedError(
                "The server result is not known. Recover pending scans to retry the same operation safely."
              )
            prepared = { ...prepared, outcome: "refused" }
            setInsertion(prepared)
            setInsertion(await recoverPageInsertion(prepared))
            invalidateBinder(queryClient, collectionId)
            toast.error(errorDetail(response, "Could not add a Page.") ?? "")
            return
          }
          saved = true
          clearSlotMarks()
          prepared = { ...prepared, outcome: "added" }
          setInsertion(prepared)
          setInsertion(await recoverPageInsertion(prepared))
          invalidateBinder(queryClient, collectionId)
          setReviewsVersion((version) => version + 1)
          void invalidatePendingReviews(queryClient)
          setRequestedPage(boundary)
        } catch (reason) {
          if (prepared && !attempted) {
            prepared = { ...prepared, outcome: "refused" }
            setInsertion(prepared)
            setInsertion(await recoverPageInsertion(prepared))
          }
          throw reason
        }
      })
    } catch (reason) {
      if (globalThis.indexedDB) {
        const refresh = loadPageInsertion(scope).then(
          (found) => {
            if (found) setInsertion(found)
          },
          () => undefined
        )
        if (acquired) await refresh
        else void refresh
      }
      toast.error(
        saved
          ? "Page added, but pending scans could not move. Do not add it again."
          : reason instanceof PageReviewBlockedError
            ? reason.message
            : NETWORK_ERROR
      )
    } finally {
      setAddingPage(false)
    }
  }

  async function checkLeafReviews() {
    if (!userId) throw new PageReviewBlockedError()
    const scope = { userId, collectionId }
    let active: PageInsertion | undefined
    let activeLeaf: LeafChangeJournal | undefined
    let revision: string | undefined
    let reviews: PendingPageReview[]
    try {
      active = await loadPageInsertion(scope)
      activeLeaf = await loadLeafChange(scope)
      setLeafChange(activeLeaf)
      revision = await loadPageReviewRevision(scope)
      reviews = await listPageReviews(userId, collectionId)
    } catch {
      throw new PageReviewBlockedError(
        "Browser storage is unavailable. Restore storage, then retry this Leaf change."
      )
    }
    if (active || activeLeaf || revision !== query.data?.revision)
      throw new PageReviewBlockedError()
    if (reviews.some((review) => review.confirmation))
      throw new PageReviewBlockedError(
        "Finish cleaning up the saved scan before changing Leaves."
      )
  }

  async function prepareLeafChange(change: LeafChange) {
    await checkLeafReviews()
    if (!userId || queryClient.isMutating(slotWriteFilter) > 0)
      throw new PageReviewBlockedError(
        "Finish saving Slot changes before changing Leaves."
      )
    const prepared: LeafChangeJournal = {
      userId,
      collectionId,
      page: -2,
      operationId: crypto.randomUUID(),
      change,
      outcome: "prepared",
    }
    await saveLeafChange(prepared, query.data?.revision)
    setLeafChange(prepared)
    const pending = await setLeafChangeOutcome(prepared, "unknown")
    if (!pending || pending.operationId !== prepared.operationId)
      throw new PageReviewBlockedError()
    setLeafChange(pending)
    return pending
  }

  async function finishLeafChange(
    journal: LeafChangeJournal,
    outcome: "committed" | "refused"
  ) {
    setLeafChange({ ...journal, outcome })
    const recorded = await setLeafChangeOutcome(journal, outcome)
    if (!recorded || recorded.operationId !== journal.operationId) {
      setLeafChange(recorded)
      throw new PageReviewBlockedError()
    }
    const discarded = await shiftLeafReviews(recorded)
    setLeafChange(undefined)
    return discarded
  }

  async function addLeaf(placement: "before" | "after") {
    if (!binderPage || !userId || changingLeaf || addingPage || reviewsBlocked)
      return
    setLeafError(null)
    setChangingLeaf(true)
    let saved = false
    let owned = false
    try {
      await withPageReviewLock({ userId, collectionId }, async () => {
        owned = true
        const leaf =
          placement === "after" ? binderPage.leaf + 1 : binderPage.leaf
        const journal = await prepareLeafChange({ kind: "add", leaf })
        const response = await addLeafMutation.mutateAsync({
          id: collectionId,
          data: { leaf: binderPage.leaf, placement },
        })
        if (response.status !== 201) {
          if (response.status >= 400 && response.status < 500) {
            await finishLeafChange(journal, "refused")
            if (authLostHandled(response)) return
            toast.error(errorDetail(response, "Could not add a Leaf.") ?? "")
            return
          }
          throw new PageReviewBlockedError(
            "The Leaf result is not known. Verify whether the change saved before resolving it."
          )
        }
        saved = true
        clearSlotMarks()
        await finishLeafChange(journal, "committed")
        setRequestedPage(pageOf(leaf, "front"))
        setReviewsVersion((version) => version + 1)
        void invalidatePendingReviews(queryClient)
      })
    } catch (reason) {
      if (owned) {
        const pending = await loadLeafChange({ userId, collectionId }).then(
          (found) => {
            setLeafChange(found)
            return found
          },
          () => undefined
        )
        await refreshLeafView(pending?.operationId)
      }
      setLeafError(
        saved
          ? "Leaf added, but pending scans could not move. Do not add it again."
          : reason instanceof PageReviewBlockedError
            ? reason.message
            : "The Leaf result is not known. Verify whether the change saved before resolving it."
      )
    } finally {
      if (saved) invalidateBinder(queryClient, collectionId)
      setChangingLeaf(false)
    }
  }

  async function removeLeaf() {
    if (!binderPage || !userId || changingLeaf || addingPage || reviewsBlocked)
      return
    setLeafError(null)
    setChangingLeaf(true)
    let saved = false
    let owned = false
    try {
      await withPageReviewLock({ userId, collectionId }, async () => {
        owned = true
        const journal = await prepareLeafChange({
          kind: "remove",
          leaf: binderPage.leaf,
        })
        const response = await removeLeafMutation.mutateAsync({
          id: collectionId,
          leaf: binderPage.leaf,
        })
        if (response.status !== 200) {
          if (response.status >= 400 && response.status < 500) {
            await finishLeafChange(journal, "refused")
            if (authLostHandled(response)) return
            setLeafError(
              errorDetail(response, "Could not remove this Leaf.") ?? null
            )
            return
          }
          throw new PageReviewBlockedError(
            "The Leaf result is not known. Verify whether the change saved before resolving it."
          )
        }
        saved = true
        clearSlotMarks()
        const nextPage = Math.min(
          pageOf(binderPage.leaf, "front"),
          pageOf(response.data.data.leafCount, "back")
        )
        setRequestedPage(nextPage)
        const pages = await finishLeafChange(journal, "committed")
        if (pages.length > 0)
          toast.info(
            `Discarded the pending review of Page ${pages.join(" and Page ")} with its Leaf.`
          )
        setReviewsVersion((version) => version + 1)
        void invalidatePendingReviews(queryClient)
      })
    } catch (reason) {
      if (owned) {
        const pending = await loadLeafChange({ userId, collectionId }).then(
          (found) => {
            setLeafChange(found)
            return found
          },
          () => undefined
        )
        await refreshLeafView(pending?.operationId)
      }
      setLeafError(
        saved
          ? "Leaf removed, but pending scans could not move. Do not remove another Leaf."
          : reason instanceof PageReviewBlockedError
            ? reason.message
            : "The Leaf result is not known. Verify whether the change saved before resolving it."
      )
    } finally {
      if (saved) invalidateBinder(queryClient, collectionId)
      setChangingLeaf(false)
    }
  }

  function saveLayout(values: BinderLayoutValues) {
    setLayoutError(null)
    updateGridMutation.mutate(
      {
        id: collectionId,
        data: { rows: values.rows, columns: values.columns },
      },
      {
        onSuccess: (response) => {
          if (authLostHandled(response)) return
          if (response.status !== 200) {
            setLayoutError(
              errorDetail(response, "Could not change this Layout.") ?? null
            )
            return
          }
          invalidateBinder(queryClient, collectionId)
          setEditingLayout(false)
        },
        onError: () => setLayoutError(NETWORK_ERROR),
      }
    )
  }

  function removeBinder() {
    removeBinderMutation.mutate(
      { id: collectionId },
      {
        onSuccess: (response) => {
          if (authLostHandled(response)) return
          if (response.status !== 204) {
            toast.error(
              errorDetail(response, "Could not remove this binder.") ?? ""
            )
            return
          }
          setDetached(true)
          refreshAfterRemoveBinder(queryClient, collectionId)
        },
        onError: () => toast.error(NETWORK_ERROR),
      }
    )
  }

  function startSlotMove(
    slot: BinderSlot,
    source: SlotRef,
    revision: string | undefined,
    writeGeneration: string | undefined
  ) {
    setSelectedSlot(null)
    startMove(slot, source, revision, writeGeneration)
  }

  const leafRecovery = changingLeaf ? (
    <p role="status">Updating Leaf…</p>
  ) : (
    (leafChange || leafViewStale) && (
      <div className="flex flex-col items-start gap-2">
        {leafChange && (
          <FieldError>
            Pending scans and Slot actions are blocked until the Leaf change
            recovers. Do not repeat the Leaf request.
          </FieldError>
        )}
        {(leafViewStale ||
          (leafChange?.outcome === "unknown" && !leafInspectionReady)) && (
          <FieldError>
            The displayed binder is stale. Refresh it before verifying the Leaf
            result.
          </FieldError>
        )}
        <Button
          disabled={refreshingLeaf}
          onClick={() => void refreshLeafView(leafChange?.operationId)}
        >
          Refresh saved binder
        </Button>
        {leafChange &&
          (leafChange.outcome === "unknown" ? (
            <>
              {!leafError && (
                <p>
                  The Leaf result is not known. Check the saved binder before
                  choosing an outcome.
                </p>
              )}
              <p>
                Fresh Page data does not prove that the original request has
                finished.
              </p>
              <Button
                disabled={refreshingLeaf || !leafInspectionReady}
                onClick={() => void recoverLeafChange("committed")}
              >
                I verified the Leaf change saved
              </Button>
              <Button
                disabled={refreshingLeaf || !leafInspectionReady}
                onClick={() => void recoverLeafChange("refused")}
              >
                I verified the Leaf change did not save
              </Button>
            </>
          ) : (
            <Button
              disabled={refreshingLeaf}
              onClick={() => void recoverLeafChange()}
            >
              Recover Leaf change
            </Button>
          ))}
      </div>
    )
  )

  if (!binderPage) {
    return (
      <div className="flex flex-col gap-3">
        {!reviewsBlocked && (
          <PendingReviewNotice
            collectionId={collectionId}
            onJump={setRequestedPage}
          />
        )}
        {leafRecovery}
        {leafError && <FieldError>{leafError}</FieldError>}
        {query.isError || loadError ? (
          <div className="flex flex-col items-start gap-2">
            <FieldError>{loadError ?? NETWORK_ERROR}</FieldError>
            <Button variant="outline" onClick={() => void query.refetch()}>
              Retry
            </Button>
          </div>
        ) : (
          <p className="text-sm">Loading this Page…</p>
        )}
      </div>
    )
  }

  if (scanning) {
    return (
      <PageScanScreen
        collectionId={collectionId}
        page={binderPage}
        revision={query.data?.revision}
        writeGeneration={query.data?.writeGeneration}
        resume={resuming}
        onClose={() => {
          setScanning(false)
          setResuming(undefined)
        }}
      />
    )
  }

  const { layout, cardTotal, unidentifiedCount, leaf, side } = binderPage
  const empty = cardTotal === 0
  const openSlot =
    selectedSlot?.page === binderPage.page ? selectedSlot : undefined
  const shownSlot =
    openSlot &&
    binderPage.slots?.find(
      (slot) => slot.row === openSlot.row && slot.column === openSlot.column
    )
  const highlightedHere =
    highlighted?.page === binderPage.page ? highlighted : undefined
  const movingHere =
    moving?.source.page === binderPage.page ? moving.source : undefined
  function closeSlot() {
    setSelectedSlot(null)
    openerRef.current?.focus()
  }
  const leafBusy =
    changingLeaf ||
    addingPage ||
    reviewsBlocked ||
    slotWritesPending ||
    addLeafMutation.isPending ||
    removeLeafMutation.isPending

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-1 text-sm">
        <p>
          Cards and Unidentified: {cardTotal} of {layout.capacity} slots
        </p>
        <p>Unidentified: {unidentifiedCount}</p>
        <p>
          {layout.rows} × {layout.columns} slots per Page · {layout.leafCount}{" "}
          Leaves
        </p>
      </div>

      <div className="flex flex-wrap items-center gap-2" inert={addingPage}>
        <Button
          variant="outline"
          aria-label="Previous page"
          disabled={requestedPage <= 1}
          onClick={() => stepPage(-1)}
        >
          Previous
        </Button>
        <p className="text-sm font-medium">
          Page {currentPage} of {totalPages}
        </p>
        <Button
          variant="outline"
          aria-label="Next page"
          disabled={requestedPage >= totalPages}
          onClick={() => stepPage(1)}
        >
          Next
        </Button>
        {/* The browser's own range check would replace the message below. */}
        <form
          noValidate
          onSubmit={handleJump}
          className="flex items-center gap-2"
        >
          <Input
            aria-label="Page number"
            aria-invalid={Boolean(jumpError)}
            aria-describedby={jumpError ? "binder-jump-error" : undefined}
            type="number"
            min={1}
            max={totalPages}
            step={1}
            inputMode="numeric"
            className="w-24"
            value={jumpText}
            onChange={(event) => setJumpText(event.target.value)}
          />
          <Button type="submit" variant="outline" aria-label="Go to page">
            Go
          </Button>
        </form>
        {jumpError && (
          <FieldError id="binder-jump-error">{jumpError}</FieldError>
        )}
        {!reviewsBlocked && (
          <>
            <PendingReviewNotice
              collectionId={collectionId}
              onJump={setRequestedPage}
            />
            <PendingReviewBanner
              key={reviewsVersion}
              collectionId={collectionId}
              page={binderPage.page}
              onResume={(review) => {
                setResuming(review)
                setScanning(true)
              }}
            />
            <ScanThisPageButton
              collectionId={collectionId}
              page={binderPage.page}
              onScan={(review) => {
                setResuming(review)
                setScanning(true)
              }}
            />
          </>
        )}
      </div>

      {leafRecovery}

      {insertion && (
        <div className="flex flex-col items-start gap-2">
          {!addingPage && (
            <FieldError>
              Pending scans are blocked until their Page positions recover. Do
              not add the Page again.
            </FieldError>
          )}
          <Button disabled={addingPage} onClick={() => void recoverInsertion()}>
            Recover pending scans
          </Button>
        </div>
      )}

      {!moving && moveError && <FieldError>{moveError}</FieldError>}
      {moving && (
        <BinderMoveBanner
          source={moving.source}
          label={moving.label}
          error={moveError}
          onCancel={cancelMove}
        />
      )}

      <section
        ref={pageRef}
        aria-label="Binder page"
        inert={addingPage || reviewsBlocked}
        className="flex flex-col gap-3"
        onTouchStart={handleTouchStart}
        onTouchEnd={handleTouchEnd}
      >
        <p className="text-sm">
          Leaf {leaf}, {side}
        </p>
        <BinderPageGrid
          page={binderPage}
          selected={openSlot ?? highlightedHere}
          picked={movingHere}
          onSelect={(slot, tile) => {
            const at: SlotRef = {
              page: binderPage.page,
              row: slot.row,
              column: slot.column,
            }
            if (moving) {
              moveTo(at, query.data?.revision, query.data?.writeGeneration)
              return
            }
            setHighlighted(null)
            openerRef.current = tile
            setSelectedSlot(at)
          }}
        />
        {openSlot && shownSlot && (
          <SlotPanel
            key={slotKey(openSlot)}
            collectionId={collectionId}
            at={openSlot}
            slot={shownSlot}
            revision={query.data?.revision}
            writeGeneration={query.data?.writeGeneration}
            onClose={closeSlot}
            onMove={(revision, writeGeneration) =>
              startSlotMove(shownSlot, openSlot, revision, writeGeneration)
            }
          />
        )}
      </section>

      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            disabled={leafBusy}
            onClick={() => void addPage("before")}
          >
            Add Page before
          </Button>
          <Button
            variant="outline"
            disabled={leafBusy}
            onClick={() => void addPage("after")}
          >
            Add Page after
          </Button>
          <Button
            variant="outline"
            disabled={leafBusy}
            onClick={() => addLeaf("before")}
          >
            Add Leaf before
          </Button>
          <Button
            variant="outline"
            disabled={leafBusy}
            onClick={() => addLeaf("after")}
          >
            Add Leaf after
          </Button>
          <Button variant="outline" disabled={leafBusy} onClick={removeLeaf}>
            Remove Leaf
          </Button>
        </div>
        {addingPage && (
          <p role="status" className="text-sm">
            {insertion ? "Updating pending scans…" : "Adding Page…"}
          </p>
        )}
        {leafError && <FieldError>{leafError}</FieldError>}
      </div>

      <div
        className="flex flex-col gap-3 border-t pt-4"
        inert={addingPage || reviewsBlocked}
      >
        {!empty && (
          <p className="text-sm">
            The Layout and its rows and columns can change only while every Slot
            is empty.
          </p>
        )}
        {empty && !editingLayout && (
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" onClick={() => setEditingLayout(true)}>
              Change layout
            </Button>
            {!confirmingRemove && (
              <Button
                variant="outline"
                onClick={() => setConfirmingRemove(true)}
              >
                Remove binder
              </Button>
            )}
            {confirmingRemove && (
              <>
                <Button
                  variant="destructive"
                  disabled={removeBinderMutation.isPending}
                  onClick={removeBinder}
                >
                  Confirm remove binder
                </Button>
                <Button
                  variant="outline"
                  onClick={() => setConfirmingRemove(false)}
                >
                  Keep binder
                </Button>
              </>
            )}
          </div>
        )}
        {empty && editingLayout && (
          <BinderLayoutForm
            initial={{ rows: layout.rows, columns: layout.columns }}
            withLeafCount={false}
            submitLabel="Save layout"
            pendingLabel="Saving..."
            isPending={updateGridMutation.isPending}
            errorMessage={layoutError}
            onCancel={() => setEditingLayout(false)}
            onSubmit={saveLayout}
          />
        )}
      </div>
    </div>
  )
}
