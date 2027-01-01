import { Fragment, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { FieldError } from "@/components/ui/field"
import { Button } from "@/components/ui/button"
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
import { resolveBinderPageConfirmation } from "@/generated/endpoints/binder/binder"
import { ResolveBinderPageConfirmationResponse } from "@/generated/endpoints/binder/binder.zod"
import {
  loadPageReview,
  cleanupPageReview,
  PageReviewBlockedError,
  resolvePageReviewConfirmation,
  withPageReviewLock,
} from "@/lib/page-review-store"
import type { PendingPageReview } from "@/lib/page-review-store"
import { authLostHandled } from "@/lib/http"
import { refreshAfterSlotWrite } from "@/lib/binder"
import {
  invalidatePendingReviews,
  usePendingReviews,
} from "@/lib/use-pending-reviews"

/**
 * The Pages of this binder that have a pending Page Review, shown under the
 * jump form on every Page. Each number jumps to its Page, where the banner
 * offers Resume and Discard.
 */
export function PendingReviewNotice({
  collectionId,
  onJump,
}: {
  collectionId: string
  onJump: (page: number) => void
}) {
  const { data: reviews = [] } = usePendingReviews(collectionId)
  const queryClient = useQueryClient()
  const [retiring, setRetiring] = useState<PendingPageReview>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [saved, setSaved] = useState(false)

  async function retire(review: PendingPageReview) {
    const attemptId = review.confirmationAttemptId
    if (busy) return
    setBusy(true)
    setRetiring(undefined)
    setError(undefined)
    setSaved(false)
    try {
      const expired = await withPageReviewLock(review, async () => {
        const stored = await loadPageReview(review)
        if (
          !stored ||
          !stored.confirmation ||
          stored.confirmation !== review.confirmation ||
          stored.revision !== review.revision ||
          stored.writeGeneration !== review.writeGeneration ||
          stored.reviewId !== review.reviewId ||
          stored.confirmationAttemptId !== review.confirmationAttemptId
        )
          throw new PageReviewBlockedError()
        if (stored.confirmation === "confirmed") {
          await cleanupPageReview(review)
          refreshAfterSlotWrite(queryClient, collectionId)
          return
        }
        if (!attemptId) throw new PageReviewBlockedError()
        const response = await resolveBinderPageConfirmation(
          collectionId,
          review.page,
          attemptId
        )
        if (authLostHandled(response)) return true
        if (response.status !== 200)
          throw new Error("Could not check the save result")
        const parsed = ResolveBinderPageConfirmationResponse.safeParse(
          response.data
        )
        if (!parsed.success) throw new Error("Unknown save result")
        const { outcome } = parsed.data.data
        await resolvePageReviewConfirmation(review, outcome, true)
        setSaved(outcome === "saved")
      })
      if (!expired) void invalidatePendingReviews(queryClient)
    } catch (reason) {
      setError(
        reason instanceof PageReviewBlockedError
          ? reason.message
          : review.confirmation === "confirmed"
            ? "Could not clean up the saved review. Try again."
            : "Could not check the save result. This review stays protected."
      )
    } finally {
      setBusy(false)
    }
  }

  if (reviews.length === 0) return null

  return (
    <div role="group" aria-label="Pending scans" className="text-sm">
      <span>{reviews.length === 1 ? "Page" : "Pages"}</span>{" "}
      {reviews.map((review, index) => (
        <Fragment key={review.page}>
          {index > 0 && ", "}
          <button
            type="button"
            aria-label={`Go to Page ${review.page}`}
            className="font-medium text-foreground underline"
            onClick={() => onJump(review.page)}
          >
            {review.page}
          </button>
          {(review.confirmation === "confirmed" ||
            (review.confirmation === "saving" &&
              review.confirmationAttemptId)) && (
            <Button
              variant="outline"
              size="sm"
              className="ml-2"
              disabled={busy}
              onClick={() => {
                if (review.confirmation === "confirmed") void retire(review)
                else setRetiring(review)
              }}
            >
              {review.confirmation === "confirmed"
                ? `Clean up Page ${review.page} review`
                : `Retire Page ${review.page} review`}
            </Button>
          )}
        </Fragment>
      ))}{" "}
      {reviews.length === 1 ? "has" : "have"} a pending scan
      {saved && (
        <p role="status">
          This Page was saved. Clean up its local review below.
        </p>
      )}
      {error && <FieldError>{error}</FieldError>}
      <AlertDialog
        open={retiring !== undefined}
        onOpenChange={(open) => {
          if (!open) setRetiring(undefined)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Retire Page {retiring?.page} review?
            </AlertDialogTitle>
            <AlertDialogDescription>
              The app checks this save attempt first. If it was not saved, it
              deletes only this review's photos and matches. The Page keeps its
              Cards.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (retiring) void retire(retiring)
              }}
            >
              Check result and retire
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
