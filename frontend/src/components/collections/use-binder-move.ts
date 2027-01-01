import { useRef, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { useMoveBinderSlot } from "@/generated/endpoints/binder/binder"
import type { BinderSlot } from "@/generated/models"
import { refreshAfterMove, slotKey } from "@/lib/binder"
import type { SlotRef } from "@/lib/binder"
import { authLostHandled } from "@/lib/http"
import { errorDetail, NETWORK_ERROR } from "@/lib/collections"
import { useSession } from "@/lib/session"
import {
  assertPageReviewReady,
  PageReviewBlockedError,
  withPageReviewLock,
} from "@/lib/page-review-store"

/**
 * The move of a binder view: pick a Slot as the source, then tap a target.
 * Tapping the source again cancels; any other Slot takes the card, or swaps
 * with the card it holds. Taps wait while a move is in flight.
 */
export function useBinderMove(collectionId: string) {
  const queryClient = useQueryClient()
  const { user } = useSession()
  const moveMutation = useMoveBinderSlot()
  // The Slot picked as a move's source, with what it holds for the banner. It
  // stays picked while the user turns to another Page.
  const [moving, setMoving] = useState<{
    source: SlotRef
    revision?: string
    writeGeneration?: string
    label: string
  } | null>(null)
  const [moveError, setMoveError] = useState<string | null>(null)
  // A ref, not moveMutation.isPending: the pending state reaches render a tick
  // after the tap, too late for a second tap in the same frame.
  const moveInFlight = useRef(false)

  function startMove(
    slot: BinderSlot,
    source: SlotRef,
    revision: string | undefined,
    writeGeneration: string | undefined
  ) {
    setMoveError(null)
    setMoving({
      source,
      revision,
      writeGeneration,
      label:
        slot.state === "card" && slot.card ? slot.card.name : "Unidentified",
    })
  }

  function cancelMove() {
    setMoving(null)
  }

  function moveTo(
    target: SlotRef,
    targetRevision: string | undefined,
    targetWriteGeneration: string | undefined
  ) {
    if (!moving || moveInFlight.current) return
    if (slotKey(target) === slotKey(moving.source)) {
      setMoving(null)
      return
    }
    moveInFlight.current = true
    setMoveError(null)
    const save = () =>
      moveMutation.mutateAsync(
        { id: collectionId, data: { from: moving.source, to: target } },
        {
          onSuccess: (response) => {
            if (authLostHandled(response)) return
            if (response.status !== 200) {
              setMoveError(
                errorDetail(response, "Could not move this card.") ?? null
              )
              return
            }
            refreshAfterMove(queryClient, collectionId)
            setMoving(null)
          },
          onError: () => setMoveError(NETWORK_ERROR),
        }
      )
    const write = async () => {
      if (user) {
        try {
          if (moving.revision !== targetRevision)
            throw new PageReviewBlockedError()
          await assertPageReviewReady(
            { userId: user.id, collectionId },
            moving.revision,
            false,
            { page: moving.source.page, generation: moving.writeGeneration }
          )
          await assertPageReviewReady(
            { userId: user.id, collectionId },
            targetRevision,
            false,
            { page: target.page, generation: targetWriteGeneration }
          )
        } catch (reason) {
          setMoving(null)
          refreshAfterMove(queryClient, collectionId)
          throw reason
        }
      }
      return save()
    }
    void (
      navigator.locks && user
        ? withPageReviewLock({ userId: user.id, collectionId }, write)
        : write()
    )
      .catch((reason: Error) =>
        setMoveError(
          reason instanceof PageReviewBlockedError
            ? reason.message
            : NETWORK_ERROR
        )
      )
      .finally(() => {
        moveInFlight.current = false
      })
  }

  return { moving, moveError, startMove, cancelMove, moveTo }
}
