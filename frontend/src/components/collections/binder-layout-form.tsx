import { useRef } from "react"
import { useForm } from "@tanstack/react-form"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { BINDER_PRESETS, presetIdFor } from "@/lib/binder"
import {
  CreateBinderBody,
  UpdateBinderGridBody,
  createBinderBodyLeafCountDefault,
  createBinderBodyLeafCountMax,
  createBinderBodyRowsMax,
  createBinderBodyColumnsMax,
  updateBinderGridBodyRowsMax,
  updateBinderGridBodyColumnsMax,
} from "@/generated/endpoints/binder/binder.zod"
import {
  blurValidationLogic,
  focusFirstInvalidField,
  revalidateBlurredField,
  submitValidatedForm,
} from "@/lib/form-validation"

// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: createFields } = CreateBinderBody
// oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
const { shape: gridFields } = UpdateBinderGridBody

export interface BinderLayoutValues {
  rows: number
  columns: number
  /** Only sent when the form asks for it, on a new binder. */
  leafCount?: number
}

interface BinderLayoutFormProps {
  initial?: { rows: number; columns: number }
  /** Only a new binder chooses its starting Leaf count. */
  withLeafCount: boolean
  submitLabel: string
  pendingLabel: string
  isPending: boolean
  errorMessage?: string | null
  onCancel?: () => void
  onSubmit: (values: BinderLayoutValues) => void
}

export function BinderLayoutForm({
  initial,
  withLeafCount,
  submitLabel,
  pendingLabel,
  isPending,
  errorMessage,
  onCancel,
  onSubmit,
}: BinderLayoutFormProps) {
  const formElement = useRef<HTMLFormElement>(null)
  const form = useForm({
    defaultValues: {
      rows: String(initial?.rows ?? 3),
      columns: String(initial?.columns ?? 3),
      leafCount: String(createBinderBodyLeafCountDefault),
    },
    validationLogic: blurValidationLogic,
    onSubmitInvalid: () => focusFirstInvalidField(formElement.current),
    onSubmit: ({ value }) => {
      if (isPending) return
      const grid = { rows: Number(value.rows), columns: Number(value.columns) }
      onSubmit(
        withLeafCount
          ? CreateBinderBody.parse({
              ...grid,
              leafCount: Number(value.leafCount),
            })
          : UpdateBinderGridBody.parse(grid)
      )
    },
  })

  function choosePreset(id: string) {
    const preset = BINDER_PRESETS.find((p) => p.id === id)
    if (!preset) return
    form.setFieldValue("rows", String(preset.rows))
    form.setFieldValue("columns", String(preset.columns))
  }

  return (
    <form
      ref={formElement}
      onSubmit={(event) => {
        event.preventDefault()
        if (!isPending) void submitValidatedForm(form)
      }}
      noValidate
    >
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="binder-preset">Layout</FieldLabel>
          <form.Subscribe
            selector={(state) => [state.values.rows, state.values.columns]}
          >
            {([rows, columns]) => (
              <Select
                value={presetIdFor(Number(rows), Number(columns))}
                onValueChange={(next) => {
                  if (next) choosePreset(next)
                }}
                items={[
                  ...BINDER_PRESETS.map((preset) => ({
                    label: preset.label + " (rows × columns)",
                    value: preset.id,
                  })),
                  { label: "Custom", value: "custom" },
                ]}
              >
                <SelectTrigger id="binder-preset">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {BINDER_PRESETS.map((preset) => (
                    <SelectItem key={preset.id} value={preset.id}>
                      {preset.label} (rows × columns)
                    </SelectItem>
                  ))}
                  <SelectItem value="custom">Custom</SelectItem>
                </SelectContent>
              </Select>
            )}
          </form.Subscribe>
        </Field>
        {(["rows", "columns", "leafCount"] as const)
          .filter((name) => withLeafCount || name !== "leafCount")
          .map((name) => {
            const label =
              name === "rows"
                ? "Rows per Page"
                : name === "columns"
                  ? "Columns per Page"
                  : "Leaves"
            const max =
              name === "leafCount"
                ? createBinderBodyLeafCountMax
                : name === "rows"
                  ? withLeafCount
                    ? createBinderBodyRowsMax
                    : updateBinderGridBodyRowsMax
                  : withLeafCount
                    ? createBinderBodyColumnsMax
                    : updateBinderGridBodyColumnsMax
            const constraint =
              name === "leafCount"
                ? createFields.leafCount
                : (withLeafCount ? createFields : gridFields)[name]
            const message =
              name === "leafCount"
                ? "A binder holds from 1 to 100 Leaves."
                : "Rows and columns must each be from 1 to 6."
            const id = "binder-" + name
            return (
              <form.Field
                key={name}
                name={name}
                validators={{
                  onDynamic: ({ value }) =>
                    constraint.safeParse(Number(value)).success
                      ? undefined
                      : { message },
                }}
                listeners={{ onChange: revalidateBlurredField }}
              >
                {(field) => (
                  <Field data-invalid={!field.state.meta.isValid}>
                    <FieldLabel htmlFor={id}>{label}</FieldLabel>
                    <Input
                      id={id}
                      name={field.name}
                      type="number"
                      min={1}
                      max={max}
                      step={1}
                      inputMode="numeric"
                      required
                      value={field.state.value}
                      onChange={(event) =>
                        field.handleChange(event.target.value)
                      }
                      onBlur={field.handleBlur}
                      aria-invalid={!field.state.meta.isValid}
                      aria-describedby={
                        !field.state.meta.isValid ? id + "-error" : undefined
                      }
                    />
                    <FieldError
                      id={id + "-error"}
                      errors={field.state.meta.errors}
                    />
                  </Field>
                )}
              </form.Field>
            )
          })}
        {errorMessage && <FieldError>{errorMessage}</FieldError>}
        <Field orientation="horizontal">
          <Button
            type="submit"
            variant={withLeafCount ? "secondary" : "default"}
            disabled={isPending}
            className="min-h-11"
          >
            {isPending ? pendingLabel : submitLabel}
          </Button>
          {onCancel && (
            <Button
              type="button"
              variant="outline"
              onClick={onCancel}
              className="min-h-11"
            >
              Cancel
            </Button>
          )}
        </Field>
      </FieldGroup>
    </form>
  )
}
