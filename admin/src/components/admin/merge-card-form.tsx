import { useEffect, useId, useRef, useState } from "react"
import { revalidateLogic, useForm, useStore } from "@tanstack/react-form"
import { useQueryClient } from "@tanstack/react-query"
import {
  ConfirmCardMergeBody,
  PreviewCardMergeBody,
} from "@/generated/endpoints/admin/admin.zod"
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
  confirmCardMerge,
  previewCardMerge,
} from "@/generated/endpoints/admin/admin"
import type { CardMergeCard, CardMergePreview } from "@/generated/models"
import { Evidence, httpsURL } from "./card-match-reviews"
import { SELECT_CLASS } from "./form-shared"

export function MergeCardForm() {
  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: previewFields } = PreviewCardMergeBody
  // oxlint-disable-next-line anti-slop/no-shape-in-symbol-names -- Zod owns this API name.
  const { shape: confirmationFields } = ConfirmCardMergeBody
  const id = useId()
  const queryClient = useQueryClient()
  const revision = useRef(0)
  useEffect(
    () => () => {
      revision.current += 1
    },
    []
  )
  const formElement = useRef<HTMLFormElement>(null)
  const confirmationElement = useRef<HTMLFormElement>(null)
  const [accepted, setAccepted] = useState<{
    revision: number
    preview: CardMergePreview
    request: ReturnType<typeof PreviewCardMergeBody.parse>
  } | null>(null)
  const snapshot = accepted?.preview
  const [error, setError] = useState("")
  const [saved, setSaved] = useState("")

  function resetPreview() {
    revision.current += 1
    setAccepted(null)
    confirmation.reset()
    setError("")
    setSaved("")
  }

  const form = useForm({
    defaultValues: { card_a_id: "", card_b_id: "", survivor_id: "" },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      formElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: async ({ value }) => {
      resetPreview()
      const submittedRevision = revision.current
      const request = PreviewCardMergeBody.parse({
        card_a_id: value.card_a_id.trim(),
        card_b_id: value.card_b_id.trim(),
        survivor_id: value.survivor_id || undefined,
      })
      try {
        const response = await previewCardMerge(request)
        if (submittedRevision !== revision.current) return
        if (response.status !== 200) {
          setError(response.data.detail || "Could not preview the merge.")
          return
        }
        setAccepted({
          revision: submittedRevision,
          preview: response.data.data,
          request,
        })
      } catch {
        if (submittedRevision !== revision.current) return
        setError("Could not preview the merge. Try again.")
      }
    },
  })
  const confirmation = useForm({
    defaultValues: { same_print_confirmed: false },
    validationLogic: revalidateLogic({
      mode: "blur",
      modeAfterSubmission: "change",
    }),
    onSubmitInvalid: () =>
      confirmationElement.current
        ?.querySelector<HTMLElement>('[aria-invalid="true"]')
        ?.focus(),
    onSubmit: async ({ value }) => {
      if (
        !accepted?.preview.survivor_id ||
        accepted.revision !== revision.current ||
        accepted.preview.blocked_reasons?.length
      )
        return
      setError("")
      const submittedRevision = revision.current
      try {
        const response = await confirmCardMerge(
          ConfirmCardMergeBody.parse({
            ...accepted.request,
            preview_token: accepted.preview.preview_token,
            same_print_confirmed: value.same_print_confirmed,
          })
        )
        if (response.status === 200) void queryClient.invalidateQueries()
        if (submittedRevision !== revision.current) return
        resetPreview()
        if (response.status !== 200) {
          setError(
            response.data.detail || "Could not merge. Preview the pair again."
          )
          return
        }
        setSaved(
          "Merge saved. Surviving Card: " +
            response.data.data.survivor_id +
            ". Repair history: " +
            response.data.data.repair_id +
            "."
        )
      } catch {
        if (submittedRevision !== revision.current) return
        resetPreview()
        setError("Could not merge. Preview the pair again.")
      }
    },
  })
  const firstID = useStore(form.store, (state) => state.values.card_a_id)
  const secondID = useStore(form.store, (state) => state.values.card_b_id)
  const previewPending = useStore(form.store, (state) => state.isSubmitting)
  const confirmPending = useStore(
    confirmation.store,
    (state) => state.isSubmitting
  )
  const samePrint = useStore(
    confirmation.store,
    (state) => state.values.same_print_confirmed
  )
  const busy = previewPending || confirmPending

  return (
    <div className="flex flex-col gap-6">
      <form
        ref={formElement}
        noValidate
        aria-label="Preview Card merge"
        onSubmit={async (event) => {
          event.preventDefault()
          event.stopPropagation()
          await form.validateAllFields("submit")
          await form.handleSubmit()
        }}
      >
        <FieldGroup>
          <FieldDescription>
            Merge only duplicate records of one printed design in the same Game,
            print edition and Expansion Set. A shared name, number or similar
            image is not proof. Collection quantities and wishlist requests add
            together; binder Slots keep their locations. Supported Trade
            references follow the survivor. Unfinished paid embedding work
            defers only the affected pair. Retired IDs will not redirect.
          </FieldDescription>
          <form.Field
            name="card_a_id"
            validators={{
              onDynamic: previewFields.card_a_id
                .trim()
                .min(1, "First Card ID is required."),
            }}
            listeners={{
              onChange: ({ fieldApi }) => {
                if (fieldApi.state.meta.isBlurred)
                  void fieldApi.validate("blur")
              },
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor={`${id}-first`}>First Card ID</FieldLabel>
                <Input
                  id={`${id}-first`}
                  name={field.name}
                  className="dark:aria-invalid:border-destructive"
                  required
                  value={field.state.value}
                  disabled={busy}
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : `${id}-first-error`
                  }
                  onBlur={field.handleBlur}
                  onChange={(event) => {
                    resetPreview()
                    field.handleChange(event.target.value)
                    form.setFieldValue("survivor_id", "")
                    if (
                      form.getFieldMeta("card_b_id")?.isBlurred ||
                      form.state.submissionAttempts > 0
                    )
                      void form.validateField("card_b_id", "blur")
                  }}
                />
                <FieldError
                  id={`${id}-first-error`}
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="card_b_id"
            validators={{
              onDynamic: previewFields.card_b_id
                .trim()
                .min(1, "Second Card ID is required.")
                .refine(
                  (value) =>
                    value.toLowerCase() !==
                    form.getFieldValue("card_a_id").trim().toLowerCase(),
                  "Choose two different Cards."
                ),
            }}
            listeners={{
              onChange: ({ fieldApi }) => {
                if (fieldApi.state.meta.isBlurred)
                  void fieldApi.validate("blur")
              },
            }}
          >
            {(field) => (
              <Field data-invalid={!field.state.meta.isValid}>
                <FieldLabel htmlFor={`${id}-second`}>Second Card ID</FieldLabel>
                <Input
                  id={`${id}-second`}
                  name={field.name}
                  className="dark:aria-invalid:border-destructive"
                  required
                  value={field.state.value}
                  disabled={busy}
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  aria-invalid={!field.state.meta.isValid}
                  aria-describedby={
                    field.state.meta.isValid ? undefined : `${id}-second-error`
                  }
                  onBlur={field.handleBlur}
                  onChange={(event) => {
                    resetPreview()
                    field.handleChange(event.target.value)
                    form.setFieldValue("survivor_id", "")
                  }}
                />
                <FieldError
                  id={`${id}-second-error`}
                  errors={field.state.meta.errors}
                />
              </Field>
            )}
          </form.Field>
          <form.Field
            name="survivor_id"
            validators={{ onDynamic: previewFields.survivor_id.unwrap() }}
          >
            {(field) => (
              <Field>
                <FieldLabel htmlFor={`${id}-survivor`}>
                  Surviving Card
                </FieldLabel>
                <select
                  id={`${id}-survivor`}
                  className={SELECT_CLASS}
                  value={field.state.value}
                  name={field.name}
                  aria-describedby={`${id}-survivor-description`}
                  onBlur={field.handleBlur}
                  disabled={busy}
                  onChange={(event) => {
                    resetPreview()
                    field.handleChange(event.target.value)
                  }}
                >
                  <option value="">
                    Use Asia preference, or choose a Card
                  </option>
                  {firstID.trim() && (
                    <option value={firstID.trim()}>
                      First Card: {firstID.trim()}
                    </option>
                  )}
                  {secondID.trim() && secondID.trim() !== firstID.trim() && (
                    <option value={secondID.trim()}>
                      Second Card: {secondID.trim()}
                    </option>
                  )}
                </select>
                <FieldDescription id={`${id}-survivor-description`}>
                  The uniquely eligible Asia-created Card must survive.
                  Otherwise, choose the survivor and preview again.
                </FieldDescription>
              </Field>
            )}
          </form.Field>
          <Field>
            <Button type="submit" disabled={busy}>
              {previewPending ? "Checking merge..." : "Preview merge"}
            </Button>
          </Field>
        </FieldGroup>
      </form>
      {snapshot && (
        <section aria-label="Merge preview" className="flex flex-col gap-4">
          <h3 className="text-lg font-medium">Merge preview</h3>
          <div className="grid gap-4 sm:grid-cols-2">
            {snapshot.cards?.map((card) => (
              <div
                key={card.id}
                className="flex min-w-0 flex-col gap-2 rounded-lg border p-4"
              >
                <p>
                  {!snapshot.survivor_id
                    ? "Choose a survivor"
                    : card.id === snapshot.survivor_id
                      ? "Survives"
                      : "Retires if merged"}
                </p>
                <MergeCardDetails card={card} />
              </div>
            ))}
          </div>
          {snapshot.sources?.length ? (
            <details open>
              <summary>Source evidence</summary>
              <div className="grid gap-4 sm:grid-cols-2">
                {snapshot.sources.map((source) => (
                  <Evidence key={source.id} evidence={source} />
                ))}
              </div>
            </details>
          ) : (
            <p>
              No source evidence is recorded. Check the printed designs before
              confirming.
            </p>
          )}
          {snapshot.proposed_outcome && (
            <details open>
              <summary>Proposed result: protected metadata and image</summary>
              <MergeCardDetails card={snapshot.proposed_outcome} />
            </details>
          )}
          <details open>
            <summary>Reference impacts (counts only)</summary>
            <p className="text-sm">
              Scan feedback keeps its owners and private photo links. Valid
              embeddings keep their image and model; unrelated catalog vectors
              are removed. Completed batches keep their original requests,
              images and results.
            </p>
            <dl className="grid grid-cols-[1fr_auto] gap-x-4 gap-y-1 text-sm">
              {Object.entries(snapshot.reference_counts ?? {}).map(
                ([name, count]) => (
                  <div key={name} className="contents">
                    <dt className="break-words">{name.replaceAll("_", " ")}</dt>
                    <dd>{count}</dd>
                  </div>
                )
              )}
            </dl>
          </details>
          {snapshot.blocked_reasons?.length ? (
            <FieldError>
              <p>Merge blocked:</p>
              <ul className="list-disc pl-5">
                {snapshot.blocked_reasons.map((reason) => (
                  <li key={reason}>{reason}</li>
                ))}
              </ul>
            </FieldError>
          ) : (
            <form
              ref={confirmationElement}
              noValidate
              aria-label="Confirm Card merge"
              onSubmit={async (event) => {
                event.preventDefault()
                event.stopPropagation()
                await confirmation.validateAllFields("submit")
                await confirmation.handleSubmit()
              }}
            >
              <FieldGroup>
                <confirmation.Field
                  name="same_print_confirmed"
                  validators={{
                    onDynamic: confirmationFields.same_print_confirmed.refine(
                      (value) => value,
                      "Check that both records show the same printed design."
                    ),
                  }}
                  listeners={{
                    onChange: ({ fieldApi }) => {
                      if (fieldApi.state.meta.isBlurred)
                        void fieldApi.validate("blur")
                    },
                  }}
                >
                  {(field) => (
                    <Field data-invalid={!field.state.meta.isValid}>
                      <Field orientation="horizontal">
                        <input
                          id={`${id}-same-print`}
                          type="checkbox"
                          name={field.name}
                          required
                          className="size-4 shrink-0 aria-invalid:outline aria-invalid:outline-destructive"
                          checked={field.state.value}
                          disabled={busy}
                          aria-invalid={!field.state.meta.isValid}
                          aria-describedby={
                            field.state.meta.isValid
                              ? `${id}-confirmation-description`
                              : `${id}-confirmation-description ${id}-same-print-error`
                          }
                          onBlur={field.handleBlur}
                          onChange={(event) =>
                            field.handleChange(event.target.checked)
                          }
                        />
                        <FieldLabel htmlFor={`${id}-same-print`}>
                          I checked both records: they show the same printed
                          design, Game, print edition and Expansion Set.
                        </FieldLabel>
                      </Field>
                      <FieldError
                        id={`${id}-same-print-error`}
                        errors={field.state.meta.errors}
                      />
                    </Field>
                  )}
                </confirmation.Field>
                <FieldDescription id={`${id}-confirmation-description`}>
                  This retires the duplicate Card and keeps repair history.
                  There is no automatic undo.
                </FieldDescription>
                <Field>
                  <Button
                    type="submit"
                    variant="destructive"
                    disabled={busy || !samePrint || !snapshot.survivor_id}
                  >
                    {confirmPending ? "Merging..." : "Confirm merge"}
                  </Button>
                </Field>
              </FieldGroup>
            </form>
          )}
        </section>
      )}
      {error && <FieldError>{error}</FieldError>}
      {saved && (
        <p role="status" className="break-words">
          {saved}
        </p>
      )}
    </div>
  )
}

