import { useId, useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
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
  const id = useId()
  const queryClient = useQueryClient()
  const [firstID, setFirstID] = useState("")
  const [secondID, setSecondID] = useState("")
  const [survivorID, setSurvivorID] = useState("")
  const [snapshot, setSnapshot] = useState<CardMergePreview | null>(null)
  const [samePrint, setSamePrint] = useState(false)
  const [error, setError] = useState("")
  const [saved, setSaved] = useState("")

  function resetPreview() {
    setSnapshot(null)
    setSamePrint(false)
    setError("")
    setSaved("")
  }

  const preview = useMutation({
    mutationFn: async () => {
      const response = await previewCardMerge({
        card_a_id: firstID.trim(),
        card_b_id: secondID.trim(),
        survivor_id: survivorID || undefined,
      })
      if (response.status !== 200)
        throw new Error(response.data.detail || "Could not preview the merge.")
      return response.data.data
    },
    onSuccess: (data) => {
      setSnapshot(data)
    },
    onError: (failure) => setError(failure.message),
  })

  const confirm = useMutation({
    mutationFn: async () => {
      if (!snapshot?.survivor_id || !samePrint)
        throw new Error("Preview and confirm the same printed design first.")
      const response = await confirmCardMerge({
        card_a_id: firstID.trim(),
        card_b_id: secondID.trim(),
        survivor_id: survivorID || undefined,
        preview_token: snapshot.preview_token,
        same_print_confirmed: true,
      })
      if (response.status !== 200) {
        setSnapshot(null)
        setSamePrint(false)
        throw new Error(
          response.data.detail || "Could not merge. Preview the pair again."
        )
      }
      return response.data.data
    },
    onSuccess: (data) => {
      setSnapshot(null)
      setSamePrint(false)
      setSaved(
        `Merge saved. Surviving Card: ${data.survivor_id}. Repair history: ${data.repair_id}.`
      )
      void queryClient.invalidateQueries()
    },
    onError: (failure) => setError(failure.message),
  })
  const busy = preview.isPending || confirm.isPending

  return (
    <div className="flex flex-col gap-6">
      <form
        aria-label="Preview Card merge"
        onSubmit={(event) => {
          event.preventDefault()
          resetPreview()
          preview.mutate()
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
          <Field>
            <FieldLabel htmlFor={`${id}-first`}>First Card ID</FieldLabel>
            <Input
              id={`${id}-first`}
              required
              value={firstID}
              disabled={busy}
              onChange={(event) => {
                resetPreview()
                setFirstID(event.target.value)
                setSurvivorID("")
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-second`}>Second Card ID</FieldLabel>
            <Input
              id={`${id}-second`}
              required
              value={secondID}
              disabled={busy}
              onChange={(event) => {
                resetPreview()
                setSecondID(event.target.value)
                setSurvivorID("")
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-survivor`}>Surviving Card</FieldLabel>
            <select
              id={`${id}-survivor`}
              className={SELECT_CLASS}
              value={survivorID}
              disabled={busy}
              onChange={(event) => {
                resetPreview()
                setSurvivorID(event.target.value)
              }}
            >
              <option value="">Use Asia preference, or choose a Card</option>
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
            <FieldDescription>
              The uniquely eligible Asia-created Card must survive. Otherwise,
              choose the survivor and preview again.
            </FieldDescription>
          </Field>
          <Field>
            <Button type="submit" disabled={busy}>
              {preview.isPending ? "Checking merge..." : "Preview merge"}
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
            <div role="alert">
              <p>Merge blocked:</p>
              <ul className="list-disc pl-5">
                {snapshot.blocked_reasons.map((reason) => (
                  <li key={reason}>{reason}</li>
                ))}
              </ul>
            </div>
          ) : (
            <FieldGroup>
              <Field orientation="horizontal">
                <input
                  id={`${id}-same-print`}
                  type="checkbox"
                  checked={samePrint}
                  disabled={busy}
                  onChange={(event) => setSamePrint(event.target.checked)}
                />
                <FieldLabel htmlFor={`${id}-same-print`}>
                  I checked both records: they show the same printed design,
                  Game, print edition and Expansion Set.
                </FieldLabel>
              </Field>
              <FieldDescription>
                This retires the duplicate Card and keeps repair history. There
                is no automatic undo.
              </FieldDescription>
              <Field>
                <Button
                  type="button"
                  variant="destructive"
                  disabled={busy || !samePrint || !snapshot.survivor_id}
                  onClick={() => {
                    setError("")
                    confirm.mutate()
                  }}
                >
                  {confirm.isPending ? "Merging..." : "Confirm merge"}
                </Button>
              </Field>
            </FieldGroup>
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
