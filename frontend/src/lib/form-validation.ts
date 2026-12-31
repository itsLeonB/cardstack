import type { ZodNumber } from "zod"
import { revalidateLogic } from "@tanstack/react-form"
import type { AnyFieldApi, AnyFormApi } from "@tanstack/react-form"

export const blurValidationLogic = revalidateLogic({
  mode: "blur",
  modeAfterSubmission: "change",
})

export function focusFirstInvalidField(element: HTMLFormElement | null) {
  element?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
}

export function revalidateBlurredField({
  fieldApi,
}: {
  fieldApi: AnyFieldApi
}) {
  if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
}

export async function submitValidatedForm(form: AnyFormApi) {
  // Form can stop before validation when a blurred field is already invalid.
  await form.validateAllFields("submit")
  await form.handleSubmit()
}

export function quantityValidator(schema: ZodNumber, maximum: number) {
  return ({ value }: { value: string }) =>
    schema.safeParse(Number(value)).success
      ? undefined
      : {
          message:
            "Enter a whole quantity from 1 to " +
            maximum.toLocaleString("en-US") +
            ".",
        }
}
