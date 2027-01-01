import { useEffect, useId, useRef, useState } from "react"
import type { RefObject } from "react"
import { SELECT_CLASS } from "@/components/admin/form-shared"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { useListCatalogSeries } from "@/generated/endpoints/catalog/catalog"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Button } from "@/components/ui/button"
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import {
  listAdminCardMatchReviews,
  resolveAdminCardSourceRecord,
  previewAdminCardMatchReviews,
  resolveAdminCardMatchReviews,
} from "@/generated/endpoints/admin/admin"
import type {
  CardSourceRecord,
  CardDuplicateCandidate,
  CardReviewBatchResult,
} from "@/generated/models"

class ReviewFailure extends Error {}

function sourceName(source: string) {
  if (source === "pokemon-asia") return "Asia"
  if (source === "tcgcollector") return "Collector"
  return source
}

export function httpsURL(value?: string) {
  if (!value) return undefined
  try {
    const url = new URL(value)
    return url.protocol === "https:" && !url.username && !url.password
      ? url
      : undefined
  } catch {
    return undefined
  }
}

export function Evidence({
  evidence,
}: {
  evidence: Pick<CardDuplicateCandidate, "number" | "name"> &
    Partial<CardDuplicateCandidate>
}) {
  const label =
    `${sourceName(evidence.source ?? "")} ${evidence.number}: ${evidence.name}`.trim()
  const image = httpsURL(evidence.imageUrl)
  const [failedImage, setFailedImage] = useState<string>()
  const reference = httpsURL(evidence.referenceUrl)
  const sourceHost =
    evidence.source === "pokemon-asia"
      ? "asia.pokemon-card.com"
      : evidence.source === "tcgcollector"
        ? "www.tcgcollector.com"
        : ""
  return (
    <figure className="flex min-w-0 flex-col gap-2">
      <figcaption className="font-medium">{label}</figcaption>
      {image && failedImage !== image.href ? (
        <img
          src={image.href}
          onError={() => setFailedImage(image.href)}
          alt={label}
          width={240}
          height={336}
          loading="lazy"
          referrerPolicy="no-referrer"
          className="max-w-full object-contain"
        />
      ) : (
        <p>Image unavailable.</p>
      )}
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
        {evidence.upstreamId ? (
          <>
            <dt>Source ID</dt>
            <dd className="break-all">{evidence.upstreamId}</dd>
          </>
        ) : null}
        <dt>Printed number</dt>
        <dd>{evidence.number}</dd>
        {evidence.reason ? (
          <>
            <dt>Reason</dt>
            <dd className="break-words">{evidence.reason}</dd>
          </>
        ) : null}
      </dl>
      {reference?.hostname === sourceHost ? (
        <a
          href={reference.href}
          target="_blank"
          rel="noopener noreferrer"
          className="text-foreground underline"
        >
          Source page: {sourceName(evidence.source ?? "")} {evidence.upstreamId}
        </a>
      ) : null}
    </figure>
  )
}

function DecisionHistory({ record }: { record: CardSourceRecord }) {
  if (!record.decisionHistory?.length) return null
  return (
    <details>
      <summary>Decision history ({record.decisionHistory.length})</summary>
      <ol className="flex flex-col gap-4">
        {record.decisionHistory.map((history, index) => (
          <li
            key={`${history.reviewVersion}-${index}`}
            className="flex flex-col gap-3"
          >
            <p>
              Prior decision: {history.decision}; chosen Card:{" "}
              {history.cardId || "none"}.
            </p>
            <p>
              Observed set: {history.expansionSetId}. Accepted Card:{" "}
              {history.acceptedCardId || "none"}; set:{" "}
              {history.acceptedExpansionSetId || "none"}; number:{" "}
              {history.acceptedNumber}.
            </p>
            {history.acceptedCard ? (
              <p>
                Accepted values: {history.acceptedCard.Name}; number:{" "}
                {history.acceptedCard.LocalID}.
              </p>
            ) : null}
            <Evidence evidence={history} />
            {history.candidates?.map((candidate, candidateIndex) => (
              <Evidence
                key={`${candidate.sourceRecordId}-${candidateIndex}`}
                evidence={candidate}
              />
            ))}
          </li>
        ))}
      </ol>
    </details>
  )
}

