import { useId, useRef, useState } from "react"
import { useForm } from "@tanstack/react-form"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldTitle,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  ApplyWishlistPresetBody,
  PreviewWishlistPresetBody,
  previewWishlistPresetBodyQuantityMax as MAX_QUANTITY,
} from "@/generated/endpoints/wishlist/wishlist.zod"
import {
  blurValidationLogic,
  focusFirstInvalidField,
  revalidateBlurredField,
} from "@/lib/form-validation"
import { useQueryClient } from "@tanstack/react-query"
import { RiAddLine, RiSubtractLine } from "@remixicon/react"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  useApplyWishlistPreset,
  usePreviewWishlistPreset,
} from "@/generated/endpoints/wishlist/wishlist"
import { invalidateWishlist } from "@/lib/wishlist"
import type {
  ExpansionSetFacetOption,
  RarityFacetOption,
  StringFacetOption,
  WishlistPresetInputBody,
} from "@/generated/models"

interface PresetValues {
  expansionSetIds: string[]
  rarityIds: string[]
  categories: string[]
  tags: string[]
  quantity: string
}
interface PresetSubmission {
  action: "preview" | "apply"
}
// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const presetFields = PreviewWishlistPresetBody.shape

interface PresetSheetProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onAnnounce: (message: string) => void
  /** Available Expansion Sets to choose from */
  expansionSets: ExpansionSetFacetOption[]
  /** Available rarities to narrow by */
  rarities: RarityFacetOption[]
  /** Available categories to narrow by */
  categories: StringFacetOption[]
  /** Available tags to narrow by */
  tags: StringFacetOption[]
}

/**
 * A sheet for applying a Wishlist Preset: choose Expansion Sets, optionally
 * narrow by rarity/category/tag, set a quantity, preview how many Cards would be
 * added, and apply.
 */
