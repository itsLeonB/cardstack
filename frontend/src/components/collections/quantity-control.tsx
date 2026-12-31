import { useEffect, useId } from "react"
import { revalidateLogic, useForm } from "@tanstack/react-form"
import { z } from "zod"
import {
  BulkUpdateCollectionEntriesBody,
  bulkUpdateCollectionEntriesBodyItemsItemQuantityMax as MAX_QUANTITY,
} from "@/generated/endpoints/inventory/inventory.zod"
import { revalidateBlurredField } from "@/lib/form-validation"
import { FieldError } from "@/components/ui/field"
import { RiAddLine, RiSubtractLine } from "@remixicon/react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"

const quantitySchema = z
  .string()
  .min(1, "Enter a quantity.")
  .transform(Number)
  .pipe(
    // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
    BulkUpdateCollectionEntriesBody.shape.items.unwrap().element.shape.quantity
  )

/** Minus, number input, plus. Typing keeps its own text so a half-typed value isn't coerced. */
export function QuantityControl({
  cardName,
  value,
  error,
  onChange,
}: {
  cardName: string
  value: number
  error?: string
  onChange: (quantity: number) => void
}) {
  const errorId = useId()
  const form = useForm({
    defaultValues: { quantity: value.toString() },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
  })
  useEffect(() => {
    // Batch rollback must replace a stale typed quantity.
    form.setFieldValue("quantity", value.toString())
  }, [form, value])

  return (
    <form.Field
      name="quantity"
      validators={{ onDynamic: quantitySchema }}
      listeners={{ onChange: revalidateBlurredField }}
    >
      {(field) => {
        const invalid = !field.state.meta.isValid || Boolean(error)
        function change(text: string) {
          field.handleChange(text)
          const parsed = quantitySchema.safeParse(text)
          if (parsed.success) onChange(parsed.data)
        }
        return (
          <div className="flex flex-col gap-1">
            <div className="flex items-center gap-1">
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                aria-label={`Decrease quantity of ${cardName}`}
                disabled={value <= 0}
                onClick={() => change((value - 1).toString())}
              >
                <RiSubtractLine />
              </Button>
              <Input
                type="number"
                name={field.name}
                min={0}
                max={MAX_QUANTITY}
                step={1}
                inputMode="numeric"
                className="[appearance:textfield] text-center [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
                aria-label={`Quantity of ${cardName}`}
                aria-invalid={invalid}
                aria-describedby={invalid ? errorId : undefined}
                value={field.state.value}
                onChange={(event) => change(event.target.value)}
                onBlur={field.handleBlur}
              />
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                aria-label={`Increase quantity of ${cardName}`}
                disabled={value >= MAX_QUANTITY}
                onClick={() => change((value + 1).toString())}
              >
                <RiAddLine />
              </Button>
            </div>
            <FieldError
              id={errorId}
              className="text-xs"
              errors={field.state.meta.errors}
            >
              {error}
            </FieldError>
          </div>
        )
      }}
    </form.Field>
  )
}
