import { useId, useRef, useState } from "react"
import { useForm, useStore } from "@tanstack/react-form"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  SetWishlistItemBody,
  setWishlistItemBodyQuantityMax as MAX_WANTED,
} from "@/generated/endpoints/wishlist/wishlist.zod"
import {
  blurValidationLogic,
  focusFirstInvalidField,
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"
import { useQueryClient } from "@tanstack/react-query"
import { RiAddLine, RiSubtractLine } from "@remixicon/react"
import { SignInLink } from "@/components/auth/sign-in-link"
import { Button } from "@/components/ui/button"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { Skeleton } from "@/components/ui/skeleton"
import { useSetWishlistItem } from "@/generated/endpoints/wishlist/wishlist"
import type { CardSummary } from "@/generated/models"
import { NETWORK_ERROR } from "@/lib/collections"
import { useSession } from "@/lib/session"
import { invalidateWishlist, useWishlistWanted } from "@/lib/wishlist"

/**
 * Wanted quantity stepper and the action that saves it. The API replaces the
 * wanted quantity of a Card already on the Wishlist, so this never adds a
 * second item, and it shows the quantity already wanted.
 */
export function AddToWishlist({
  cardId,
  cardName,
  wanted,
  wantedUpdatedAt,
  onAnnounce,
}: {
  cardId: string
  cardName: string
  /** The quantity the Wishlist already wants, absent when it has no such Card. */
  wanted?: number
  /** Freshness marker for the lookup that supplied `wanted`; changes on a successful refresh. */
  wantedUpdatedAt?: number
  onAnnounce: (message: string) => void
}) {
  const queryClient = useQueryClient()
  const save = useSetWishlistItem()
  const wantedUpdatedAtRef = useRef(wantedUpdatedAt)
  wantedUpdatedAtRef.current = wantedUpdatedAt
  const [savedWanted, setSavedWanted] = useState<{
    original: number | undefined
    quantity: number
    updatedAt: number | undefined
  } | null>(null)
  if (
    savedWanted &&
    (savedWanted.original !== wanted ||
      savedWanted.updatedAt !== wantedUpdatedAt)
  ) {
    setSavedWanted(null)
  }
  const currentWanted =
    savedWanted &&
    savedWanted.original === wanted &&
    savedWanted.updatedAt === wantedUpdatedAt
      ? savedWanted.quantity
      : wanted
  const id = useId()
  const formElement = useRef<HTMLFormElement>(null)
  const form = useForm({
    defaultValues: { quantity: String(currentWanted ?? 1) },
    validationLogic: blurValidationLogic,
    onSubmitInvalid: () => focusFirstInvalidField(formElement.current),
    onSubmit: ({ value }) => saveItem(Number(value.quantity)),
  })
  const quantity = Number(
    useStore(form.store, (state) => state.values.quantity)
  )
  const [error, setError] = useState("")
  const [open, setOpen] = useState(false)

  function changeOpen(nextOpen: boolean) {
    setOpen(nextOpen)
    if (nextOpen) {
      form.reset({ quantity: String(currentWanted ?? 1) })
      setError("")
    }
  }

  function saveItem(wantedQuantity: number) {
    if (save.isPending) return
    const data = SetWishlistItemBody.parse({ quantity: wantedQuantity })
    setError("")
    save.mutate(
      { cardId, data },
      {
        onSuccess: (response) => {
          if (response.status !== 204) {
            setError(
              response.data.detail ??
                "Could not add this Card to your Wishlist."
            )
            return
          }
          onAnnounce(`Want ${wantedQuantity} of ${cardName}.`)
          setSavedWanted({
            original: wanted,
            quantity: wantedQuantity,
            updatedAt: wantedUpdatedAtRef.current,
          })
          invalidateWishlist(queryClient)
          setOpen(false)
        },
        onError: () => setError(NETWORK_ERROR),
      }
    )
  }

  return (
    <Popover open={open} onOpenChange={changeOpen}>
      <PopoverTrigger
        render={
          <Button variant="outline" size="sm" className="min-h-11 gap-2" />
        }
        aria-label={`Edit Wishlist quantity for ${cardName}${currentWanted === undefined ? "" : `, wanted ${currentWanted}`}`}
      >
        Wishlist
        {currentWanted !== undefined && (
          <span className="font-medium">Wanted ×{currentWanted}</span>
        )}
      </PopoverTrigger>
      <PopoverContent
        aria-label={`Wishlist for ${cardName}`}
        className="motion-reduce:duration-0 motion-reduce:data-open:animate-none motion-reduce:data-closed:animate-none"
      >
        <form
          ref={formElement}
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            if (!save.isPending) void submitValidatedForm(form)
          }}
        >
          <FieldGroup className="gap-3">
            <h2 className="font-heading font-medium">
              Wishlist for {cardName}
            </h2>
            <form.Field
              name="quantity"
              validators={{
                onDynamic: ({ value }) =>
                  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
                  SetWishlistItemBody.shape.quantity.safeParse(Number(value))
                    .success
                    ? undefined
                    : {
                        message:
                          "Enter a whole quantity from 1 to " +
                          MAX_WANTED.toLocaleString("en-US") +
                          ".",
                      },
              }}
              listeners={{ onChange: revalidateBlurredField }}
            >
              {(field) => (
                <Field data-invalid={!field.state.meta.isValid}>
                  <FieldLabel htmlFor={id}>Wanted quantity</FieldLabel>
                  <p className="text-sm">Wanted quantity: {quantity}</p>
                  <Input
                    id={id}
                    name={field.name}
                    type="number"
                    min={1}
                    max={MAX_WANTED}
                    step={1}
                    inputMode="numeric"
                    value={field.state.value}
                    disabled={save.isPending}
                    aria-invalid={!field.state.meta.isValid}
                    aria-describedby={
                      !field.state.meta.isValid ? id + "-error" : undefined
                    }
                    onChange={(event) => field.handleChange(event.target.value)}
                    onBlur={field.handleBlur}
                  />
                  <FieldError
                    id={id + "-error"}
                    errors={field.state.meta.errors}
                  />
                </Field>
              )}
            </form.Field>
            <div className="flex items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="icon"
                className="size-11"
                aria-label={`Decrease wanted quantity of ${cardName}`}
                disabled={quantity <= 1 || save.isPending}
                onClick={() =>
                  form.setFieldValue("quantity", String(quantity - 1))
                }
              >
                <RiSubtractLine aria-hidden="true" />
              </Button>
              <Button
                type="button"
                variant="outline"
                size="icon"
                className="size-11"
                aria-label={`Increase wanted quantity of ${cardName}`}
                disabled={quantity >= MAX_WANTED || save.isPending}
                onClick={() =>
                  form.setFieldValue("quantity", String(quantity + 1))
                }
              >
                <RiAddLine aria-hidden="true" />
              </Button>
            </div>
            {error && <FieldError>{error}</FieldError>}
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                className="min-h-11"
                disabled={save.isPending}
                onClick={() => changeOpen(false)}
              >
                Cancel
              </Button>
              <Button
                type="submit"
                className="min-h-11"
                disabled={save.isPending}
              >
                {save.isPending ? "Saving…" : "Save"}
              </Button>
            </div>
          </FieldGroup>
        </form>
      </PopoverContent>
    </Popover>
  )
}

