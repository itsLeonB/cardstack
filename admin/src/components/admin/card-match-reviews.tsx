import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Button } from "@/components/ui/button"
import {
  listAdminCardSourceRecords,
  resolveAdminCardSourceRecord,
} from "@/generated/endpoints/admin/admin"
import type {
  CardSourceRecord,
  CardDuplicateCandidate,
} from "@/generated/models"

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
  evidence: Pick<
    CardDuplicateCandidate,
    | "source"
    | "number"
    | "name"
    | "imageUrl"
    | "referenceUrl"
    | "upstreamId"
    | "reason"
  >
}) {
  const label = `${sourceName(evidence.source)} ${evidence.number}: ${evidence.name}`
  const image = httpsURL(evidence.imageUrl)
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
      {image ? (
        <img
          src={image.href}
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
        <dt>Source ID</dt>
        <dd className="break-all">{evidence.upstreamId}</dd>
        <dt>Printed number</dt>
        <dd>{evidence.number}</dd>
        <dt>Reason</dt>
        <dd className="break-words">{evidence.reason}</dd>
      </dl>
      {reference?.hostname === sourceHost ? (
        <a
          href={reference.href}
          target="_blank"
          rel="noopener noreferrer"
          className="text-foreground underline"
        >
          Source page: {sourceName(evidence.source)} {evidence.upstreamId}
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

export function CardMatchReviews({ setId }: { setId: string }) {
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
        throw new Error(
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
    queryKey: ["card-source-records", setId],
    queryFn: async ({ signal }) => {
      const response = await listAdminCardSourceRecords(
        { expansionSetId: setId },
        { signal }
      )
      if (response.status !== 200)
        throw new Error("Could not load Card Match Reviews.")
      return response.data.data
    },
  })
  const saved =
    query.data?.filter(
      (record) =>
        (record.decision === "same" || record.decision === "different") &&
        record.reason !== "card-merge-required"
    ) ?? []
  const pending =
    query.data?.filter(
      (record) =>
        !saved.includes(record) &&
        (record.reason ||
          !record.cardId ||
          (!record.decision &&
            record.candidates?.some(
              (candidate) =>
                candidate.cardId && candidate.cardId !== record.cardId
            )))
    ) ?? []
  const reviewCount = pending.filter(
    (record) => record.work === "review"
  ).length

  return (
    <section aria-label="Card Match Reviews" className="flex flex-col gap-4">
      <h3 className="text-lg font-medium">Card Match Reviews</h3>
      <p>
        Confirm a link, create a distinct Card, or leave the source pending.
        Existing Cards need a guarded Card Merge; this action never moves
        holdings.
      </p>
      {resolution.isSuccess ? <p role="status">Decision saved.</p> : null}
      {query.isPending ? (
        <p role="status">Loading Card Match Reviews...</p>
      ) : query.isError ? (
        <p role="alert">Could not load Card Match Reviews.</p>
      ) : (
        <>
          <p role="status">
            {pending.length} pending records: {reviewCount} for review,{" "}
            {pending.length - reviewCount} awaiting retry.
          </p>
          {pending.length === 0 ? (
            <p>No pending source records in this set.</p>
          ) : (
            <ul className="flex flex-col gap-6">
              {pending.map((record) => (
                <li
                  key={record.id}
                  className="flex flex-col gap-4 rounded-lg border p-4"
                >
                  <p className="font-medium">
                    {record.work === "review"
                      ? "Awaiting Admin review"
                      : "Awaiting comparison or metadata retry"}
                  </p>
                  {record.cardId ? (
                    <p>
                      Accepted Card: {record.cardId}; set:{" "}
                      {record.acceptedExpansionSetId}; number:{" "}
                      {record.acceptedNumber}.
                    </p>
                  ) : null}
                  <div className="grid gap-6 sm:grid-cols-2">
                    <Evidence evidence={record} />
                    <div className="flex flex-col gap-4">
                      {record.candidates?.length ? (
                        record.candidates.map((candidate, index) => (
                          <div
                            key={`${candidate.source}-${candidate.upstreamId}-${index}`}
                            className="flex flex-col gap-3"
                          >
                            <Evidence evidence={candidate} />
                            {candidate.cardId &&
                            candidate.cardId !== record.cardId &&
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
                                Resolve this candidate as a distinct Card first
                                if it is the match.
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
                  {record.reason === "card-merge-required" ? (
                    <div className="flex flex-col gap-2">
                      <p role="status">
                        Card Merge required. Both Cards and their holdings stay
                        unchanged.
                      </p>
                      <p className="break-all">
                        Merge pair: {record.cardId} and {record.decisionCardId}.
                      </p>
                      <a
                        href="/cards#merge-card-heading"
                        className="text-foreground underline"
                      >
                        Open Card merge
                      </a>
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
                      {record.reason === "metadata-unavailable"
                        ? "Identity approved; source metadata needs a retry."
                        : "A same-Card proposal needs a guarded Card Merge; it will not move source links."}
                    </p>
                  )}
                  {resolution.isError &&
                  resolution.variables.record.id === record.id ? (
                    <p role="alert">{resolution.error.message}</p>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
          {saved.length ? (
            <details>
              <summary>Saved decisions ({saved.length})</summary>
              <ul className="flex flex-col gap-6">
                {saved.map((record) => (
                  <li
                    key={record.id}
                    className="flex flex-col gap-4 rounded-lg border p-4"
                  >
                    <p>
                      Saved decision:{" "}
                      {record.decision === "same"
                        ? "same Card"
                        : "different Card"}
                      .
                    </p>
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
                      <p role="alert">{resolution.error.message}</p>
                    ) : null}
                  </li>
                ))}
              </ul>
            </details>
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
