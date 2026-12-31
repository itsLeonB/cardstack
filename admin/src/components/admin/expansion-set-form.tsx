import { useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import { z } from "zod"
import {
  CreateExpansionSetBody,
  UpdateExpansionSetBody,
} from "@/generated/endpoints/admin/admin.zod"
import { useQueryClient } from "@tanstack/react-query"
import { SELECT_CLASS } from "@/components/admin/form-shared"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  useCreateExpansionSet,
  useUpdateExpansionSet,
} from "@/generated/endpoints/admin/admin"
import {
  getListCatalogSeriesQueryKey,
  useListCatalogSeries,
} from "@/generated/endpoints/catalog/catalog"
import type { ExpansionSetSummary } from "@/generated/models"

import { CardMatchReviews } from "@/components/admin/card-match-reviews"

interface SetOption {
  id: string
  code: string
  name: string
  releaseDate: string
  seriesId: string
}

/**
 * Creates or edits one Expansion Set (ADR-0019); the API marks it Curated.
 * "New set" lets a code be typed and creates the set (POST), and a code that
 * already exists is refused. Picking an existing set, including one the Asia
 * site ingested, loads its name, release date and Series into the form and
 * locks its code; saving replaces them with the form (PUT by id).
 */
export function ExpansionSetForm() {
  const queryClient = useQueryClient()
  const seriesQuery = useListCatalogSeries()
  const create = useCreateExpansionSet()
  const update = useUpdateExpansionSet()
  const formElement = useRef<HTMLFormElement>(null)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState<string | null>(null)

  const browse =
    seriesQuery.data?.status === 200 ? seriesQuery.data.data.data : undefined
  const series = browse?.series ?? []
  const toOption = (
    set: ExpansionSetSummary,
    parentSeriesId: string
  ): SetOption => ({
    id: set.id,
    code: set.code,
    name: set.name,
    // The API sends a timestamp; the date input and the API want YYYY-MM-DD.
    releaseDate: set.releaseDate?.slice(0, 10) ?? "",
    seriesId: parentSeriesId,
  })
  const sets: SetOption[] = [
    ...series.flatMap((s) =>
      (s.expansionSets ?? []).map((set) => toOption(set, s.id))
    ),
    ...(browse?.ungroupedExpansionSets ?? []).map((set) => toOption(set, "")),
  ]
  const form = useForm({
    defaultValues: {
      existing: "",
      code: "",
      name: "",
      releaseDate: "",
      seriesId: "",
    },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: async ({ value }) => {
      setError(null)
      setSaved(null)
      const fields = {
        name: value.name.trim(),
        releaseDate: value.releaseDate,
        seriesId: value.seriesId,
      }
      try {
        const response = value.existing
          ? await update.mutateAsync({
              id: value.existing,
              data: UpdateExpansionSetBody.parse(fields),
            })
          : await create.mutateAsync({
              data: CreateExpansionSetBody.parse({
                code: value.code,
                ...fields,
              }),
            })
        if (response.status === (value.existing ? 200 : 201)) {
          setSaved(`Saved ${value.code}.`)
          void queryClient.invalidateQueries({
            queryKey: getListCatalogSeriesQueryKey(),
          })
        } else {
          setError(
            "detail" in response.data
              ? (response.data.detail ?? "Could not save the set.")
              : "Could not save the set."
          )
        }
      } catch {
        setError("Could not save the set.")
      }
    },
  })
  const existing = useStore(form.store, (state) => state.values.existing)
  const pending = useStore(form.store, (state) => state.isSubmitting)
  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: requestFields } = existing
    ? UpdateExpansionSetBody
    : CreateExpansionSetBody
  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: createFields } = CreateExpansionSetBody
  const fields = {
    code: z
      .string()
      .min(1, "Code is required.")
      .pipe(
        z
          .string()
          .refine(
            (value) => createFields.code.safeParse(value).success,
            "Code may contain only letters, digits, - and _ (up to 32)."
          )
      ),
    name: z
      .string()
      .trim()
      .min(1, "Name is required.")
      .pipe(requestFields.name),
    releaseDate: z
      .string()
      .min(1, "Release date is required.")
      .pipe(requestFields.releaseDate),
    seriesId: requestFields.seriesId.min(1, "Series is required."),
  }

  return (
    <form
      ref={formElement}
      onSubmit={async (event) => {
        event.preventDefault()
        event.stopPropagation()
        setSaved(null)
        await form.validateAllFields("submit")
        await form.handleSubmit()
      }}
      noValidate
      aria-label="Expansion Set"
    >
      <FieldGroup>
        <form.Field name="existing">
          {(field) => (
            <Field>
              <FieldLabel htmlFor="existing-set">Existing set</FieldLabel>
              <select
                id="existing-set"
                name={field.name}
                className={SELECT_CLASS}
                value={field.state.value}
                disabled={pending}
                onBlur={field.handleBlur}
                aria-describedby="existing-set-description"
                onChange={(event) => {
                  const value = event.target.value
                  const set = sets.find((item) => item.id === value)
                  form.reset(
                    {
                      existing: value,
                      code: set?.code ?? "",
                      name: set?.name ?? "",
                      releaseDate: set?.releaseDate ?? "",
                      seriesId: set?.seriesId ?? "",
                    },
                    { keepDefaultValues: true }
                  )
                  setError(null)
                  setSaved(null)
                }}
              >
                <option value="">New set</option>
                {sets.map((set) => (
                  <option key={set.id} value={set.id}>
                    {set.code} - {set.name}
                  </option>
                ))}
              </select>
              <FieldDescription id="existing-set-description">
                Pick a set to load it and edit it. Saving replaces its name,
                release date and Series with the form.
              </FieldDescription>
            </Field>
          )}
        </form.Field>
        <form.Field
          name="code"
          validators={{ onDynamic: fields.code }}
          listeners={{
            onChange: ({ fieldApi }) => {
              if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
            },
          }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel htmlFor="set-code">Code</FieldLabel>
              <Input
                className="dark:aria-invalid:border-destructive"
                id="set-code"
                name={field.name}
                value={field.state.value}
                required
                readOnly={existing !== ""}
                disabled={pending}
                autoCapitalize="none"
                spellCheck={false}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={`set-code-description${field.state.meta.isValid ? "" : " set-code-error"}`}
                onBlur={field.handleBlur}
                onChange={(event) =>
                  field.handleChange(event.target.value.trim())
                }
              />
              <FieldDescription id="set-code-description">
                A new set's code cannot be changed afterwards, and a code that
                already exists is refused.
              </FieldDescription>
              <FieldError
                id="set-code-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        <form.Field
          name="name"
          validators={{ onDynamic: fields.name }}
          listeners={{
            onChange: ({ fieldApi }) => {
              if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
            },
          }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel htmlFor="set-name">Name</FieldLabel>
              <Input
                className="dark:aria-invalid:border-destructive"
                id="set-name"
                name={field.name}
                value={field.state.value}
                required
                disabled={pending}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  field.state.meta.isValid ? undefined : "set-name-error"
                }
                onBlur={field.handleBlur}
                onChange={(event) => field.handleChange(event.target.value)}
              />
              <FieldError
                id="set-name-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        <form.Field
          name="releaseDate"
          validators={{ onDynamic: fields.releaseDate }}
          listeners={{
            onChange: ({ fieldApi }) => {
              if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
            },
          }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel htmlFor="set-release-date">Release date</FieldLabel>
              <Input
                className="dark:aria-invalid:border-destructive"
                id="set-release-date"
                name={field.name}
                type="date"
                value={field.state.value}
                required
                disabled={pending}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  field.state.meta.isValid
                    ? undefined
                    : "set-release-date-error"
                }
                onBlur={field.handleBlur}
                onChange={(event) => field.handleChange(event.target.value)}
              />
              <FieldError
                id="set-release-date-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        <form.Field
          name="seriesId"
          validators={{ onDynamic: fields.seriesId }}
          listeners={{
            onChange: ({ fieldApi }) => {
              if (fieldApi.state.meta.isBlurred) void fieldApi.validate("blur")
            },
          }}
        >
          {(field) => (
            <Field data-invalid={!field.state.meta.isValid}>
              <FieldLabel htmlFor="set-series">Series</FieldLabel>
              <select
                id="set-series"
                name={field.name}
                className={`${SELECT_CLASS} aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20`}
                value={field.state.value}
                required
                disabled={pending}
                aria-invalid={!field.state.meta.isValid}
                aria-describedby={
                  field.state.meta.isValid ? undefined : "set-series-error"
                }
                onBlur={field.handleBlur}
                onChange={(event) => field.handleChange(event.target.value)}
              >
                <option value="">Choose a Series</option>
                {series.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
              <FieldError
                id="set-series-error"
                errors={field.state.meta.errors}
              />
            </Field>
          )}
        </form.Field>
        {error && <FieldError>{error}</FieldError>}
        {saved && <p role="status">{saved}</p>}
        <Field>
          <Button type="submit" disabled={pending}>
            {pending ? "Saving..." : "Save set"}
          </Button>
        </Field>
      </FieldGroup>
      {existing ? (
        <div className="mt-8">
          <CardMatchReviews
            setId={existing}
            setLabel={sets.find((set) => set.id === existing)?.name}
          />
        </div>
      ) : null}
    </form>
  )
}
