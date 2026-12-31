import { useRef } from "react"
import { revalidateLogic, useForm } from "@tanstack/react-form"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import type { CollectionBody } from "@/generated/models"

import {
  CreateCollectionBody,
  createCollectionBodyMaxCardCountMax,
} from "@/generated/endpoints/collections/collections.zod"
import {
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"

// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: fields } = CreateCollectionBody

export interface CollectionFormValues {
  title: string
  description: string
  maxCardCount: string
}

export const emptyCollectionFormValues: CollectionFormValues = {
  title: "",
  description: "",
  maxCardCount: "",
}

interface CollectionFormProps {
  initialValues?: CollectionFormValues
  submitLabel: string
  pendingLabel: string
  isPending: boolean
  errorMessage?: string | null
  /** A binder's capacity is its Slot count, so it has no card-count limit. */
  showMaxCardCount?: boolean
  onSubmit: (body: CollectionBody) => void
}

export function CollectionForm({
  initialValues,
  submitLabel,
  pendingLabel,
  isPending,
  errorMessage,
  showMaxCardCount = true,
  onSubmit,
}: CollectionFormProps) {
  const formElement = useRef<HTMLFormElement>(null)
  const form = useForm({
    defaultValues: initialValues ?? emptyCollectionFormValues,
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () => {
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus()
    },
    onSubmit: ({ value }) => {
      if (isPending) return
      onSubmit(
        CreateCollectionBody.parse({
          title: value.title.trim(),
          description: value.description.trim() || undefined,
          // 0 clears an existing limit; a binder's capacity comes from its Slots.
          maxCardCount: showMaxCardCount
            ? Number(value.maxCardCount.trim())
            : 0,
        })
      )
    },
  })

  return (
    <form
      ref={formElement}
      noValidate
      onSubmit={(event) => {
        event.preventDefault()
        if (!isPending) void submitValidatedForm(form)
      }}
    >
      <FieldGroup>
        <form.Field
          name="title"
          validators={{
            onDynamic: ({ value }) =>
              fields.title.safeParse(value.trim()).success
                ? undefined
                : { message: "Title is required." },
          }}
          listeners={{ onChange: revalidateBlurredField }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel htmlFor="title">Title</FieldLabel>
              <Input
                id="title"
                name={field.name}
                required
                value={field.state.value}
                onChange={(event) => field.handleChange(event.target.value)}
                onBlur={field.handleBlur}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  !field.state.meta.isValid ? "title-error" : undefined
                }
              />
              <FieldError id="title-error" errors={field.state.meta.errors} />
            </Field>
          )}
        </form.Field>
        <form.Field
          name="description"
          validators={{ onDynamic: fields.description }}
          listeners={{ onChange: revalidateBlurredField }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel htmlFor="description">Description</FieldLabel>
              <Input
                id="description"
                name={field.name}
                value={field.state.value}
                onChange={(event) => field.handleChange(event.target.value)}
                onBlur={field.handleBlur}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  !field.state.meta.isValid ? "description-error" : undefined
                }
              />
              <FieldError
                id="description-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        {showMaxCardCount && (
          <form.Field
            name="maxCardCount"
            validators={{
              onDynamic: ({ value }) => {
                const quantity = Number(value.trim())
                if (fields.maxCardCount.safeParse(quantity).success)
                  return undefined
                return {
                  message:
                    quantity > createCollectionBodyMaxCardCountMax
                      ? "Max card count can't exceed " +
                        createCollectionBodyMaxCardCountMax.toLocaleString(
                          "en-US"
                        ) +
                        "."
                      : "Max card count must be a non-negative whole number.",
                }
              },
            }}
            listeners={{ onChange: revalidateBlurredField }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="maxCardCount">Max card count</FieldLabel>
                <Input
                  id="maxCardCount"
                  name={field.name}
                  type="number"
                  min={0}
                  max={createCollectionBodyMaxCardCountMax}
                  step={1}
                  inputMode="numeric"
                  value={field.state.value}
                  onChange={(event) => field.handleChange(event.target.value)}
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    !field.state.meta.isValid
                      ? "maxCardCount-error"
                      : "maxCardCount-hint"
                  }
                />
                <FieldDescription id="maxCardCount-hint">
                  Optional hard cap on this Collection&apos;s summed card
                  quantity.
                </FieldDescription>
                <FieldError
                  id="maxCardCount-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
        )}
        {errorMessage && <FieldError>{errorMessage}</FieldError>}
        <Field>
          <Button type="submit" disabled={isPending}>
            {isPending ? pendingLabel : submitLabel}
          </Button>
        </Field>
      </FieldGroup>
    </form>
  )
}