function BulkReviewActions({
  setId,
  setLabel,
  disabled,
  onSaved,
  setName,
  finalFocus,
}: {
  setId: string
  setLabel: string
  disabled: boolean
  onSaved: (result: CardReviewBatchResult) => void
  setName: (id: string) => string
  finalFocus?: RefObject<HTMLSelectElement | null>
}) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const descriptionId = useId()
  const errorId = useId()
  const active = useRef(true)
  useEffect(() => {
    active.current = true
    return () => {
      active.current = false
    }
  }, [])
  const cancelRef = useRef<HTMLButtonElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const preview = useMutation({
    mutationFn: async (decision: "same" | "different") => {
      const response = await previewAdminCardMatchReviews({
        expansionSetId: setId,
        decision,
      })
      if (response.status !== 200)
        throw new ReviewFailure(
          response.data.detail || "Could not preview the reviews."
        )
      return { ...response.data.data, decision }
    },
  })
  const resolution = useMutation({
    mutationFn: async () => {
      const batch = preview.data!
      const response = await resolveAdminCardMatchReviews({
        expansionSetId: batch.expansionSetId,
        decision: batch.decision,
        version: batch.version,
      })
      if (response.status !== 200)
        throw new ReviewFailure(
          response.data.detail ||
            "Could not save the reviews. Close and preview again."
        )
      return response.data.data
    },
    onSuccess: (result) => {
      if (active.current) {
        onSaved(result)
        setOpen(false)
      }
      return queryClient.invalidateQueries({
        queryKey: ["card-source-records"],
      })
    },
  })
  const busy = disabled || preview.isPending || resolution.isPending
  const batch = preview.data
  const error = preview.error ?? resolution.error
  return (
    <div className="flex flex-col gap-3">
      <p>
        Apply to reviews that still need a decision for this Expansion Set,
        across all pages and hold reasons. Saved decisions and follow-up rows
        stay unchanged.
      </p>
      <div className="flex flex-wrap gap-3">
        <Button
          type="button"
          disabled={busy}
          onClick={(event) => {
            triggerRef.current = event.currentTarget
            resolution.reset()
            setOpen(true)
            preview.mutate("same")
          }}
        >
          Confirm all as same Card
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={(event) => {
            triggerRef.current = event.currentTarget
            resolution.reset()
            setOpen(true)
            preview.mutate("different")
          }}
        >
          Create different cards for all
        </Button>
      </div>
      <AlertDialog
        open={open}
        onOpenChange={(value) => {
          if (!resolution.isPending) setOpen(value)
        }}
      >
        <AlertDialogContent
          aria-describedby={
            error ? `${descriptionId} ${errorId}` : descriptionId
          }
          initialFocus={cancelRef}
          finalFocus={finalFocus ?? triggerRef}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>
              {preview.variables === "same"
                ? "Confirm all as same Card?"
                : "Create different cards for all?"}
            </AlertDialogTitle>
            <AlertDialogDescription id={descriptionId}>
              {setLabel}:{" "}
              {batch
                ? batch.count > 0
                  ? `${batch.count} reviews still need a decision across all pages and hold reasons.`
                  : "No reviews still need a decision. Follow-up rows remain in Pending reviews."
                : "Preparing reviews that still need a decision."}{" "}
              Saved decisions stay unchanged. If any review changed or fails,
              nothing saves.
            </AlertDialogDescription>
          </AlertDialogHeader>
          {preview.isPending ? (
            <p role="status">Preparing all reviews...</p>
          ) : null}
          {batch?.decision === "same" ? (
            <p>
              The first valid target can be wrong. Check each chosen Card below.
              Card Merge stays separate.
            </p>
          ) : null}
          <ol className="flex max-h-64 flex-col gap-3 overflow-y-auto">
            {batch?.reviews?.map(({ review, target }) => (
              <li key={review.id} className="break-words">
                {review.name} ({review.number}; {review.source}{" "}
                {review.upstreamId})
                {target ? (
                  <p>
                    Chosen Card: {target.name} ({target.localId}; {target.id})
                  </p>
                ) : (
                  <>
                    <p>
                      Create a separate Card in {setName(review.expansionSetId)}
                      .
                    </p>
                    {review.expansionSetId !== setId ? (
                      <p>Different from the selected Expansion Set.</p>
                    ) : null}
                  </>
                )}
              </li>
            ))}
          </ol>
          {error ? (
            <FieldError id={errorId}>
              {error instanceof ReviewFailure
                ? error.message
                : preview.error
                  ? "Could not preview the reviews."
                  : "Could not save the reviews. Close and preview again."}
            </FieldError>
          ) : null}
          <AlertDialogFooter>
            <AlertDialogCancel
              ref={cancelRef}
              type="button"
              disabled={resolution.isPending}
            >
              Cancel
            </AlertDialogCancel>
            <Button
              type="button"
              disabled={
                busy ||
                !batch ||
                batch.count === 0 ||
                preview.isError ||
                resolution.isError
              }
              onClick={() => resolution.mutate()}
            >
              {resolution.isPending
                ? "Saving all reviews..."
                : batch
                  ? `Confirm ${batch.count} reviews`
                  : "Confirm reviews"}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

export function CardMatchReviews({
  setId,
  setLabel,
}: {
  setId?: string
  setLabel?: string
}) {
  const errorId = useId()
  const [expansionSet, setExpansionSet] = useState("")
  const setPickerRef = useRef<HTMLSelectElement>(null)
  const [reason, setReason] = useState("")
  const [view, setView] = useState<"pending" | "saved">("pending")
  const [page, setPage] = useState(1)
  const [bulkSaved, setBulkSaved] = useState<CardReviewBatchResult | null>(null)
  const bulkResults = bulkSaved?.reviews ?? []
  const setsQuery = useListCatalogSeries({ query: { enabled: !setId } })
  const browse =
    setsQuery.data?.status === 200 ? setsQuery.data.data.data : undefined
  const sets = [
    ...(browse?.series ?? []).flatMap((series) => series.expansionSets ?? []),
    ...(browse?.ungroupedExpansionSets ?? []),
  ]
  const setName = (id: string) => {
    const set = sets.find((item) => item.id === id)
    return set ? `${set.name} (${set.code})` : id
  }
  const queryClient = useQueryClient()
  const resolution = useMutation({
    mutationFn: async ({
      record,
      decision,
      cardId,
    }: {
      record: CardSourceRecord
      decision: "same" | "different" | "pending" | "reopen"
      cardId?: string
    }) => {
      const response = await resolveAdminCardSourceRecord(record.id, {
        expansionSetId: record.expansionSetId,
        reviewVersion: record.reviewVersion,
        decision,
        cardId,
      })
      if (response.status !== 200)
        throw new ReviewFailure(
          response.data.detail ||
            "Could not save the review. Refresh reviews and try again."
        )
      return response.data.data
    },
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: ["card-source-records"],
      }),
  })
  const query = useQuery({
    queryKey: ["card-source-records", setId, expansionSet, reason, view, page],
    queryFn: async ({ signal }) => {
      const response = await listAdminCardMatchReviews(
        {
          expansionSetId: setId || expansionSet || undefined,
          reason: reason || undefined,
          view,
          page,
          limit: 20,
        },
        { signal }
      )
      if (response.status !== 200)
        throw new Error("Could not load Card Match Reviews.")
      return response.data
    },
  })
  const meta = query.data?.meta
  const setCounts = meta?.expansionSets
  const [lastSetCounts, setLastSetCounts] = useState(setCounts)
  if (setCounts && setCounts !== lastSetCounts) setLastSetCounts(setCounts)
  const eligibleSets =
    (setCounts ?? lastSetCounts)?.filter((set) => set[view] > 0) ?? []
  if (
    !setId &&
    expansionSet &&
    meta &&
    query.isFetchedAfterMount &&
    query.isSuccess &&
    !query.isFetching &&
    !eligibleSets.some((set) => set.expansionSetId === expansionSet)
  ) {
    setExpansionSet("")
    setPage(1)
  }
  const records = query.data?.data ?? []
  const pending = view === "pending" ? records : []
  const decisions = view === "saved" ? records : []
  const pendingCount = meta?.pending ?? 0
  const savedCount = meta?.saved ?? 0
  const reasons = [
    ...new Set([reason, ...(meta?.reasons ?? [])].filter(Boolean)),
  ].sort()
  const pages = Math.max(1, Math.ceil((meta?.total ?? 0) / (meta?.limit ?? 20)))
  if (
    meta &&
    page !== meta.page &&
    query.isFetchedAfterMount &&
    query.isSuccess &&
    !query.isFetching
  )
    setPage(meta.page)

  return (
    <section aria-label="Card Match Reviews" className="flex flex-col gap-4">
      <h2 className="text-lg font-medium">Card Match Reviews</h2>
      <p>
        Confirm a link, create a distinct Card, or leave the source pending.
        Existing Cards need a guarded Card Merge; this action never moves
        holdings.
      </p>
      <FieldGroup className="sm:flex-row">
        <Field>
          <FieldLabel htmlFor="review-view">View</FieldLabel>
          <select
            id="review-view"
            className={SELECT_CLASS}
            value={view}
            onChange={(event) => {
              setView(event.target.value === "saved" ? "saved" : "pending")
              setPage(1)
            }}
          >
            <option value="pending">Pending reviews ({pendingCount})</option>
            <option value="saved">Saved decisions ({savedCount})</option>
          </select>
        </Field>
        {!setId ? (
          <Field>
            <FieldLabel htmlFor="review-expansion-set">
              Expansion Set
            </FieldLabel>
            <select
              id="review-expansion-set"
              ref={setPickerRef}
              className={SELECT_CLASS}
              value={expansionSet}
              onChange={(event) => {
                setExpansionSet(event.target.value)
                setPage(1)
              }}
            >
              <option value="">All Expansion Sets</option>
              {sets
                .filter(
                  (set) =>
                    set.id === expansionSet ||
                    eligibleSets.some(
                      (eligible) => eligible.expansionSetId === set.id
                    )
                )
                .map((set) => (
                  <option key={set.id} value={set.id}>
                    {set.name} ({set.code})
                  </option>
                ))}
            </select>
          </Field>
        ) : null}
        <Field>
          <FieldLabel htmlFor="review-reason">Hold reason</FieldLabel>
          <select
            id="review-reason"
            disabled={view === "saved"}
            className={SELECT_CLASS}
            value={reason}
            onChange={(event) => {
              setReason(event.target.value)
              setPage(1)
            }}
          >
            <option value="">All hold reasons</option>
            {reasons.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
        </Field>
      </FieldGroup>
      {!setId &&
      (setsQuery.isError ||
        (setsQuery.data && setsQuery.data.status !== 200)) ? (
        <FieldError>
          Could not load Expansion Set names.{" "}
          <Button variant="outline" onClick={() => void setsQuery.refetch()}>
            Retry Expansion Sets
          </Button>
        </FieldError>
      ) : null}
      {view === "pending" && (setId || expansionSet) ? (
        <BulkReviewActions
          key={setId || expansionSet}
          setId={setId || expansionSet}
          setLabel={setLabel || setName(setId || expansionSet)}
          onSaved={setBulkSaved}
          setName={setName}
          finalFocus={setId ? undefined : setPickerRef}
          disabled={
            resolution.isPending || query.isFetching || !query.isSuccess
          }
        />
      ) : null}
      {bulkSaved !== null ? (
        <section
          aria-label="Bulk review results"
          className="flex flex-col gap-3"
        >
          <p role="status">
            {bulkSaved.count} decisions saved.{" "}
            {bulkResults.filter((record) => record.work === "review").length}{" "}
            need follow-up.
          </p>
          <details>
            <summary>Review results</summary>
            <ol className="flex max-h-64 flex-col gap-3 overflow-y-auto">
              {bulkResults.map((record) => (
                <li key={record.id}>
                  <p>
                    {record.name} ({record.source} {record.upstreamId})
                  </p>
                  <p>Expansion Set: {setName(record.expansionSetId)}</p>
                  <p>
                    {record.reason === "card-merge-required"
                      ? "Card Merge required; Cards stay separate."
                      : record.work === "review"
                        ? "Further review required."
                        : record.decision === "different"
                          ? "Separate Card created."
                          : "Same Card confirmed."}
                  </p>
                </li>
              ))}
            </ol>
          </details>
        </section>
      ) : null}
      {resolution.isSuccess ? <p role="status">Decision saved.</p> : null}
      {query.isPending ? (
        <p role="status">Loading Card Match Reviews...</p>
      ) : query.isError ? (
        <FieldError>Could not load Card Match Reviews.</FieldError>
      ) : (
        <>
          <p role="status">
            {pendingCount} pending reviews remaining ({meta?.pendingAll ?? 0}{" "}
            across all sets in this queue).
          </p>
          {view === "pending" &&
            (pending.length === 0 ? (
              <p>No pending Card Match Reviews match these filters.</p>
            ) : (
              <ul className="flex flex-col gap-6">
                {pending.map((record) => (
                  <li
                    key={record.id}
                    aria-describedby={
                      resolution.isError &&
                      resolution.variables.record.id === record.id
                        ? `${errorId}-${record.id}`
                        : undefined
                    }
                    className="flex flex-col gap-4 rounded-lg border p-4"
                  >
                    <p className="font-medium">Awaiting Admin review</p>
                    {record.cardId ? (
                      <p>
                        Accepted Card: {record.cardId}; set:{" "}
                        {record.acceptedExpansionSetId}; number:{" "}
                        {record.acceptedNumber}.
                      </p>
                    ) : null}
                    <p>Expansion Set: {setName(record.expansionSetId)}</p>
                    <div className="grid gap-6 sm:grid-cols-2">
                      <div className="flex flex-col gap-3">
                        <h3>Source evidence</h3>
                        <Evidence evidence={record} />
                      </div>
                      <div className="flex flex-col gap-4">
                        {record.acceptedCard ? (
                          <section
                            aria-label="Accepted Card evidence"
                            className="flex flex-col gap-3"
                          >
                            <h3>Accepted Card evidence</h3>
                            <p>
                              Current catalog Card, before applying this source
                              observation.
                            </p>
                            <p>
                              Expansion Set:{" "}
                              {setName(record.acceptedCard.expansionSetId)}
                            </p>
                            <Evidence
                              evidence={{
                                number: record.acceptedCard.localId,
                                name: record.acceptedCard.name,
                                imageUrl: record.acceptedCard.imageUrl,
                              }}
                            />
                          </section>
                        ) : null}
                        <h3>Candidate evidence</h3>
                        {record.candidates?.length ? (
                          record.candidates.map((candidate, index) => (
                            <div
                              key={`${candidate.source}-${candidate.upstreamId}-${index}`}
                              className="flex flex-col gap-3"
                            >
                              <p>
                                Expansion Set:{" "}
                                {candidate.expansionSetId
                                  ? setName(candidate.expansionSetId)
                                  : "Not recorded"}
                              </p>
                              <Evidence evidence={candidate} />
                              {candidate.cardId &&
                              candidate.cardId !== record.cardId &&
                              (!record.cardId ||
                                !record.acceptedExpansionSetId ||
                                record.acceptedExpansionSetId ===
                                  record.expansionSetId) &&
                              record.reason !== "card-merge-required" &&
                              (!record.cardId ||
                                !record.decision ||
                                record.decision === "pending") ? (
                                <Button
                                  type="button"
                                  disabled={
                                    resolution.isPending || query.isFetching
                                  }
                                  onClick={() =>
                                    resolution.mutate({
                                      record,
                                      decision: "same",
                                      cardId: candidate.cardId,
                                    })
                                  }
                                >
                                  Confirm same Card
                                </Button>
                              ) : !candidate.cardId ? (
                                <p>
                                  Resolve this candidate as a distinct Card
                                  first if it is the match.
                                </p>
                              ) : null}
                            </div>
                          ))
                        ) : (
                          <p>No likely candidate evidence is available yet.</p>
                        )}
                      </div>
                    </div>
                    <DecisionHistory record={record} />
                    {record.decision === "same" ||
                    record.decision === "different" ? (
                      <Button
                        type="button"
                        variant="outline"
                        disabled={resolution.isPending || query.isFetching}
                        onClick={() =>
                          resolution.mutate({ record, decision: "reopen" })
                        }
                      >
                        Reopen decision
                      </Button>
                    ) : null}
                    {record.reason === "card-merge-required" ? (
                      <div className="flex flex-col gap-2">
                        <p role="status">
                          {record.acceptedExpansionSetId &&
                          record.acceptedExpansionSetId !==
                            record.expansionSetId
                            ? "This same-Card proposal needs individual review. Both Cards and their holdings stay unchanged."
                            : "Card Merge required. Both Cards and their holdings stay unchanged."}
                        </p>
                        <p className="break-all">
                          Merge pair: {record.cardId} and{" "}
                          {record.decisionCardId}.
                        </p>
                        {record.acceptedExpansionSetId &&
                        record.acceptedExpansionSetId !==
                          record.expansionSetId ? (
                          <p>
                            This saved pair spans different Expansion Sets.
                            Reopen the decision to review this source again.
                          </p>
                        ) : (
                          <a
                            href="/cards#merge-card-heading"
                            className="text-foreground underline"
                          >
                            Open Card merge
                          </a>
                        )}
                      </div>
                    ) : !record.cardId ||
                      record.decision === "pending" ||
                      (!record.decision && record.work === "review") ? (
                      <div className="flex flex-wrap gap-3">
                        {record.cardId &&
                        record.acceptedExpansionSetId ===
                          record.expansionSetId ? (
                          <Button
                            type="button"
                            disabled={resolution.isPending || query.isFetching}
                            onClick={() =>
                              resolution.mutate({
                                record,
                                decision: "same",
                                cardId: record.cardId,
                              })
                            }
                          >
                            Confirm correction to accepted Card
                          </Button>
                        ) : null}
                        <Button
                          type="button"
                          variant="outline"
                          disabled={resolution.isPending || query.isFetching}
                          onClick={() =>
                            resolution.mutate({ record, decision: "different" })
                          }
                        >
                          Create a different Card
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          disabled={resolution.isPending || query.isFetching}
                          onClick={() =>
                            resolution.mutate({ record, decision: "pending" })
                          }
                        >
                          Leave pending
                        </Button>
                      </div>
                    ) : (
                      <p>
                        Reopen the saved decision in Saved decisions before
                        reviewing changed evidence.
                      </p>
                    )}
                    {resolution.isError &&
                    resolution.variables.record.id === record.id ? (
                      <FieldError id={`${errorId}-${record.id}`}>
                        {resolution.error instanceof ReviewFailure
                          ? resolution.error.message
                          : "Could not save the review. Refresh reviews and try again."}
                      </FieldError>
                    ) : null}
                  </li>
                ))}
              </ul>
            ))}
          <nav
            aria-label="Card Match Review pages"
            className="flex items-center gap-3"
          >
            <Button
              variant="outline"
              disabled={page <= 1 || query.isFetching}
              onClick={() => setPage(page - 1)}
            >
              Previous
            </Button>
            <span>{`Page ${page} of ${pages}`}</span>
            <Button
              variant="outline"
              disabled={page >= pages || query.isFetching}
              onClick={() => setPage(page + 1)}
            >
              Next
            </Button>
          </nav>
          {view === "saved" ? (
            <section aria-label="Saved decisions">
              <h3>Saved decisions ({savedCount})</h3>
              {decisions.length === 0 ? (
                <p>No saved decisions match these filters.</p>
              ) : null}
              <ul className="flex flex-col gap-6">
                {decisions.map((record) => (
                  <li
                    key={record.id}
                    aria-describedby={
                      resolution.isError &&
                      resolution.variables.record.id === record.id
                        ? `${errorId}-${record.id}`
                        : undefined
                    }
                    className="flex flex-col gap-4 rounded-lg border p-4"
                  >
                    <p>
                      Saved decision:{" "}
                      {record.decision === "same"
                        ? "same Card"
                        : "different Card"}
                      .
                    </p>
                    <p>Expansion Set: {setName(record.expansionSetId)}</p>
                    <Evidence evidence={record} />
                    <DecisionHistory record={record} />
                    <p>
                      Reopening holds the source observation for review. The
                      accepted Card and its holdings stay unchanged.
                    </p>
                    <Button
                      type="button"
                      variant="outline"
                      disabled={resolution.isPending || query.isFetching}
                      onClick={() =>
                        resolution.mutate({ record, decision: "reopen" })
                      }
                    >
                      Reopen decision
                    </Button>
                    {resolution.isError &&
                    resolution.variables.record.id === record.id ? (
                      <FieldError id={`${errorId}-${record.id}`}>
                        {resolution.error instanceof ReviewFailure
                          ? resolution.error.message
                          : "Could not save the review. Refresh reviews and try again."}
                      </FieldError>
                    ) : null}
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
        </>
      )}
      <Button
        type="button"
        variant="outline"
        disabled={query.isFetching}
        onClick={() => void query.refetch()}
      >
        {query.isError ? "Retry reviews" : "Refresh reviews"}
      </Button>
    </section>
  )
}