/**
 * The Wishlist action for the one Card a catalog page shows, with its wanted
 * quantity looked up first so an add never replaces one blindly. A Guest gets
 * the sign-in prompt instead.
 */
export function CardWishlistAction({
  card,
  loginRedirect,
}: {
  card: CardSummary
  /** Path (with search) the sign-in prompt returns to. */
  loginRedirect?: string
}) {
  const { isAuthenticated, isLoading } = useSession()
  const lookup = useWishlistWanted([card.id], isAuthenticated)
  const [announcement, setAnnouncement] = useState("")

  let body
  if (
    isLoading ||
    (isAuthenticated && !lookup.failed && !lookup.loaded[card.id])
  ) {
    body = (
      <Skeleton className="h-10 w-full" aria-label="Loading your Wishlist" />
    )
  } else if (!isAuthenticated) {
    body = (
      <p className="text-sm text-muted-foreground">
        <SignInLink redirect={loginRedirect}>Sign in</SignInLink> to add this
        Card to your Wishlist.
      </p>
    )
  } else if (lookup.failed) {
    body = (
      <p role="alert" className="text-sm text-destructive">
        Could not load your Wishlist. Please try again.
      </p>
    )
  } else {
    body = (
      <AddToWishlist
        cardId={card.id}
        cardName={card.name}
        wanted={lookup.wanted[card.id]}
        wantedUpdatedAt={lookup.updatedAt[card.id]}
        onAnnounce={setAnnouncement}
      />
    )
  }

  return (
    <section aria-label="Wishlist" className="flex flex-col gap-3">
      {body}
      {/* Always mounted: a live region that appears together with its text is often not announced. */}
      <p role="status" className="text-sm empty:sr-only">
        {announcement}
      </p>
    </section>
  )
}
