import { useEffect, useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import { z } from "zod"
import {
  CreateAdminCardBody,
  UpdateAdminCardBody,
} from "@/generated/endpoints/admin/admin.zod"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { CardImageReadiness } from "@/components/admin/card-image-readiness"
import {
  SELECT_CLASS,
  revalidateBlurredField,
  flattenSets,
  useCardLookup,
} from "@/components/admin/form-shared"
import type { CardLookup } from "@/components/admin/form-shared"
import { CardLookupError, OptionReadError } from "./option-read-error"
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
  createAdminCard,
  updateAdminCard,
} from "@/generated/endpoints/admin/admin"
import {
  getListCatalogRaritiesQueryOptions,
  getListCatalogSeriesQueryOptions,
} from "@/generated/endpoints/catalog/catalog"
import type {
  AdminCard,
  CreateCardInputBody,
  UpdateCardInputBody,
} from "@/generated/models"
import {
  CardUploadError,
  uploadCardImage,
  validateCardImage,
} from "@/lib/admin-card-upload"

// What the admin picks as a card's type. Item, Supporter and Stadium are
// Trainer cards told apart by their tag; Pokémon and Energi carry no tag, and
// "Trainer" is one with none.
const KINDS = [
  "Pokémon",
  "Item",
  "Supporter",
  "Stadium",
  "Trainer",
  "Energi",
] as const
type Kind = (typeof KINDS)[number]

type KindFields = Pick<UpdateCardInputBody, "category" | "tags">

function fieldsOf(kind: Kind): KindFields {
  if (kind === "Item" || kind === "Supporter" || kind === "Stadium") {
    return { category: "Trainer", tags: [kind] }
  }
  return { category: kind }
}

/** The type that reads back as the Card's category and tag. */
function kindOf(card: AdminCard): Kind {
  if (card.category === "Energi") return "Energi"
  if (card.category !== "Trainer") return "Pokémon"
  const tag = card.tags?.[0]
  return tag === "Item" || tag === "Supporter" || tag === "Stadium"
    ? tag
    : "Trainer"
}

// A write is a create (POST) of a new Card or an update (PUT) of the Card
// the lookup found, which replaces it with every field of the form.
type CardWrite =
  { create: CreateCardInputBody } | { id: string; update: UpdateCardInputBody }

/** "009" -> "010", "99" -> "100": the next number, keeping the entered padding. */
function nextCollectorNumber(localId: string): string {
  const match = /^(.*?)(\d+)$/.exec(localId)
  if (!match) return ""
  return match[1] + String(Number(match[2]) + 1).padStart(match[2].length, "0")
}

function lookupNote(
  state: CardLookup["state"],
  setCode: string,
  number: string
): string {
  switch (state) {
    case "checking":
      return "Checking for an existing card..."
    case "found":
      return `Editing the existing card ${setCode} ${number}: its details are loaded, and saving replaces them with the form.`
    case "missing":
      return "New card."
    case "failed":
      return ""
    case "idle":
      return "Choose a set and enter a number to load the card, if there is one."
  }
}

interface Saved {
  setCode: string
  localId: string
  // The Card has no confirmed image, so the catalog does not show it yet.
  hidden: boolean
}

interface UploadTarget {
  cardId: string | undefined
  file: File | null
}

/**
 * Enters or corrects one Card (docs/adr/0019) in two sections. Entering a set
 * and collector number looks the Card up: one that exists is loaded into the
 * form, every field, and saving replaces it with the form (PUT by id), so
 * nothing the admin leaves alone is lost; one that does not is created (POST),
 * with "Tanpa Tanda" as its rarity unless another is chosen. Neither touches
 * the image. The image section uploads a photo straight to the bucket and
 * confirms it for the Card at the set and number in the form. A Card with no
 * confirmed image stays out of the catalog until one is uploaded.
 */
