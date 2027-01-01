import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { useForm } from "@tanstack/react-form"
import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import {
  SearchCatalogCardsQueryParams,
  searchCatalogCardsQueryNameMax,
} from "@/generated/endpoints/catalog/catalog.zod"
import {
  blurValidationLogic,
  focusFirstInvalidField,
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"
import { useQueryClient } from "@tanstack/react-query"
import {
  useClearBinderSlot,
  useMarkBinderSlotUnidentified,
  usePlaceBinderCard,
} from "@/generated/endpoints/binder/binder"
import type { BinderSlot } from "@/generated/models"
import { InfiniteCardResults } from "@/components/catalog/infinite-card-results"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { refreshAfterSlotWrite } from "@/lib/binder"
import type { SlotRef } from "@/lib/binder"
import { authLostHandled } from "@/lib/http"
import { errorDetail, NETWORK_ERROR } from "@/lib/collections"
import { useSession } from "@/lib/session"
import {
  assertPageReviewReady,
  PageReviewBlockedError,
  withPageReviewLock,
} from "@/lib/page-review-store"
import {
  useInfiniteCardResultsProps,
  useInfiniteCatalogCards,
} from "@/lib/infinite-catalog-cards"

// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: searchFields } = SearchCatalogCardsQueryParams

type SlotAction = "place" | "replace" | "move" | "clear" | "markUnidentified"

// Menu order. A Slot holding a Card or Unidentified can be moved; an empty
// Slot has nothing to move.
function slotActions(state: BinderSlot["state"]): SlotAction[] {
  switch (state) {
    case "card":
      return ["replace", "move", "clear", "markUnidentified"]
    case "unidentified":
      return ["place", "move", "clear"]
    default:
      return ["place"]
  }
}

const ACTION_LABELS = {
  place: "Place a Card",
  replace: "Replace card",
  move: "Move",
  clear: "Clear",
  markUnidentified: "Mark Unidentified",
} satisfies Record<SlotAction, string>

type Written = NonNullable<Parameters<typeof errorDetail>[0]>

/**
 * The actions for one tapped Slot. Mount with a key per Slot so a new tap
 * starts with no search open and no error shown.
 */
export function SlotPanel({
  collectionId,
  at,
  slot,
  revision,
  writeGeneration,
  onClose,
  onMove,
}: {
  collectionId: string
  /** Where the Slot sits, which the write addresses. */
  at: SlotRef
  slot: BinderSlot
  revision?: string
  writeGeneration?: string
  /** Closes the panel, after a write succeeds or from the Close button. */
  onClose: () => void
  /** Picks this Slot as the source of a move; the binder view takes over from there. */
  onMove: (
    revision: string | undefined,
    writeGeneration: string | undefined
  ) => void
}) {
  const queryClient = useQueryClient()
  const { user } = useSession()
  const [searching, setSearching] = useState(false)
  const [selectedRevision] = useState(revision)
  const [selectedWriteGeneration] = useState(writeGeneration)
  const [error, setError] = useState<string | null>(null)
  const placeMutation = usePlaceBinderCard()
  const clearMutation = useClearBinderSlot()
  const markMutation = useMarkBinderSlotUnidentified()

  const target = { id: collectionId, ...at }

  // Focus moves into the panel when a Slot is tapped. On a small screen the
  // panel sits below the Page, so it also scrolls into view.
  const panelRef = useRef<HTMLElement>(null)
  useEffect(() => {
    panelRef.current?.focus({ preventScroll: true })
    panelRef.current?.scrollIntoView({ block: "nearest" })
  }, [])
  const busy =
    placeMutation.isPending || clearMutation.isPending || markMutation.isPending

  // A refused write stays inline so the Slot can be tried again; an accepted
  // one refreshes every query it changed.
  function writeSlot(write: () => Promise<Written>, fallback: string) {
    const save = async () => {
      if (user) {
        try {
          await assertPageReviewReady(
            { userId: user.id, collectionId },
            selectedRevision,
            false,
            { page: at.page, generation: selectedWriteGeneration }
          )
        } catch (reason) {
          refreshAfterSlotWrite(queryClient, collectionId)
          onClose()
          throw reason
        }
      }
      return write()
    }
    void (
      navigator.locks && user
        ? withPageReviewLock({ userId: user.id, collectionId }, save)
        : save()
    )
      .then((response) => {
        if (authLostHandled(response)) return
        if (response.status !== 200) {
          setError(errorDetail(response, fallback) ?? null)
          return
        }
        refreshAfterSlotWrite(queryClient, collectionId)
        onClose()
      })
      .catch((reason: Error) => {
        if (reason instanceof PageReviewBlockedError)
          toast.error(reason.message)
        else setError(NETWORK_ERROR)
      })
  }

  function placeCard(cardId: string) {
    setError(null)
    writeSlot(
      () => placeMutation.mutateAsync({ ...target, data: { cardId } }),
      "Could not place this Card."
    )
  }

  function runAction(action: SlotAction) {
    setError(null)
    if (action === "place" || action === "replace") {
      setSearching(true)
    } else if (action === "move") {
      onMove(selectedRevision, selectedWriteGeneration)
    } else if (action === "clear") {
      writeSlot(
        () => clearMutation.mutateAsync(target),
        "Could not clear this Slot."
      )
    } else {
      writeSlot(
        () => markMutation.mutateAsync(target),
        "Could not mark this Slot Unidentified."
      )
    }
  }

  const stateLabel =
    slot.state === "card" && slot.card
      ? slot.card.name
      : slot.state === "unidentified"
        ? "Unidentified"
        : "empty"

  return (
    <section
      ref={panelRef}
      tabIndex={-1}
      aria-label="Slot actions"
      className="flex flex-col gap-3 rounded-md border p-3"
    >
      <h3 className="text-sm font-medium">
        Page {at.page}, row {at.row}, column {at.column}: {stateLabel}
      </h3>

      {!searching && (
        <div className="flex flex-wrap gap-2">
          {slotActions(slot.state).map((action) => (
            <Button
              key={action}
              variant="outline"
              disabled={busy}
              onClick={() => runAction(action)}
            >
              {ACTION_LABELS[action]}
            </Button>
          ))}
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
        </div>
      )}

      {searching && (
        <CardPicker
          disabled={busy}
          onPick={placeCard}
          onCancel={() => setSearching(false)}
        />
      )}

      {error && <FieldError>{error}</FieldError>}
    </section>
  )
}

/** The catalog name search, with a Place button on each Card it finds. */
function CardPicker({
  disabled,
  onPick,
  onCancel,
}: {
  disabled: boolean
  onPick: (cardId: string) => void
  onCancel: () => void
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const formElement = useRef<HTMLFormElement>(null)
  // Opening the search puts the cursor in its name field.
  useEffect(() => {
    inputRef.current?.focus()
  }, [])
  // Results load only once a name is submitted, so an empty search never lists the catalog.
  const [name, setName] = useState<string | null>(null)
  const form = useForm({
    defaultValues: { name: "" },
    validationLogic: blurValidationLogic,
    onSubmitInvalid: () => focusFirstInvalidField(formElement.current),
    onSubmit: ({ value }) => setName(value.name.trim() || null),
  })

  return (
    <div className="flex flex-col gap-3">
      <form
        ref={formElement}
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          void submitValidatedForm(form)
        }}
        className="flex flex-wrap items-end gap-2"
      >
        <form.Field
          name="name"
          validators={{
            onDynamic: ({ value }) =>
              searchFields.name.safeParse(value.trim()).success
                ? undefined
                : {
                    message:
                      "Use at most " +
                      searchCatalogCardsQueryNameMax +
                      " characters for the Card name.",
                  },
          }}
          listeners={{ onChange: revalidateBlurredField }}
        >
          {(field) => (
            <Field
              className="max-w-xs"
              data-invalid={!field.state.meta.isValid}
            >
              <FieldLabel htmlFor="binder-card-name" className="sr-only">
                Card name
              </FieldLabel>
              <Input
                ref={inputRef}
                id="binder-card-name"
                name={field.name}
                type="search"
                placeholder="e.g. Pikachu"
                value={field.state.value}
                onChange={(event) => field.handleChange(event.target.value)}
                onBlur={field.handleBlur}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  !field.state.meta.isValid
                    ? "binder-card-name-error"
                    : undefined
                }
              />
              <FieldError
                id="binder-card-name-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        <Button type="submit" variant="outline">
          Search cards
        </Button>
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </form>
      {name && <CardResults name={name} disabled={disabled} onPick={onPick} />}
    </div>
  )
}

function CardResults({
  name,
  disabled,
  onPick,
}: {
  name: string
  disabled: boolean
  onPick: (cardId: string) => void
}) {
  const query = useInfiniteCatalogCards({ name })
  const results = useInfiniteCardResultsProps(query)
  return (
    <InfiniteCardResults
      {...results}
      emptyMessage="No cards match this name."
      renderControl={(card) => (
        <Button
          size="sm"
          disabled={disabled}
          aria-label={`Place ${card.name}`}
          onClick={() => onPick(card.id)}
        >
          Place
        </Button>
      )}
    />
  )
}