function MergeCardDetails({ card }: { card: CardMergeCard }) {
  const image = httpsURL(card.image_url)
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <p className="font-medium">{card.name}</p>
      {image && (
        <img
          src={image.href}
          alt={`${card.name}, printed number ${card.local_id}`}
          width={240}
          height={336}
          loading="lazy"
          referrerPolicy="no-referrer"
          className="max-w-full object-contain"
        />
      )}
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm [&_dd]:break-all">
        <dt>Card ID</dt>
        <dd>{card.id}</dd>
        <dt>Printed number</dt>
        <dd>{card.local_id}</dd>
        <dt>Game</dt>
        <dd>{card.game_id}</dd>
        <dt>Source locale</dt>
        <dd>{card.locale_id}</dd>
        <dt>Expansion Set</dt>
        <dd>{card.expansion_set_id}</dd>
        <dt>Created by</dt>
        <dd>{card.created_by}</dd>
        <dt>Metadata owner</dt>
        <dd>{card.updated_by}</dd>
        <dt>Category</dt>
        <dd>{card.category}</dd>
        <dt>Rarity</dt>
        <dd>{card.rarity_id}</dd>
        <dt>Illustrator</dt>
        <dd>{card.illustrator || "None"}</dd>
        <dt>Tags</dt>
        <dd>{card.tags?.join(", ") || "None"}</dd>
        <dt>Attributes</dt>
        <dd>{JSON.stringify(card.attributes)}</dd>
        <dt>Image version</dt>
        <dd>{card.image_version || "None"}</dd>
      </dl>
    </div>
  )
}
