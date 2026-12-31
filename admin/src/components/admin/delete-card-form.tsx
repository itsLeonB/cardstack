import { useEffect, useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import { z } from "zod"
import { GetAdminCardQueryParams } from "@/generated/endpoints/admin/admin.zod"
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
import {
  SELECT_CLASS,
  flattenSets,
  useCardLookup,
} from "@/components/admin/form-shared"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { useDeleteAdminCard } from "@/generated/endpoints/admin/admin"
import { useListCatalogSeries } from "@/generated/endpoints/catalog/catalog"

/**
 * Deletes a Card entered by mistake (docs/adr/0019). The Card is looked up by
 * the set and collector number it was entered under, so one whose upload
 * failed and that no catalog list shows can still be found. Asking to delete
 * opens a confirmation that names the Card, and only confirming sends the
 * delete, by the Card's id. The API removes the row, the hosted image and the
 * embeddings, and refuses while a Collection still holds the Card, which this
 * shows as its reason.
 */
export function DeleteCardForm() {
  const seriesQuery = useListCatalogSeries()
  const remove = useDeleteAdminCard()

  const formElement = useRef<HTMLFormElement>(null)
  const form = useForm({
    defaultValues: { setId: "", cardId: "", localId: "" },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: () => ask(),
  })
  const { setId, cardId, localId } = useStore(
    form.store,
    (state) => state.values
  )
  const [confirming, setConfirming] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [deleted, setDeleted] = useState<string | null>(null)

  const browse =
    seriesQuery.data?.status === 200 ? seriesQuery.data.data.data : undefined
  const sets = flattenSets(browse)
  const setCode = sets.find((s) => s.id === setId)?.code ?? ""
  const number = localId.trim()
  const selectedId = cardId.trim()
  const lookup = useCardLookup(setId, number, selectedId)
  const card = lookup.card

  useEffect(() => {
    if (selectedId && card) {
      form.setFieldValue("setId", card.expansionSetId)
      form.setFieldValue("localId", card.localId)
    }
  }, [card, selectedId, form])

  function ask() {
    setError(null)
    setDeleted(null)
    if (lookup.state === "checking" || lookup.state === "failed") {
      setError(
        lookup.state === "checking"
          ? "Still looking for the card. Try again in a moment."
          : "Could not look the card up. Try again."
      )
      return
    }
    if (!card) {
      setError(`There is no card ${setCode} ${number}.`)
      return
    }
    setConfirming(true)
  }

  function handleConfirm() {
    if (!card) return
    remove.mutate(
      { id: card.id },
      {
        onSuccess: (response) => {
          setConfirming(false)
          if (response.status === 204) {
            setDeleted(`${setCode} ${number}`)
            form.reset(
              { ...form.state.values, cardId: "", localId: "" },
              { keepDefaultValues: true }
            )
            return
          }
          setError(response.data.detail ?? "Could not delete the card.")
        },
        onError: () => {
          setConfirming(false)
          setError("Could not reach the server. Please try again.")
        },
      }
    )
  }

  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: lookupFields } = GetAdminCardQueryParams
  const fields = {
    cardId: lookupFields.cardId.unwrap(),
    setId: selectedId
      ? z.string()
      : lookupFields.expansionSetId.unwrap().min(1, "Choose an expansion set."),
    localId: z
      .string()
      .trim()
      .pipe(
        selectedId
          ? z.string()
          : z
              .string()
              .min(1, "Collector number is required.")
              .pipe(lookupFields.localId.unwrap())
      ),
  }

  return (
    <form
      ref={formElement}
      onSubmit={async (event) => {
        event.preventDefault()
        setError(null)
        setDeleted(null)
        await form.validateAllFields("submit")
        await form.handleSubmit()
      }}
      noValidate
      aria-label="Delete card"
    >
      <FieldGroup>
        <form.Field
          name="cardId"
          validators={{ onDynamic: fields.cardId }}
          listeners={{
            onChange: ({ fieldApi }) => {
              if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
            },
          }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel htmlFor="delete-card-id">Card ID</FieldLabel>
              <Input
                className="dark:aria-invalid:border-destructive"
                id="delete-card-id"
                name={field.name}
                disabled={remove.isPending}
                onBlur={field.handleBlur}
                aria-invalid={!field.state.meta.isValid}
                value={field.state.value}
                onChange={(e) => field.handleChange(e.target.value)}
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                aria-describedby={`delete-card-id-help${field.state.meta.isValid ? "" : " delete-card-id-error"}`}
              />
              <FieldDescription id="delete-card-id-help">
                Optional. Use the Card ID to choose a specific print when
                numbers are shared. Clear it to use set and number.
              </FieldDescription>
              <FieldError
                id="delete-card-id-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        <form.Field
          name="setId"
          validators={{ onDynamic: fields.setId }}
          listeners={{
            onChange: ({ fieldApi }) => {
              if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
            },
          }}
        >
          {(field) => (
            <Field
              data-disabled={selectedId !== ""}
              data-invalid={!field.state.meta.isValid}
            >
              <FieldLabel htmlFor="delete-card-set">Expansion set</FieldLabel>
              <select
                id="delete-card-set"
                name={field.name}
                disabled={selectedId !== "" || remove.isPending}
                onBlur={field.handleBlur}
                aria-describedby={
                  field.state.meta.isValid ? undefined : "delete-card-set-error"
                }
                aria-invalid={!field.state.meta.isValid}
                className={`${SELECT_CLASS} aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20`}
                value={field.state.value}
                onChange={(e) => field.handleChange(e.target.value)}
              >
                <option value="">Choose a set</option>
                {sets.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.code} — {s.name}
                  </option>
                ))}
              </select>
              <FieldError
                id="delete-card-set-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        <form.Field
          name="localId"
          validators={{ onDynamic: fields.localId }}
          listeners={{
            onChange: ({ fieldApi }) => {
              if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
            },
          }}
        >
          {(field) => (
            <Field
              data-disabled={selectedId !== ""}
              data-invalid={!field.state.meta.isValid}
            >
              <FieldLabel htmlFor="delete-card-number">
                Collector number
              </FieldLabel>
              <Input
                className="dark:aria-invalid:border-destructive"
                id="delete-card-number"
                name={field.name}
                disabled={selectedId !== "" || remove.isPending}
                onBlur={field.handleBlur}
                aria-describedby={
                  field.state.meta.isValid
                    ? "delete-card-number-help"
                    : "delete-card-number-error delete-card-number-help"
                }
                aria-invalid={!field.state.meta.isValid}
                value={field.state.value}
                onChange={(e) => field.handleChange(e.target.value)}
              />
              <FieldDescription id="delete-card-number-help">
                {card ? `Found: ${card.name}. ` : ""}
                {lookup.state === "missing" ? "There is no card there. " : ""}
                Removes the card, its image and its embeddings for good.
              </FieldDescription>
              <FieldError
                id="delete-card-number-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        {error && <FieldError>{error}</FieldError>}
        {deleted && <p role="status">Deleted {deleted}.</p>}
        <Field>
          <Button
            type="submit"
            variant="destructive"
            disabled={remove.isPending}
          >
            Delete card
          </Button>
        </Field>
      </FieldGroup>
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Delete {setCode} {number} {card?.name}?
            </AlertDialogTitle>
            <AlertDialogDescription>
              This permanently deletes the card, its image and its embeddings.
              This cannot be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={remove.isPending}
              onClick={handleConfirm}
            >
              {remove.isPending ? "Deleting..." : "Delete"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </form>
  )
}