export function CardForm() {
  const queryClient = useQueryClient()
  const series = useQuery(getListCatalogSeriesQueryOptions())
  const rarities = useQuery(getListCatalogRaritiesQueryOptions())

  const browse = series.data?.status === 200 ? series.data.data.data : null
  const sets = flattenSets(browse)
  const rarityOptions =
    rarities.data?.status === 200 ? (rarities.data.data.data ?? []) : []

  const formElement = useRef<HTMLFormElement>(null)
  const form = useForm({
    defaultValues: {
      setId: "",
      cardId: "",
      localId: "",
      name: "",
      // SAFETY: Widen a valid initial choice to the other supported Card types.
      kind: "Pokémon" as Kind,
      rarityId: "",
      illustrator: "",
    },
    onSubmitMeta: { advance: false },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: async ({ meta }) => submit(meta.advance),
  })
  const { setId, cardId, localId, name, kind, rarityId, illustrator } =
    useStore(form.store, (state) => state.values)
  const pending = useStore(form.store, (state) => state.isSubmitting)
  const imageElement = useRef<HTMLFormElement>(null)
  const uploadTarget: UploadTarget = {
    cardId: undefined,
    file: null,
  }
  const imageForm = useForm({
    // SAFETY: The empty file field also accepts a File from the browser picker.
    defaultValues: { file: null as File | null },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      imageElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmitMeta: uploadTarget,
    onSubmit: async ({ meta, value }) => {
      if (meta.cardId !== existing?.id || meta.file !== value.file) {
        setImageError(
          "The selection changed. Check the Card and image before uploading again."
        )
        return
      }
      await handleUpload()
    },
  })
  const file = useStore(imageForm.store, (state) => state.values.file)
  const imagePending = useStore(imageForm.store, (state) => state.isSubmitting)
  const imageValid = useStore(
    imageForm.store,
    (state) => state.isValid && !state.isValidating
  )
  const [preview, setPreview] = useState<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState<Saved | null>(null)
  const [imageError, setImageError] = useState<string | null>(null)
  const [uploaded, setUploaded] = useState<string | null>(null)

  const setCode = sets.find((s) => s.id === setId)?.code ?? ""
  const number = localId.trim()
  const selectedId = cardId.trim()
  const lookup = useCardLookup(setId, number, selectedId)
  const existing = lookup.card

  // Loads the Card the lookup found into every field of the form, and empties
  // the fields again once the entry no longer names a Card, so one Card's
  // values are never saved under another's number.
  const written = useRef<{
    id: string
    draft: typeof form.state.values
  } | null>(null)
  const loadedId = useRef<string | null>(null)
  useEffect(() => {
    const draft = written.current?.draft
    if (
      draft &&
      (draft.cardId.trim() !== selectedId ||
        draft.setId !== setId ||
        draft.localId.trim() !== number)
    )
      written.current = null
    // A failed refresh is not a change of print. Keep its draft through Retry.
    if (
      written.current &&
      (lookup.state === "failed" || lookup.state === "checking")
    )
      return
    if (selectedId && existing) {
      form.setFieldValue("setId", existing.expansionSetId)
      form.setFieldValue("localId", existing.localId)
    }
    const id = existing?.id ?? null
    const savedDraft = written.current
    written.current = null
    if (id === loadedId.current) return
    loadedId.current = id
    if (existing && savedDraft?.id === existing.id) {
      // The create response can supply a default rarity. Keep edits made during either request.
      if (!savedDraft.draft.rarityId && !form.state.values.rarityId)
        form.setFieldValue("rarityId", existing.rarityId)
      return
    }
    form.setFieldValue("name", existing?.name ?? "")
    form.setFieldValue("kind", existing ? kindOf(existing) : "Pokémon")
    form.setFieldValue("rarityId", existing?.rarityId ?? "")
    form.setFieldValue("illustrator", existing?.illustrator ?? "")
  }, [existing, selectedId, setId, number, lookup.state, form])

  const save = useMutation({
    mutationFn: async (write: CardWrite) => {
      if ("create" in write) {
        const card = await createAdminCard(write.create)
        if (card.status !== 201) {
          throw new CardUploadError(
            card.data.detail ?? `Could not save the card (${card.status}).`
          )
        }
        return card.data.data
      }
      const card = await updateAdminCard(write.id, write.update)
      if (card.status !== 200) {
        throw new CardUploadError(
          card.data.detail ?? `Could not save the card (${card.status}).`
        )
      }
      return card.data.data
    },
  })

  /** Why the entry cannot be written or uploaded to yet, if it cannot. */
  function lookupProblem(): string | null {
    if (lookup.state === "checking") {
      return "Still checking whether this card exists. Try again in a moment."
    }
    if (selectedId && lookup.state === "missing") {
      return "No Card matches this ID."
    }
    return null
  }

  useEffect(() => {
    if (!file || !imageValid) return
    const url = URL.createObjectURL(file)
    setPreview(url)
    return () => {
      URL.revokeObjectURL(url)
      setPreview(null)
    }
  }, [file, imageValid])

  async function validateImage({ value }: { value: File | null }) {
    if (!value) return { message: "Choose an image file to upload." }
    try {
      await validateCardImage(value)
    } catch (err) {
      return {
        message:
          err instanceof CardUploadError
            ? err.message
            : "Could not read the image.",
      }
    }
    return undefined
  }

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError(null)
    setSaved(null)
    await form.validateAllFields("submit")
    await form.handleSubmit()
  }

  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: requestFields } = existing
    ? UpdateAdminCardBody
    : CreateAdminCardBody
  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: createFields } = CreateAdminCardBody
  const fields = {
    setId: selectedId
      ? z.string()
      : createFields.expansionSetId.min(1, "Choose an expansion set."),
    localId: z
      .string()
      .trim()
      .pipe(
        selectedId
          ? z.string()
          : z
              .string()
              .min(1, "Collector number is required.")
              .pipe(createFields.localId)
      ),
    name: z
      .string()
      .trim()
      .min(1, "Name is required.")
      .pipe(requestFields.name),
    kind: z.enum(KINDS),
    rarityId: existing
      ? createFields.rarityId.unwrap().min(1, "Choose a rarity.")
      : createFields.rarityId.unwrap(),
    illustrator: z.string().trim().pipe(requestFields.illustrator.unwrap()),
  }

  /** Saves the card; with `advance`, keeps the set and readies the next number. */
  async function submit(advance: boolean) {
    if (advance && imageForm.state.isSubmitting) return
    setError(null)
    setSaved(null)

    if (lookup.state === "failed") return
    const problem = lookupProblem()
    if (problem) {
      setError(problem)
      return
    }

    let write: CardWrite
    if (existing) {
      // A PUT replaces every editable detail.
      write = {
        id: existing.id,
        update: UpdateAdminCardBody.parse({
          name: name.trim(),
          ...fieldsOf(kind),
          rarityId,
          illustrator: illustrator.trim(),
        }),
      }
    } else {
      const create: CreateCardInputBody = {
        expansionSetId: setId,
        localId: number,
        name: name.trim(),
        ...fieldsOf(kind),
      }
      if (rarityId) create.rarityId = rarityId
      if (illustrator.trim()) create.illustrator = illustrator.trim()
      write = { create: CreateAdminCardBody.parse(create) }
    }

    try {
      const details = form.state.values
      const photo = imageForm.state.values.file
      const card = await save.mutateAsync(write)
      setSaved({ setCode, localId: number, hidden: !card.imageUrl })
      const current = form.state.values
      if (
        current.cardId === cardId &&
        current.setId === setId &&
        current.localId.trim() === number
      )
        written.current = { id: card.id, draft: details }
      lookup.refresh()
      if (
        !advance ||
        details !== current ||
        photo !== imageForm.state.values.file
      )
        return
      form.reset(
        {
          ...form.state.values,
          cardId: "",
          localId: nextCollectorNumber(number),
          name: "",
        },
        { keepDefaultValues: true }
      )
      // The chosen photo belongs to the number just saved.
      imageForm.reset()
      setImageError(null)
      setUploaded(null)
      if (fileInput.current) fileInput.current.value = ""
    } catch (err) {
      setError(
        err instanceof CardUploadError
          ? err.message
          : "Could not save the card."
      )
    }
  }

  async function handleUpload() {
    setImageError(null)
    setUploaded(null)

    if (!setId || !number) {
      setImageError("Choose an expansion set and enter a collector number.")
      return
    }
    if (!file || lookup.state === "failed" || form.state.isSubmitting) return
    const problem = lookupProblem()
    if (problem) {
      setImageError(problem)
      return
    }

    try {
      if (!existing) {
        setImageError(
          `There is no card ${setCode} ${number} yet. Save its details first.`
        )
        return
      }
      await uploadCardImage(existing.id, file)
      void queryClient.invalidateQueries({
        queryKey: ["card-source-records", setId],
      })
      setUploaded(`${setCode} ${number}`)
      imageForm.reset()
      if (fileInput.current) fileInput.current.value = ""
    } catch (err) {
      setImageError(
        err instanceof CardUploadError
          ? err.message
          : "Could not upload the image."
      )
    }
  }

  return (
    <div className="flex flex-col gap-8">
      <form
        ref={formElement}
        onSubmit={handleSubmit}
        noValidate
        aria-label="Card"
      >
        <FieldGroup>
          <form.Field name="cardId">
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="card-id">Card ID</FieldLabel>
                <Input
                  className="dark:aria-invalid:border-destructive"
                  id="card-id"
                  name={field.name}
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  value={field.state.value}
                  onChange={(e) => field.handleChange(e.target.value)}
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  aria-describedby={`card-id-help${field.state.meta.isValid ? "" : " card-id-error"}`}
                />
                <FieldDescription id="card-id-help">
                  Optional. Use the Card ID to choose a specific print when
                  numbers are shared. Clear it to use set and number.
                </FieldDescription>
                <FieldError
                  id="card-id-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="setId"
            validators={{ onDynamic: fields.setId }}
            listeners={{
              onChange: revalidateBlurredField,
            }}
          >
            {(field) => (
              <Field
                data-disabled={selectedId !== ""}
                data-invalid={!field.state.meta.isValid}
              >
                <FieldLabel htmlFor="card-set">Expansion set</FieldLabel>
                <select
                  id="card-set"
                  name={field.name}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "card-set-error"
                  }
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  disabled={selectedId !== ""}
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
                <OptionReadError query={series} label="Expansion Sets" />
                <FieldError
                  id="card-set-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="localId"
            validators={{ onDynamic: fields.localId }}
            listeners={{
              onChange: revalidateBlurredField,
            }}
          >
            {(field) => (
              <Field
                data-disabled={selectedId !== ""}
                data-invalid={!field.state.meta.isValid}
              >
                <FieldLabel htmlFor="card-number">Collector number</FieldLabel>
                <Input
                  className="dark:aria-invalid:border-destructive"
                  id="card-number"
                  name={field.name}
                  aria-describedby={
                    field.state.meta.isValid
                      ? "card-number-help"
                      : "card-number-error card-number-help"
                  }
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  disabled={selectedId !== ""}
                  value={field.state.value}
                  onChange={(e) => field.handleChange(e.target.value)}
                />
                <FieldDescription id="card-number-help">
                  {selectedId && lookup.state === "missing"
                    ? "No Card matches this ID."
                    : lookupNote(lookup.state, setCode, number)}{" "}
                  A card with no image is hidden from browse, search and
                  Collections until one is uploaded.
                </FieldDescription>
                <FieldError
                  id="card-number-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="name"
            validators={{ onDynamic: fields.name }}
            listeners={{
              onChange: revalidateBlurredField,
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="card-name">Name</FieldLabel>
                <Input
                  className="dark:aria-invalid:border-destructive"
                  id="card-name"
                  name={field.name}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "card-name-error"
                  }
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  value={field.state.value}
                  onChange={(e) => field.handleChange(e.target.value)}
                />
                <FieldError
                  id="card-name-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="kind"
            validators={{ onDynamic: fields.kind }}
            listeners={{
              onChange: revalidateBlurredField,
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="card-kind">Type</FieldLabel>
                <select
                  id="card-kind"
                  name={field.name}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "card-kind-error"
                  }
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  className={`${SELECT_CLASS} aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20`}
                  value={field.state.value}
                  onChange={(e) =>
                    field.handleChange(
                      KINDS.find((k) => k === e.target.value) ?? "Pokémon"
                    )
                  }
                >
                  {KINDS.map((k) => (
                    <option key={k} value={k}>
                      {k === "Trainer" ? "Trainer (no tag)" : k}
                    </option>
                  ))}
                </select>
                <FieldError
                  id="card-kind-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="rarityId"
            validators={{ onDynamic: fields.rarityId }}
            listeners={{
              onChange: revalidateBlurredField,
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="card-rarity">Rarity</FieldLabel>
                <select
                  id="card-rarity"
                  name={field.name}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : "card-rarity-error"
                  }
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  className={`${SELECT_CLASS} aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20`}
                  value={field.state.value}
                  onChange={(e) => field.handleChange(e.target.value)}
                >
                  {/* "Tanpa Tanda" is the default of a new card only; saving an
                  existing one replaces its rarity, so one must be chosen. */}
                  {!existing && <option value="">Default (Tanpa Tanda)</option>}
                  {rarityOptions.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.name}
                    </option>
                  ))}
                </select>
                <OptionReadError query={rarities} label="rarities" />
                <FieldError
                  id="card-rarity-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="illustrator"
            validators={{ onDynamic: fields.illustrator }}
            listeners={{
              onChange: revalidateBlurredField,
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="card-illustrator">Illustrator</FieldLabel>
                <Input
                  className="dark:aria-invalid:border-destructive"
                  id="card-illustrator"
                  name={field.name}
                  aria-describedby={
                    field.state.meta.isValid
                      ? undefined
                      : "card-illustrator-error"
                  }
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  value={field.state.value}
                  onChange={(e) => field.handleChange(e.target.value)}
                />
                <FieldError
                  id="card-illustrator-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          {lookup.state === "failed" && (
            <CardLookupError retry={lookup.refresh} />
          )}
          {error && <FieldError>{error}</FieldError>}
          {saved && (
            <p role="status">
              Saved {saved.setCode} {saved.localId}.
              {saved.hidden &&
                " It stays hidden from the catalog until an image is uploaded."}
            </p>
          )}
          <Field>
            <Button type="submit" disabled={pending}>
              {pending ? "Saving..." : "Save"}
            </Button>
            <Button
              type="button"
              variant="outline"
              disabled={pending || imagePending}
              onClick={async () => {
                setError(null)
                setSaved(null)
                await form.validateAllFields("submit")
                await form.handleSubmit({ advance: true })
              }}
            >
              Save and next
            </Button>
          </Field>
        </FieldGroup>
      </form>

      {existing && <CardImageReadiness setId={setId} cardId={existing.id} />}

      <form
        ref={imageElement}
        onSubmit={async (event) => {
          event.preventDefault()
          setImageError(null)
          setUploaded(null)
          await imageForm.validateAllFields("submit")
          await imageForm.handleSubmit({ cardId: existing?.id, file })
        }}
        noValidate
        aria-label="Card image"
      >
        <FieldGroup>
          <imageForm.Field
            name="file"
            validators={{
              onChangeAsync: validateImage,
              onDynamicAsync: validateImage,
            }}
            listeners={{
              onChange: revalidateBlurredField,
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor="card-image">Image</FieldLabel>
                <Input
                  id="card-image"
                  name={field.name}
                  className="dark:aria-invalid:border-destructive"
                  disabled={imagePending}
                  onBlur={field.handleBlur}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={`card-image-help${field.state.meta.isValid ? "" : " card-image-error"}`}
                  ref={fileInput}
                  type="file"
                  accept="image/jpeg,image/png,image/webp"
                  onChange={(event) => {
                    setImageError(null)
                    setUploaded(null)
                    field.handleChange(event.target.files?.[0] ?? null)
                  }}
                />
                <FieldDescription id="card-image-help">
                  JPEG, PNG or WebP, a portrait photo of the card, up to 10 MB.
                  It is uploaded for the selected Card above, which must be
                  saved first. A card is hidden from browse, search and
                  Collections until its image is uploaded.
                </FieldDescription>
                {preview && (
                  <img
                    src={preview}
                    alt="Preview of the chosen image"
                    className="max-h-64 w-fit rounded-xl"
                  />
                )}
                <FieldError
                  id="card-image-error"
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </imageForm.Field>
          {imageError && <FieldError>{imageError}</FieldError>}
          {uploaded && (
            <p role="status">
              Uploaded the image of {uploaded}. It is in the catalog.
            </p>
          )}
          <Field>
            <Button type="submit" disabled={imagePending || pending}>
              {imagePending ? "Uploading..." : "Upload image"}
            </Button>
          </Field>
        </FieldGroup>
      </form>
    </div>
  )
}
