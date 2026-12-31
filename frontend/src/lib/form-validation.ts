import type { AnyFieldApi, AnyFormApi } from "@tanstack/react-form"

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
