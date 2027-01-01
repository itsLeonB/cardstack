import { useEffect, useId, useRef, useState } from "react"
import { useForm } from "@tanstack/react-form"
import { Field, FieldError } from "@/components/ui/field"
import {
  blurValidationLogic,
  focusFirstInvalidField,
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"
import { z } from "zod"
import { useQueryClient } from "@tanstack/react-query"
import { useBlocker } from "@tanstack/react-router"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { PageCorners } from "@/components/scan/page-corners"
import { PageReview } from "@/components/scan/page-review"
import { PhotoUseNotice } from "@/components/scan/photo-use-notice"
import { ScanCamera, ScanHeader, ScanLayer } from "@/components/scan/scan-layer"
import { ScanFilterBar, useScanFilter } from "@/components/scan/scan-filter-bar"
import {
  getBinderPage,
  resolveBinderPageConfirmation,
  useReplaceBinderPage,
} from "@/generated/endpoints/binder/binder"
import {
  ReplaceBinderPageBody,
  ReplaceBinderPageResponse,
  ResolveBinderPageConfirmationResponse,
} from "@/generated/endpoints/binder/binder.zod"
import type {
  BinderPage,
  BinderPageSlotBody,
  BinderSlotResult,
  CardSummary,
} from "@/generated/models"
import { invalidateBinder, refreshAfterSlotWrite } from "@/lib/binder"
import { authLostHandled } from "@/lib/http"
import { errorDetail, NETWORK_ERROR } from "@/lib/collections"
import {
  assertPageReviewReady,
  cleanupPageReview,
  discardPageReview,
  loadPageReview,
  loadPageReviewRevision,
  loadPageReviewWriteGeneration,
  preparePageReviewConfirmation,
  withPageReviewLock,
  PageReviewBlockedError,
  savePageReview,
  resolvePageReviewConfirmation,
  setPageReviewConfirmation,
} from "@/lib/page-review-store"
import type { PendingPageReview } from "@/lib/page-review-store"
import { newSubmissionId } from "@/lib/submission-id"
import { invalidatePendingReviews } from "@/lib/use-pending-reviews"
import { useCameraFrameSource } from "@/lib/frame-source"
import type { FrameSource } from "@/lib/frame-source"
import {
  cellPosition,
  cornersProblem,
  cutPage,
  frameLongSide,
} from "@/lib/page-cut"
import type { Corners, Grid } from "@/lib/page-cut"
import { useSession } from "@/lib/session"
import type { PageCell } from "@/lib/use-page-scan"
import {
  cellMark,
  changesSlot,
  slotTarget,
  useObjectUrl,
  usePageMatches,
} from "@/lib/use-page-scan"
import { feedbackChoice, sendScanFeedback } from "@/lib/scan-feedback"
import type { Choice, PendingFeedbackRow } from "@/lib/scan-feedback"

// Corners start as a centred rectangle, a little inside the photo's edges.
const CENTRED: Corners = [
  { x: 0.15, y: 0.1 },
  { x: 0.85, y: 0.1 },
  { x: 0.85, y: 0.9 },
  { x: 0.15, y: 0.9 },
]

interface ScanPageProps {
  /** The binder's Collection, which the Confirm writes to. */
  collectionId: string
  /** The Page being viewed: its number, Layout and Slots. */
  page: BinderPage
  /** A pending review to pick up where it was left, instead of starting at the photo. */
  resume?: PendingPageReview
  /** Revision attached to the rendered Page, not sampled when scanning starts. */
  revision?: string
  writeGeneration?: string
  onClose: () => void
}

/** Scans the viewed Page. Opens the camera only while it is on screen. */
export function PageScanScreen(props: ScanPageProps) {
  const source = useCameraFrameSource()
  const { user } = useSession()
  // The binder is only reached signed in, so a review always has an owner.
  if (!user) return null
  return <ScanPageFlow {...props} userId={user.id} source={source} />
}

// The Page photo is one upload shared by every Correction on the Page (ADR-0022).
const PAGE_PHOTO = "page"

// The choice a cell stands at, as slotTarget saves it: its mark, its Reprint or its Card. A cell with neither is Unidentified.
function cellChoice(cell: PageCell): Choice {
  const mark = cellMark(cell)
  if (mark) return { mark }
  if (cell.cardId === undefined) return { mark: "unidentified" }
  return { cardId: cell.cardId, reprintPosition: cell.reprintPosition }
}

/**
 * The feedback rows of a confirmed Page Review, built from the review as it
 * stood at Confirm. The API refuses a binder row without its grid and
 * corners, so a review saved before they were kept records nothing.
 */
function pageFeedbackRows(
  collectionId: string,
  page: number,
  grid: Grid,
  cells: PageCell[],
  cut: { photo?: Blob; corners?: Corners }
) {
  const rows: PendingFeedbackRow[] = []
  const photos = new Map<string, Blob>()
  if (!cut.corners) return { rows, photos }
  cells.forEach((cell, index) => {
    const pick = feedbackChoice(cell.detection, cellChoice(cell))
    if (!pick) return
    const { row, column } = cellPosition(index, grid.columns)
    const correction = pick.kind !== "confirmed"
    rows.push({
      source: "binder_page",
      collectionId,
      detection: cell.detection,
      page,
      slotRow: row,
      slotColumn: column,
      gridRows: grid.rows,
      gridColumns: grid.columns,
      corners: cut.corners,
      ...pick,
      photoId: correction && cut.photo ? PAGE_PHOTO : undefined,
    })
  })
  if (cut.photo && rows.some((row) => row.photoId))
    photos.set(PAGE_PHOTO, cut.photo)
  return { rows, photos }
}

/**
 * Photo, then corners, then the matched cells of the Page. The frame source
 * and the cut are passed in, so a test can fake the camera and the canvas.
 */
export function ScanPageFlow({
  collectionId,
  page,
  resume,
  revision,
  writeGeneration,
  userId,
  source,
  cut = cutPage,
  onClose,
}: ScanPageProps & {
  userId: string
  source: FrameSource
  cut?: typeof cutPage
}) {
  const grid: Grid = { rows: page.layout.rows, columns: page.layout.columns }
  const longSide = frameLongSide(grid)
  const [frame, setFrame] = useState<Blob>()
  const cornerFormElement = useRef<HTMLFormElement>(null)
  const cornersErrorId = useId()
  const cornerForm = useForm({
    defaultValues: { corners: CENTRED },
    validationLogic: blurValidationLogic,
    onSubmitInvalid: () => focusFirstInvalidField(cornerFormElement.current),
    onSubmit: async ({ value }) => cutAndMatch(value.corners),
  })
  // The photo and corners the cells were cut from. Only a successful cut sets them, so they always match the cells, even when a new photo is taken before cutting.
  const [cutFrom, setCutFrom] = useState<{ photo?: Blob; corners?: Corners }>({
    photo: resume?.photo,
    corners: resume?.corners,
  })
  const [reviewing, setReviewing] = useState(resume !== undefined)
  // Set once a save fails (no IndexedDB): the review is then kept in memory only.
  const [memoryOnly, setMemoryOnly] = useState(false)
  const durableReview = useRef(resume !== undefined)
  const [reviewId, setReviewId] = useState(() => {
    if (resume) return resume.reviewId
    return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
      byte.toString(16).padStart(2, "0")
    ).join("")
  })
  const confirmation = useRef(resume?.confirmation)
  const confirmationAttemptId = useRef(resume?.confirmationAttemptId)
  const [pageVersion] = useState(resume ? resume.pageVersion : page.version)
  const [rescanRequired, setRescanRequired] = useState(
    !!resume &&
      !resume.confirmation &&
      (!resume.pageVersion ||
        resume.pageVersion !== page.version ||
        resume.grid.rows !== grid.rows ||
        resume.grid.columns !== grid.columns)
  )
  const [confirmationState, setConfirmationState] = useState(
    resume?.confirmation
  )
  const autosave = useRef<Promise<unknown>>(Promise.resolve())
  const [unsaved, setUnsaved] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [resolving, setResolving] = useState(false)
  const [reviewRevision] = useState({
    revision: resume ? resume.revision : revision,
    writeGeneration: resume ? resume.writeGeneration : writeGeneration,
  })
  const [cutting, setCutting] = useState(false)
  // Set by a mark or a candidate pick, and cleared when the photo is cut again or saved.
  const [edited, setEdited] = useState(false)
  // The in-page leave the user asked for while the review holds edits, until they confirm it.
  const [leaving, setLeaving] = useState<(() => void) | null>(null)
  const [error, setError] = useState<string | null>(null)
  // Slots stored as Unidentified because the server did not know the Card.
  const [unknownCards, setUnknownCards] = useState<BinderSlotResult[]>()
  const scanFilter = useScanFilter()
  const matches = usePageMatches(resume?.cells, scanFilter.filter, confirm)
  const reviewFormElement = useRef<HTMLFormElement>(null)
  const reviewErrorId = useId()
  const frameUrl = useObjectUrl(frame)
  const queryClient = useQueryClient()
  const replace = useReplaceBinderPage()
  useEffect(() => {
    if (resume) return
    Promise.all([
      loadPageReviewRevision({ userId, collectionId }),
      loadPageReviewWriteGeneration(
        { userId, collectionId, page: page.page },
        reviewRevision.revision
      ),
    ]).then(
      ([current, generation]) => {
        if (
          current !== reviewRevision.revision ||
          generation !== reviewRevision.writeGeneration
        ) {
          setError(new PageReviewBlockedError().message)
          invalidateBinder(queryClient, collectionId)
        }
      },
      () => setMemoryOnly(true)
    )
  }, [userId, collectionId, resume, reviewRevision, queryClient])
  // A route change (browser Back, an in-app link) waits for the user only while a memory-only review holds edits.
  const blocker = useBlocker({
    shouldBlockFn: () => unsaved && edited,
    enableBeforeUnload: () => unsaved && edited,
    withResolver: true,
  })

  // Every change to the cells is saved, so the review survives leaving or a reload.
  useEffect(() => {
    if (
      confirmation.current ||
      rescanRequired ||
      memoryOnly ||
      !reviewRevision ||
      matches.cells.length === 0
    )
      return
    let current = true
    setUnsaved(true)
    if (resume && resume.page !== page.page) {
      setError(new PageReviewBlockedError().message)
      return
    }
    const pendingSave = savePageReview({
      userId,
      collectionId,
      page: page.page,
      revision: reviewRevision.revision,
      writeGeneration: reviewRevision.writeGeneration,
      reviewId,
      pageVersion,
      grid,
      cells: matches.cells,
      photo: cutFrom.photo,
      corners: cutFrom.corners,
    })
      .then(() => {
        durableReview.current = true
        if (current && !confirmation.current) setUnsaved(false)
        return invalidatePendingReviews(queryClient)
      })
      .catch((reason: Error) => {
        if (current) setUnsaved(true)
        if (reason instanceof PageReviewBlockedError) setError(reason.message)
        else setMemoryOnly(true)
      })
    autosave.current = Promise.allSettled([autosave.current, pendingSave])
    return () => {
      current = false
    }
  }, [matches.cells, reviewRevision])

  const targets = matches.cells.map(slotTarget)

  function slotAt(index: number) {
    const { row, column } = cellPosition(index, grid.columns)
    return page.slots?.find(
      (slot) => slot.row === row && slot.column === column
    )
  }
  const changed = targets.map(
    (target, index) => target !== null && changesSlot(target, slotAt(index))
  )

  async function takeFrame(take: () => Promise<Blob>) {
    setError(null)
    try {
      setFrame(await take())
    } catch {
      setError("Could not capture that photo. Try again, or choose a photo.")
    }
  }

  async function cutAndMatch(corners: Corners) {
    if (!frame || cornersProblem(corners)) return
    setError(null)
    setCutting(true)
    try {
      const cells = await cut(frame, corners, grid)
      setCutFrom({ photo: frame, corners })
      matches.start(cells, scanFilter.filter)
      setEdited(false)
      setReviewing(true)
    } catch {
      setError("Could not cut this photo. Move the corners and try again.")
    } finally {
      setCutting(false)
    }
  }

  // A memory-only review loses its edits on leave, so the leave waits for the user to confirm.
  function leave(action: () => void) {
    if (unsaved && edited) setLeaving(() => action)
    else action()
  }

  function markCell(index: number, mark: PageCell["mark"]) {
    setEdited(true)
    setUnsaved(true)
    matches.mark(index, mark)
  }

  function chooseCard(index: number, cardId: string) {
    setEdited(true)
    setUnsaved(true)
    matches.choose(index, cardId)
  }

  function reprintCell(index: number, card: CardSummary, position: number) {
    setEdited(true)
    setUnsaved(true)
    matches.reprint(index, card, position)
  }

  async function confirm(): Promise<void> {
    // A cell still queued or loading holds the Confirm, marked or not.
    if (
      !reviewRevision ||
      matches.pending ||
      confirmation.current ||
      rescanRequired
    )
      return
    const scope = { userId, collectionId }
    const memoryFallback = memoryOnly && !durableReview.current
    const attemptId = newSubmissionId()
    const key = {
      ...scope,
      page: page.page,
      revision: reviewRevision.revision,
      writeGeneration: reviewRevision.writeGeneration,
      reviewId,
      confirmationAttemptId: attemptId,
    }
    const snapshot = {
      ...key,
      pageVersion,
      grid,
      cells: matches.cells,
      photo: cutFrom.photo,
      corners: cutFrom.corners,
    }
    const slots = targets.filter(
      (target): target is BinderPageSlotBody => target !== null
    )
    let attempted = false
    let committed = false
    confirmation.current = "saving"
    confirmationAttemptId.current = attemptId
    setRescanRequired(false)
    setConfirmationState("saving")
    setConfirming(true)
    const submit = async () => {
      await assertPageReviewReady(
        scope,
        reviewRevision.revision,
        memoryFallback,
        { page: page.page, generation: reviewRevision.writeGeneration }
      )
      if ((resume && resume.page !== page.page) || !pageVersion)
        throw new PageReviewBlockedError()
      setError(null)
      await autosave.current
      if (!memoryFallback)
        await preparePageReviewConfirmation(snapshot, attemptId)
      attempted = true
      const response = await replace.mutateAsync({
        id: collectionId,
        page: page.page,
        data: ReplaceBinderPageBody.parse({
          slots,
          operationId: attemptId,
          expectedVersion: pageVersion,
        }),
      })
      if (response.status !== 200) {
        const refusal = z
          .union([
            z.object({ title: z.string(), detail: z.string().optional() }),
            z.object({ detail: z.string() }),
          ])
          .safeParse(response.data)
        if (
          response.status < 400 ||
          response.status >= 500 ||
          response.status === 409 ||
          !refusal.success
        ) {
          if (authLostHandled(response)) return
          throw new Error("The save result is unknown")
        }
        if (!memoryFallback) await setPageReviewConfirmation(key, undefined)
        confirmation.current = undefined
        setConfirmationState(undefined)
        if (!authLostHandled(response))
          setError(refusal.data.detail ?? "Could not save this Page.")
        return
      }
      const parsed = ReplaceBinderPageResponse.safeParse(response.data)
      if (!parsed.success) throw new Error("The save result is unknown")
      committed = true
      confirmation.current = "confirmed"
      setConfirmationState("confirmed")
      setUnsaved(false)
      setEdited(false)
      // Feedback never delays the binder save.
      const { rows, photos } = pageFeedbackRows(
        collectionId,
        page.page,
        grid,
        snapshot.cells,
        cutFrom
      )
      void sendScanFeedback(rows, photos)
      if (!memoryFallback) {
        await setPageReviewConfirmation(key, "confirmed")
        await cleanupPageReview(key)
      }
      void invalidatePendingReviews(queryClient)
      refreshAfterSlotWrite(queryClient, collectionId)
      setConfirmationState(undefined)
      const unknown = (parsed.data.data.slots ?? []).filter(
        (slot) => slot.reason === "unknown_card"
      )
      if (unknown.length > 0) setUnknownCards(unknown)
      else onClose()
    }
    try {
      if (!navigator.locks && memoryFallback) await submit()
      else await withPageReviewLock(scope, submit)
    } catch (reason) {
      if (!attempted) {
        confirmation.current = undefined
        setConfirmationState(undefined)
      }
      setError(
        committed
          ? "Page saved, but its local review still needs cleanup. Do not confirm it again."
          : reason instanceof PageReviewBlockedError
            ? reason.message
            : NETWORK_ERROR
      )
    } finally {
      setConfirming(false)
    }
  }

  async function resolveConfirmation(retire = false) {
    if (confirmation.current !== "saving" || resolving) return
    // Capture the generation before state changes or any awaited work.
    const attemptId = confirmationAttemptId.current
    if (!attemptId) return
    const scope = { userId, collectionId }
    const key = {
      ...scope,
      page: page.page,
      revision: reviewRevision.revision,
      writeGeneration: reviewRevision.writeGeneration,
      reviewId,
      confirmationAttemptId: attemptId,
    }
    const memoryFallback = memoryOnly && !durableReview.current
    let saved = false
    setResolving(true)
    setError(null)
    try {
      const resolve = async () => {
        if (resume && resume.page !== page.page)
          throw new PageReviewBlockedError()
        await assertPageReviewReady(
          scope,
          reviewRevision.revision,
          memoryFallback,
          { page: page.page, generation: reviewRevision.writeGeneration }
        )
        const stored = memoryFallback ? undefined : await loadPageReview(key)
        if (
          !memoryFallback &&
          (!stored ||
            stored.confirmation !== "saving" ||
            stored.revision !== key.revision ||
            stored.writeGeneration !== key.writeGeneration ||
            stored.reviewId !== key.reviewId ||
            stored.confirmationAttemptId !== attemptId)
        )
          throw new PageReviewBlockedError()
        const response = await resolveBinderPageConfirmation(
          collectionId,
          page.page,
          attemptId
        )
        if (authLostHandled(response)) return
        if (response.status !== 200)
          throw new Error(
            errorDetail(response, "Could not check the save result.") ??
              undefined
          )
        const parsed = ResolveBinderPageConfirmationResponse.safeParse(
          response.data
        )
        if (!parsed.success) throw new Error("Unknown save result")
        const { outcome, result } = parsed.data.data
        if (outcome === "not-saved" && !retire) {
          const fresh = await getBinderPage(collectionId, page.page)
          if (authLostHandled(fresh)) return
          if (fresh.status === 404) {
            setRescanRequired(true)
            setError(
              "This Page no longer exists. Discard this review and rescan."
            )
            return
          }
          if (fresh.status !== 200)
            throw new Error("Could not read the current Layout")
          const expected = stored?.grid ?? grid
          const expectedVersion = stored ? stored.pageVersion : pageVersion
          if (
            !expectedVersion ||
            fresh.data.data.version !== expectedVersion ||
            fresh.data.data.layout.rows !== expected.rows ||
            fresh.data.data.layout.columns !== expected.columns
          ) {
            setRescanRequired(true)
            setError(
              "The Layout changed, or this Page moved. Discard this review and rescan the Page."
            )
            return
          }
        }
        if (confirmationAttemptId.current !== attemptId)
          throw new PageReviewBlockedError()
        if (!memoryFallback) {
          const resolved = await resolvePageReviewConfirmation(
            key,
            outcome,
            retire
          )
          setReviewId(resolved.reviewId)
        }
        confirmation.current = outcome === "saved" ? "confirmed" : undefined
        setConfirmationState(confirmation.current)
        if (outcome === "saved") {
          saved = true
          setUnsaved(false)
          setEdited(false)
          if (!memoryFallback) await cleanupPageReview(key)
          refreshAfterSlotWrite(queryClient, collectionId)
          const unknown = (result?.slots ?? []).filter(
            (slot) => slot.reason === "unknown_card"
          )
          setConfirmationState(undefined)
          if (unknown.length > 0) setUnknownCards(unknown)
          else onClose()
        } else if (retire) {
          setUnsaved(false)
          setEdited(false)
          onClose()
        }
        void invalidatePendingReviews(queryClient)
      }
      if (!navigator.locks && memoryFallback) await resolve()
      else await withPageReviewLock(scope, resolve)
    } catch (reason) {
      setError(
        saved
          ? "Page saved, but its local review still needs cleanup. Do not confirm it again."
          : reason instanceof PageReviewBlockedError
            ? reason.message
            : "Could not check the save result. This review stays protected."
      )
    } finally {
      setResolving(false)
    }
  }

  async function discardForRescan() {
    if (!resume) return
    try {
      await discardPageReview(resume)
      void invalidatePendingReviews(queryClient)
      onClose()
    } catch {
      setError("Could not discard this review. Open it again from the binder.")
    }
  }

  async function retryCleanup() {
    if (confirmation.current !== "confirmed") return
    const key = {
      userId,
      collectionId,
      page: page.page,
      revision: reviewRevision.revision,
      writeGeneration: reviewRevision.writeGeneration,
      reviewId,
      confirmationAttemptId: confirmationAttemptId.current,
    }
    try {
      await withPageReviewLock({ userId, collectionId }, () =>
        cleanupPageReview(key)
      )
      void invalidatePendingReviews(queryClient)
      refreshAfterSlotWrite(queryClient, collectionId)
      onClose()
    } catch {
      setError(
        "Page saved, but its local review still needs cleanup. Do not confirm it again."
      )
    }
  }

  // Closing the dialog keeps the review; leaving takes the action or the route that asked.
  const dialogOpen = leaving !== null || blocker.status === "blocked"
  function dismissLeave() {
    setLeaving(null)
    if (blocker.status === "blocked") blocker.reset()
  }
  function confirmLeave() {
    leaving?.()
    setLeaving(null)
    if (blocker.status === "blocked") blocker.proceed()
  }

  return (
    <ScanLayer scroll>
      <div className="mx-auto flex w-full max-w-md flex-col gap-4 px-4 py-6">
        <ScanHeader
          title={`Scan Page ${page.page}`}
          back={
            <Button variant="outline" size="sm" onClick={() => leave(onClose)}>
              Back to binder
            </Button>
          }
        />
        {error && <FieldError>{error}</FieldError>}

        {confirmationState === "confirmed" ? (
          <div className="flex flex-col gap-3">
            <p role="status">
              This Page is saved. Retry only the local cleanup.
            </p>
            <Button onClick={() => void retryCleanup()}>Retry cleanup</Button>
          </div>
        ) : confirmationState === "saving" && !confirming ? (
          <div className="flex flex-col gap-3">
            <p role="status">
              The server may have saved this Page. Check its save result before
              editing it again. This review stays protected until then.
            </p>
            <a
              href={`/collections/${encodeURIComponent(collectionId)}`}
              target="_blank"
              rel="noopener noreferrer"
              className="text-foreground underline"
            >
              Inspect saved binder (new tab)
            </a>
            {confirmationAttemptId.current ? (
              <Button
                disabled={resolving}
                onClick={() => void resolveConfirmation()}
              >
                {resolving ? "Checking…" : "Check save result"}
              </Button>
            ) : (
              <p>This older review has no save receipt. Keep it protected.</p>
            )}
            {rescanRequired && (
              <Button
                variant="outline"
                disabled={resolving}
                onClick={() => void resolveConfirmation(true)}
              >
                Discard review and rescan
              </Button>
            )}
          </div>
        ) : unknownCards ? (
          <div className="flex flex-col gap-3">
            <p role="status" className="text-sm">
              Saved. The app did not recognise the Card in these Slots, so they
              are Unidentified:
            </p>
            {unknownCards.map((slot) => (
              <p key={`${slot.row},${slot.column}`} className="text-sm">
                Row {slot.row}, column {slot.column}
              </p>
            ))}
            <div>
              <Button onClick={onClose}>Done</Button>
            </div>
          </div>
        ) : rescanRequired ? (
          <div className="flex flex-col gap-3">
            <p role="status">
              The Page or Layout changed. Discard this review and rescan.
            </p>
            <Button onClick={() => void discardForRescan()}>
              Discard review and rescan
            </Button>
          </div>
        ) : reviewing ? (
          <form
            ref={reviewFormElement}
            className="flex flex-col gap-3"
            inert={confirming}
            noValidate
            onSubmit={async (event) => {
              event.preventDefault()
              await submitValidatedForm(matches.form)
              focusFirstInvalidField(reviewFormElement.current)
            }}
          >
            <p role="status" className="text-sm">
              {matches.pending ? "Matching the cells…" : "Check each cell."}
            </p>
            {memoryOnly && (
              <p role="status" className="text-sm">
                This review is not being saved, because this browser cannot
                store it. Leaving this screen discards it.
              </p>
            )}
            <PhotoUseNotice />
            <matches.form.Field
              name="cells"
              validators={{
                onDynamic: ({ value }) => {
                  if (matches.pending) return undefined
                  const slots = value.map(slotTarget)
                  return slots.length === grid.rows * grid.columns &&
                    ReplaceBinderPageBody.pick({ slots: true }).safeParse({
                      slots,
                    }).success
                    ? undefined
                    : {
                        message:
                          "Review every cell in this Page. Adjust the corners and cut the photo again.",
                      }
                },
              }}
              listeners={{ onChange: revalidateBlurredField }}
            >
              {(field) => (
                <Field data-invalid={!field.state.meta.isValid}>
                  <div
                    tabIndex={-1}
                    aria-label="Page cells"
                    role="group"
                    aria-invalid={!field.state.meta.isValid}
                    aria-describedby={
                      !field.state.meta.isValid ? reviewErrorId : undefined
                    }
                    onBlur={field.handleBlur}
                    className="rounded-md aria-invalid:border aria-invalid:border-destructive"
                  >
                    <PageReview
                      cells={field.state.value}
                      grid={grid}
                      facets={scanFilter.facets}
                      changed={changed}
                      onRetry={matches.retry}
                      onChoose={chooseCard}
                      onReprint={reprintCell}
                      onMark={markCell}
                    />
                  </div>
                  <FieldError
                    id={reviewErrorId}
                    errors={field.state.meta.errors}
                  />
                </Field>
              )}
            </matches.form.Field>
            <div className="flex flex-wrap gap-2">
              <Button
                disabled={matches.pending || replace.isPending}
                type="submit"
              >
                {replace.isPending ? "Saving…" : "Confirm"}
              </Button>
              <Button
                variant="outline"
                disabled={replace.isPending}
                type="button"
                onClick={() =>
                  leave(() => {
                    setReviewing(false)
                    setEdited(false)
                  })
                }
              >
                {frame ? "Adjust corners" : "Scan again"}
              </Button>
            </div>
          </form>
        ) : frame && frameUrl ? (
          <form
            ref={cornerFormElement}
            className="flex flex-col gap-3"
            noValidate
            onSubmit={(event) => {
              event.preventDefault()
              if (!cutting) void submitValidatedForm(cornerForm)
            }}
          >
            <p className="text-sm">
              Drag the four corners onto the outer corners of the pockets.
            </p>
            <cornerForm.Field
              name="corners"
              validators={{
                onDynamic: ({ value }) => {
                  const message = cornersProblem(value)
                  return message ? { message } : undefined
                },
              }}
              listeners={{ onChange: revalidateBlurredField }}
            >
              {(field) => (
                <Field data-invalid={!field.state.meta.isValid}>
                  <PageCorners
                    src={frameUrl}
                    corners={field.state.value}
                    onChange={field.handleChange}
                    onBlur={field.handleBlur}
                    invalid={!field.state.meta.isValid}
                    errorId={
                      !field.state.meta.isValid ? cornersErrorId : undefined
                    }
                  />
                  <FieldError
                    id={cornersErrorId}
                    errors={field.state.meta.errors}
                  />
                </Field>
              )}
            </cornerForm.Field>
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={cutting}>
                {cutting ? "Cutting…" : "Cut and match"}
              </Button>
              <Button
                variant="outline"
                disabled={cutting}
                type="button"
                onClick={() => setFrame(undefined)}
              >
                Retake photo
              </Button>
            </div>
          </form>
        ) : (
          <div className="flex flex-col gap-3">
            <ScanFilterBar
              filter={scanFilter.filter}
              facets={scanFilter.facets}
              collectionId={collectionId}
              onChange={scanFilter.setFilter}
            />
            <ScanCamera
              source={source}
              contain
              onCapture={() =>
                void takeFrame(() => source.captureFrame(longSide))
              }
              onFile={(file) =>
                void takeFrame(() => source.frameFromFile(file, longSide))
              }
            />
          </div>
        )}

        <AlertDialog
          open={dialogOpen}
          onOpenChange={(open) => {
            if (!open) dismissLeave()
          }}
        >
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Leave this review?</AlertDialogTitle>
              <AlertDialogDescription>
                Your edits to these cells are not saved, and leaving discards
                them.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Keep editing</AlertDialogCancel>
              <AlertDialogAction onClick={confirmLeave}>
                Leave
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
    </ScanLayer>
  )
}