export function PresetSheet({
  open,
  onOpenChange,
  onAnnounce,
  expansionSets,
  rarities,
  categories,
  tags,
}: PresetSheetProps) {
  const queryClient = useQueryClient()
  const preview = usePreviewWishlistPreset()
  const apply = useApplyWishlistPreset()
  const formElement = useRef<HTMLFormElement>(null)
  const id = useId()
  const [previewCount, setPreviewCount] = useState<number | null>(null)
  const [error, setError] = useState("")
  const requestVersion = useRef(0)
  const pending = preview.isPending || apply.isPending
  const defaultValues: PresetValues = {
    expansionSetIds: [],
    rarityIds: [],
    categories: [],
    tags: [],
    quantity: "1",
  }
  const onSubmitMeta: PresetSubmission = { action: "preview" }
  const form = useForm({
    defaultValues,
    validationLogic: blurValidationLogic,
    onSubmitMeta,
    onSubmitInvalid: () => focusFirstInvalidField(formElement.current),
    onSubmit: ({ value, meta }) => {
      if (pending) return
      const data = { ...value, quantity: Number(value.quantity) }
      if (meta.action === "apply") {
        if (previewCount === null || previewCount === 0) return
        applyPreset(ApplyWishlistPresetBody.parse(data))
      } else {
        previewPreset(PreviewWishlistPresetBody.parse(data))
      }
    },
  })

  function resetPreview() {
    requestVersion.current += 1
    setError("")
    setPreviewCount(null)
  }

  async function submit(action: "preview" | "apply") {
    if (pending) return
    await form.validateAllFields("submit")
    await form.handleSubmit({ action })
  }

  function previewPreset(data: WishlistPresetInputBody) {
    setError("")
    const version = ++requestVersion.current
    preview.mutate(
      { data },
      {
        onSuccess: (response) => {
          if (version !== requestVersion.current) return
          if (response.status !== 200) {
            setError(response.data.detail ?? "Could not preview the preset.")
            return
          }
          setPreviewCount(response.data.data?.count ?? 0)
        },
        onError: () => {
          if (version === requestVersion.current) setError("Network error.")
        },
      }
    )
  }

  function applyPreset(data: WishlistPresetInputBody) {
    setError("")
    apply.mutate(
      { data },
      {
        onSuccess: (response) => {
          if (response.status !== 200) {
            setError(response.data.detail ?? "Could not apply the preset.")
            return
          }
          const count = response.data.data?.count ?? 0
          onAnnounce(
            count === 0
              ? "No Cards were added."
              : `Added ${count} ${count === 1 ? "Card" : "Cards"} to your Wishlist.`
          )
          invalidateWishlist(queryClient)
          onOpenChange(false)
          form.reset({
            expansionSetIds: [],
            rarityIds: [],
            categories: [],
            tags: [],
            quantity: form.state.values.quantity,
          })
          resetPreview()
        },
        onError: () => setError("Network error."),
      }
    )
  }

  const choices = [
    {
      name: "expansionSetIds",
      label: "I own none yet of these sets",
      options: expansionSets.map((set) => ({ value: set.id, label: set.name })),
    },
    {
      name: "rarityIds",
      label: "Rarity (optional)",
      options: rarities.map((rarity) => ({
        value: rarity.id,
        label: rarity.name,
      })),
    },
    {
      name: "categories",
      label: "Category (optional)",
      options: categories.map((category) => ({
        value: category.value,
        label: category.value,
      })),
    },
    {
      name: "tags",
      label: "Tag (optional)",
      options: tags.map((tag) => ({ value: tag.value, label: tag.value })),
    },
  ] as const

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (apply.isPending) return
        if (!next) resetPreview()
        onOpenChange(next)
      }}
    >
      <DialogContent className="top-auto right-0 bottom-0 left-0 flex max-h-[85dvh] max-w-none translate-x-0 translate-y-0 flex-col rounded-b-none">
        <DialogHeader>
          <DialogTitle>Fill from sets</DialogTitle>
          <DialogDescription>
            Add every Card of the chosen Expansion Sets that you own none of
            yet.
          </DialogDescription>
        </DialogHeader>
        <form
          ref={formElement}
          noValidate
          className="min-h-0 overflow-y-auto"
          onSubmit={(event) => {
            event.preventDefault()
            void submit("preview")
          }}
        >
          <FieldGroup className="gap-4">
            {choices
              .filter(
                (choice) =>
                  choice.name === "expansionSetIds" || choice.options.length > 0
              )
              .map((choice) => (
                <form.Field
                  key={choice.name}
                  name={choice.name}
                  validators={{
                    onDynamic: ({ value }) => {
                      const schema = presetFields[choice.name]
                      return schema.safeParse(value).success
                        ? undefined
                        : { message: "Select at least one Expansion Set." }
                    },
                  }}
                  listeners={{ onChange: revalidateBlurredField }}
                >
                  {(field) => (
                    <Field
                      data-invalid={!field.state.meta.isValid}
                      aria-labelledby={id + choice.name}
                    >
                      <FieldTitle id={id + choice.name}>
                        {choice.label}
                      </FieldTitle>
                      <div className="flex flex-wrap gap-2">
                        {choice.options.map((option) => (
                          <Button
                            key={option.value}
                            type="button"
                            variant={
                              field.state.value.includes(option.value)
                                ? "default"
                                : "outline"
                            }
                            className="min-h-11 aria-invalid:border-destructive"
                            disabled={apply.isPending}
                            aria-pressed={field.state.value.includes(
                              option.value
                            )}
                            aria-invalid={!field.state.meta.isValid}
                            aria-describedby={
                              !field.state.meta.isValid
                                ? id + choice.name + "-error"
                                : undefined
                            }
                            onBlur={field.handleBlur}
                            onClick={() => {
                              field.handleChange(
                                field.state.value.includes(option.value)
                                  ? field.state.value.filter(
                                      (v: string) => v !== option.value
                                    )
                                  : [...field.state.value, option.value]
                              )
                              resetPreview()
                            }}
                          >
                            {option.label}
                          </Button>
                        ))}
                      </div>
                      <FieldError
                        id={id + choice.name + "-error"}
                        errors={field.state.meta.errors}
                      />
                    </Field>
                  )}
                </form.Field>
              ))}
            <form.Field
              name="quantity"
              validators={{
                onDynamic: ({ value }) =>
                  presetFields.quantity.safeParse(Number(value)).success
                    ? undefined
                    : {
                        message:
                          "Enter a whole quantity from 1 to " +
                          MAX_QUANTITY.toLocaleString("en-US") +
                          ".",
                      },
              }}
              listeners={{ onChange: revalidateBlurredField }}
            >
              {(field) => (
                <Field data-invalid={!field.state.meta.isValid}>
                  <FieldLabel htmlFor={id + "quantity"}>
                    Quantity per Card
                  </FieldLabel>
                  <div className="flex items-center gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      size="icon"
                      aria-label="Decrease quantity"
                      disabled={
                        apply.isPending || Number(field.state.value) <= 1
                      }
                      onClick={() => {
                        field.handleChange(
                          String(Number(field.state.value) - 1)
                        )
                        resetPreview()
                      }}
                    >
                      <RiSubtractLine />
                    </Button>
                    <Input
                      id={id + "quantity"}
                      name={field.name}
                      type="number"
                      min={1}
                      max={MAX_QUANTITY}
                      step={1}
                      inputMode="numeric"
                      value={field.state.value}
                      disabled={apply.isPending}
                      aria-invalid={!field.state.meta.isValid}
                      aria-describedby={
                        !field.state.meta.isValid
                          ? id + "quantity-error"
                          : undefined
                      }
                      onBlur={field.handleBlur}
                      onChange={(event) => {
                        field.handleChange(event.target.value)
                        resetPreview()
                      }}
                    />
                    <Button
                      type="button"
                      variant="outline"
                      size="icon"
                      aria-label="Increase quantity"
                      disabled={
                        apply.isPending ||
                        Number(field.state.value) >= MAX_QUANTITY
                      }
                      onClick={() => {
                        field.handleChange(
                          String(Number(field.state.value) + 1)
                        )
                        resetPreview()
                      }}
                    >
                      <RiAddLine />
                    </Button>
                  </div>
                  <FieldError
                    id={id + "quantity-error"}
                    errors={field.state.meta.errors}
                  />
                </Field>
              )}
            </form.Field>
            <div className="flex flex-wrap gap-2">
              <Button type="submit" size="sm" disabled={pending}>
                {preview.isPending ? "Previewing…" : "Preview"}
              </Button>
              {previewCount !== null && (
                <p role="status" className="self-center text-sm">
                  {previewCount} {previewCount === 1 ? "Card" : "Cards"} will be
                  added
                </p>
              )}
            </div>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                size="sm"
                disabled={
                  pending || previewCount === null || previewCount === 0
                }
                onClick={() => void submit("apply")}
              >
                {apply.isPending ? "Adding…" : "Add to Wishlist"}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={apply.isPending}
                onClick={() => {
                  resetPreview()
                  onOpenChange(false)
                }}
              >
                Cancel
              </Button>
            </div>
            {error && <FieldError>{error}</FieldError>}
          </FieldGroup>
        </form>
      </DialogContent>
    </Dialog>
  )
}
