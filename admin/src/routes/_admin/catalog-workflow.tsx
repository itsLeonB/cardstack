import { toast } from "sonner"
import { FieldError } from "@/components/ui/field"
import type { CatalogRunView } from "@/generated/models/catalogRunView"
import { useEffect, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { Link, createFileRoute } from "@tanstack/react-router"
import { CatalogRunHistory } from "@/components/admin/catalog-run-history"
import { CatalogAttemptOverview } from "@/components/admin/catalog-attempt-overview"
import { PageContainer } from "@/components/layout/page-container"
import { PageHeader } from "@/components/layout/page-header"
import { CatalogFailureDetails } from "@/components/catalog-failure-details"
import { Button } from "@/components/ui/button"
import {
  getGetCatalogRunQueryKey,
  useGetCatalogRun,
  useStartCatalogRun,
  useRetryCatalogRun,
  useCheckCatalogWorker,
  usePreviewCatalogRestart,
} from "@/generated/endpoints/admin/admin"
import type { startCatalogRun } from "@/generated/endpoints/admin/admin"
import type { GetCatalogRunParams } from "@/generated/models/getCatalogRunParams"
import type { CatalogRunRetryInputBody } from "@/generated/models/catalogRunRetryInputBody"
import type { CatalogIngestionOutcomes } from "@/generated/models/catalogIngestionOutcomes"
import { pageHead } from "@/lib/site"

export const Route = createFileRoute("/_admin/catalog-workflow")({
  head: () => pageHead("Catalog workflow"),
  validateSearch: (search): GetCatalogRunParams => {
    const run = String(search.run ?? "")
    const attempt = Number(search.attempt)
    const result: GetCatalogRunParams = {}
    if (
      /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(
        run
      )
    )
      result.run = run.toLowerCase()
    if (Number.isSafeInteger(attempt) && attempt > 0) result.attempt = attempt
    return result
  },
  component: CatalogWorkflowPage,
})

const steps = new Map([
  ["ingest-asia", "Repair and discover Cards"],
  ["ingest-collector", "Repair and discover Cards (saved source step)"],
  ["host-images", "Check and host Card images"],
  ["host-assets", "Host catalog assets"],
  ["submit-embeddings", "Submit image embeddings"],
  ["collect-embeddings", "Collect known embedding jobs"],
])

function isWatchingAttempt(
  view: CatalogRunView | undefined,
  attemptNumber: number | undefined
) {
  return Boolean(
    view?.active &&
    view.selected?.id === view.active.id &&
    ((view.selected.state === "pending" && !attemptNumber) ||
      (!view.selected.attempt?.finishedAt &&
        (!attemptNumber || attemptNumber === view.selected.attemptNumber)))
  )
}

function CatalogWorkflowPage() {
  const { run, attempt: attemptNumber } = Route.useSearch()
  const navigate = Route.useNavigate()
  const client = useQueryClient()
  const [error, setError] = useState<string | null>(null)
  const [workerMessage, setWorkerMessage] = useState<{
    attemptID: string | undefined
    status: string
    message: string
  } | null>(null)
  const [visible, setVisible] = useState(
    () => import.meta.env.SSR || document.visibilityState === "visible"
  )
  const query = useGetCatalogRun(
    run || attemptNumber ? { run, attempt: attemptNumber } : undefined,
    {
      query: {
        retry: false,
        refetchOnWindowFocus: false,
        refetchInterval: (poll) => {
          const response = poll.state.data
          return !poll.state.error &&
            response?.status === 200 &&
            visible &&
            isWatchingAttempt(response.data.data, attemptNumber)
            ? 5000
            : false
        },
      },
    }
  )
  const view = query.data?.status === 200 ? query.data.data.data : undefined
  const selected = view?.selected
  const attempt = selected?.attempt
  const [now, setNow] = useState(Date.now)
  const watching = isWatchingAttempt(view, attemptNumber)
  const { refetch } = query
  useEffect(() => {
    const onVisibility = () => {
      const isVisible = document.visibilityState === "visible"
      setVisible(isVisible)
      if (isVisible) {
        setNow(Date.now())
        if (watching) void refetch()
      }
    }
    document.addEventListener("visibilitychange", onVisibility)
    return () => document.removeEventListener("visibilitychange", onVisibility)
  }, [watching, refetch])
  const checkWorker = useCheckCatalogWorker({
    mutation: {
      retry: false,
      onMutate: () => {
        setWorkerMessage(null)
        return { attemptID: attempt?.id, notice: `worker-check:${attempt?.id}` }
      },
      onSuccess: async (response, _variables, context) => {
        if (response.status !== 200) {
          toast.error(
            response.data.detail ?? "Could not check worker status.",
            { id: context.notice }
          )
          return
        }
        toast.dismiss(context.notice)
        const status = response.data.data.status
        setWorkerMessage({
          attemptID: context?.attemptID,
          status,
          message:
            status === "interrupted"
              ? "Worker stopped. Restart still checks saved checkpoints and provider jobs."
              : status === "running"
                ? "A catalog worker still owns execution. Slow work does not mean it stopped."
                : "Worker status is not confirmed. Read the saved report before any Restart.",
        })
        await client.invalidateQueries({ queryKey: getGetCatalogRunQueryKey() })
      },
      onError: (_error, _variables, context) =>
        toast.error(
          "Could not check worker status. No interruption was confirmed.",
          { id: context?.notice }
        ),
    },
  })
  const workerPending =
    checkWorker.isPending && checkWorker.context?.attemptID === attempt?.id
  const staleHeartbeat =
    watching &&
    !attempt?.finishedAt &&
    now -
      Date.parse(
        attempt?.heartbeatAt ?? attempt?.startedAt ?? selected?.updatedAt ?? ""
      ) >=
      15000
  const clockRunning =
    selected?.state === "active" &&
    Boolean(
      attempt &&
      attempt.number === selected.attemptNumber &&
      !attempt.finishedAt
    )
  useEffect(() => {
    if (!clockRunning || !visible) return
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [clockRunning, attempt?.id, visible])
  const sourceCountsAvailable = selected
    ? hasSourceCounts(selected.outcomes)
    : false
  async function accept(response: Awaited<ReturnType<typeof startCatalogRun>>) {
    if (response.status !== 200) {
      setError(response.data.detail ?? "Could not start the run.")
      return
    }
    await client.invalidateQueries({ queryKey: getGetCatalogRunQueryKey() })
    await navigate({ search: { run: response.data.data.run.id } })
  }
  const options = {
    mutation: {
      retry: false,
      onMutate: () => setError(null),
      onSuccess: accept,
      onError: async () => {
        setError(
          "Could not reach the API. Read the saved run before trying again."
        )
        await client.invalidateQueries({ queryKey: getGetCatalogRunQueryKey() })
      },
    },
  }
  const start = useStartCatalogRun(options)
  const restart = useRetryCatalogRun(options)
  const busy = start.isPending || restart.isPending
  return (
    <PageContainer>
      <PageHeader
        title="Catalog workflow"
        description="Run ingestion, image hosting, and image embeddings in order. Accepted work continues when you close this page."
        actions={
          <>
            <Button
              variant="outline"
              render={<Link to="/card-match-reviews" />}
            >
              Review Card Matches
            </Button>
            <Button
              disabled={query.isError || !view || Boolean(view.active) || busy}
              onClick={() => start.mutate()}
            >
              {start.isPending ? "Starting…" : "Start"}
            </Button>
          </>
        }
      />
      <p>
        Final source records are skipped. Validated images need hosting only.
        Unfinished records remain eligible, even without a Card. Records waiting
        for Admin review do not repeat ingestion. Non-Final availability checks
        can repeat; Restart is not limited to failed items.
      </p>
      {view?.active && (
        <p>
          A run is active or waiting for the worker.{" "}
          <Link
            to="/catalog-workflow"
            search={{ run: view.active.id }}
            className="text-foreground underline"
          >
            Active run
          </Link>
        </p>
      )}
      {view?.runs?.length ? (
        <CatalogRunHistory
          runs={view.runs}
          run={run}
          onSelect={(search) => {
            void navigate({ search })
          }}
        />
      ) : null}
      {error && <FieldError>{error}</FieldError>}
      {query.isPending ? (
        <p>Loading workflow…</p>
      ) : query.isError || !view ? (
        <div className="flex flex-col items-start gap-3">
          <FieldError>Could not load the workflow.</FieldError>
          <Button variant="outline" onClick={() => query.refetch()}>
            Retry loading
          </Button>
        </div>
      ) : selected ? (
        <section
          key={selected.id + String(attemptNumber)}
          aria-label="Run progress"
          className="flex flex-col gap-4"
        >
          {view.reportError && (
            <div className="flex flex-col items-start gap-3">
              <FieldError>{view.reportError}</FieldError>
              <Button variant="outline" onClick={() => query.refetch()}>
                Retry report
              </Button>
            </div>
          )}
          {Boolean(view.attempts?.length) && (
            <details className="rounded-lg border p-4">
              <summary className="cursor-pointer">Previous attempts</summary>
              <form
                aria-label="Attempt history"
                action="/catalog-workflow"
                method="get"
                className="flex flex-col items-start gap-2"
                onSubmit={(event) => {
                  event.preventDefault()
                  const number = Number(
                    new FormData(event.currentTarget).get("attempt")
                  )
                  const search: GetCatalogRunParams = { run: selected.id }
                  if (number > 0) search.attempt = number
                  void navigate({ search })
                }}
              >
                <input type="hidden" name="run" value={selected.id} />
                <label htmlFor="saved-attempt">Saved attempt</label>
                <select
                  id="saved-attempt"
                  name="attempt"
                  key={selected.id + String(attemptNumber)}
                  defaultValue={attemptNumber ?? ""}
                  className="min-h-12 max-w-full rounded-md border bg-background px-3 py-2 text-foreground"
                >
                  <option value="">Latest attempt</option>
                  {view.attempts?.map((item) => (
                    <option key={item.number} value={item.number}>
                      Attempt {item.number} ·{" "}
                      {new Date(item.startedAt).toLocaleString()} ·{" "}
                      {item.status.replaceAll("-", " ")}
                      {item.complete ? "" : " (report incomplete)"}
                    </option>
                  ))}
                </select>
                <Button type="submit" variant="outline">
                  View attempt
                </Button>
              </form>
            </details>
          )}
          {selected.legacyOutcomes && (
            <details className="rounded-lg border p-4">
              <summary className="cursor-pointer">
                Legacy totals before Restart
              </summary>
              <p>
                Saved totals only. Detailed historical steps and failure reasons
                are not available.
              </p>
              <p>
                New Cards: {selected.legacyOutcomes.newCards}; metadata
                takeovers: {selected.legacyOutcomes.metadataTakeovers}; image
                repairs: {selected.legacyOutcomes.imageRepairs}.
              </p>
              <p>
                Skipped source records: {selected.legacyOutcomes.skipped};
                pending review: {selected.legacyOutcomes.pendingReview};
                retryable error groups:{" "}
                {selected.legacyOutcomes.retryableErrors}.
              </p>
              <p>
                Saved image gaps (mixed legacy total):{" "}
                {selected.legacyOutcomes.missingImages}; Cards without a hosted
                image:{" "}
                {selected.legacyOutcomes.cardsWithoutHostedImage ?? "Unknown"};
                hosting only:{" "}
                {hasSourceCounts(selected.legacyOutcomes)
                  ? selected.legacyOutcomes.hostingOnly
                  : "Unknown"}
                .
              </p>
              <p>
                Source records with missing images:{" "}
                {hasSourceCounts(selected.legacyOutcomes)
                  ? selected.legacyOutcomes.missingSourceImages
                  : "Unknown"}
                ; source records with invalid images:{" "}
                {hasSourceCounts(selected.legacyOutcomes)
                  ? selected.legacyOutcomes.invalidSourceImages
                  : "Unknown"}
                .
              </p>
            </details>
          )}
          {attempt && attempt.number !== selected.attemptNumber && (
            <p>
              Historical report. Checkpoint and Restart still refer to the
              current run.
            </p>
          )}
          <details className="rounded-lg border p-4">
            <summary className="cursor-pointer">Technical details</summary>
            <Link
              to="/catalog-workflow"
              search={{ run: selected.id }}
              className="break-all text-foreground underline"
            >
              Run {selected.id}
            </Link>
            <p>Checkpoint: {selected.step}</p>
            {attempt && (
              <p className="break-all">
                Attempt ID: {attempt.id} · Report version: {attempt.version}
              </p>
            )}
          </details>
          <p role="status">
            Current run checkpoint: {selected.state.replaceAll("-", " ")}
            {selected.state === "success" &&
            ((selected.outcomes.cardsWithoutHostedImage ??
              selected.outcomes.missingImages) > 0 ||
              selected.outcomes.missingSourceImages > 0 ||
              selected.outcomes.invalidSourceImages > 0)
              ? " with warnings"
              : ""}{" "}
            · {steps.get(selected.step) ?? selected.step}
          </p>
          {selected.error && <FieldError>{selected.error}</FieldError>}
          {attempt ? (
            <section
              aria-label="Attempt report"
              className="flex flex-col gap-4"
            >
              <h2>Attempt {attempt.number}</h2>
              <p>Status: {attempt.status.replaceAll("-", " ")}</p>
              <p>
                Last progress update:{" "}
                <time dateTime={attempt.updatedAt}>
                  {new Date(attempt.updatedAt).toLocaleString()}
                </time>
              </p>
              {watching && (
                <p>
                  Worker heartbeat:{" "}
                  {attempt.heartbeatAt ? (
                    <time dateTime={attempt.heartbeatAt}>
                      {new Date(attempt.heartbeatAt).toLocaleString()}
                    </time>
                  ) : (
                    "Not recorded"
                  )}
                </p>
              )}
              {staleHeartbeat && (
                <div className="flex flex-col items-start gap-2">
                  <p>
                    Worker heartbeat is stale. This does not prove the worker
                    stopped or allow Restart.
                  </p>
                  <Button
                    variant="outline"
                    disabled={workerPending}
                    onClick={() => checkWorker.mutate({ id: selected.id })}
                  >
                    {workerPending ? "Checking worker…" : "Check worker status"}
                  </Button>
                </div>
              )}
              {workerMessage?.attemptID === attempt.id &&
                (workerMessage.status !== "running" ||
                  (watching && !attempt.finishedAt)) && (
                  <p role="status">{workerMessage.message}</p>
                )}
              <p>
                Started:{" "}
                <time dateTime={attempt.startedAt}>
                  {new Date(attempt.startedAt).toLocaleString()}
                </time>
              </p>
              <p>
                Finished:{" "}
                {attempt.finishedAt ? (
                  <time dateTime={attempt.finishedAt}>
                    {new Date(attempt.finishedAt).toLocaleString()}
                  </time>
                ) : (
                  "Not finished"
                )}
              </p>
              <p>
                Elapsed:{" "}
                {elapsedSeconds(
                  attempt.startedAt,
                  attempt.finishedAt
                    ? Date.parse(attempt.finishedAt)
                    : clockRunning
                      ? now
                      : Date.parse(attempt.finishedAt ?? attempt.updatedAt)
                )}{" "}
                seconds
              </p>
              {!attempt.complete && (
                <p role="status">
                  Reporting incomplete. Catalog work may have continued beyond
                  this report. Checkpoints and provider jobs, not report totals,
                  control Restart.
                </p>
              )}
              <p>
                Attempt changes and catalog snapshots have separate labels.
                Unknown does not mean zero. Steps not started here may retain
                work from an earlier checkpoint.
              </p>
              <CatalogAttemptOverview attempt={attempt} />
              {attempt.steps.map((step) => (
                <details
                  key={attempt.id + step.name + step.status}
                  open={[
                    "running",
                    "waiting-for-provider",
                    "failed",
                    "partially-failed",
                    "blocked",
                    "interrupted",
                  ].includes(step.status)}
                  className="rounded-lg border p-4"
                >
                  <summary className="cursor-pointer font-medium">
                    {steps.get(step.name) ?? step.name} ·{" "}
                    {step.status.replaceAll("-", " ")}
                  </summary>
                  <div className="mt-3 flex flex-col gap-2">
                    <p>Operation: {step.operation}</p>
                    {step.name === "collect-embeddings" &&
                      step.status === "waiting-for-provider" && (
                        <p role="status">
                          Waiting for provider. Pending jobs are not failures.
                          Saved results are kept.
                        </p>
                      )}
                    <p>
                      Processed: {step.processed ?? "Unknown"}
                      {step.total !== undefined && step.total !== null ? (
                        <>
                          {" "}
                          of {step.total} {step.unit}
                          {step.total > 0 &&
                          step.processed !== undefined &&
                          step.processed !== null
                            ? ` (${Math.min(100, Math.floor((step.processed / step.total) * 100))}%)`
                            : ""}
                        </>
                      ) : (
                        <> {step.unit} · Total unknown</>
                      )}
                    </p>
                    <p>
                      Started:{" "}
                      {step.startedAt ? (
                        <time dateTime={step.startedAt}>
                          {new Date(step.startedAt).toLocaleString()}
                        </time>
                      ) : (
                        "Not started"
                      )}
                    </p>
                    <p>
                      Finished:{" "}
                      {step.finishedAt ? (
                        <time dateTime={step.finishedAt}>
                          {new Date(step.finishedAt).toLocaleString()}
                        </time>
                      ) : (
                        "Not finished"
                      )}
                    </p>
                    {step.startedAt && (
                      <p>
                        Step elapsed:{" "}
                        {elapsedSeconds(
                          step.startedAt,
                          step.finishedAt
                            ? Date.parse(step.finishedAt)
                            : clockRunning
                              ? now
                              : Date.parse(
                                  attempt.finishedAt ?? attempt.updatedAt
                                )
                        )}{" "}
                        seconds
                      </p>
                    )}
                    {step.failures && step.failures.length > 0 && (
                      <CatalogFailureDetails failures={step.failures} />
                    )}
                    {step.error && <FieldError>{step.error}</FieldError>}
                    {step.error && (
                      <p>
                        Affected {step.unit}: {step.affectedCount ?? "Unknown"}
                      </p>
                    )}
                    {step.outcomes && (
                      <>
                        <p>New Cards: {step.outcomes.newCards}</p>
                        <p>
                          Metadata takeovers: {step.outcomes.metadataTakeovers}
                        </p>
                        <p>Pending reviews: {step.outcomes.pendingReview}</p>
                        <p>
                          Source records with missing images:{" "}
                          {hasSourceCounts(step.outcomes)
                            ? step.outcomes.missingSourceImages
                            : "Unavailable for this attempt"}
                        </p>
                        <p>
                          Source records with invalid images:{" "}
                          {hasSourceCounts(step.outcomes)
                            ? step.outcomes.invalidSourceImages
                            : "Unavailable for this attempt"}
                        </p>
                        <p>
                          Hosting only:{" "}
                          {hasSourceCounts(step.outcomes)
                            ? step.outcomes.hostingOnly
                            : "Unavailable for this attempt"}
                        </p>
                        <p>Skipped source records: {step.outcomes.skipped}</p>
                        {step.outcomes.sources?.length ? (
                          step.outcomes.sources.map((source) => (
                            <section
                              key={source.source}
                              className="flex flex-col gap-2"
                            >
                              <h3>
                                Source:{" "}
                                {source.source === "pokemon-asia"
                                  ? "Pokémon Asia"
                                  : source.source === "tcgcollector"
                                    ? "TCG Collector"
                                    : source.source}
                              </h3>
                              <p>
                                Discovery and source record processing:{" "}
                                {source.status.replaceAll("-", " ")}
                              </p>
                              {source.version ? (
                                <>
                                  <p>
                                    Expansion Sets:{" "}
                                    {source.expansionSets ?? "Unknown"}
                                  </p>
                                  <p>
                                    Discovered Card Source Records:{" "}
                                    {source.discoveredRecords}
                                  </p>
                                  <p>
                                    Listing size:{" "}
                                    {source.listingSize ?? "Unknown"}
                                  </p>
                                  <p>
                                    Processed source records: {source.processed}
                                  </p>
                                  <p>Failed source records: {source.failed}</p>
                                  <p>
                                    Unchanged source records: {source.unchanged}
                                  </p>
                                  <p>Pending reviews: {source.pendingReview}</p>
                                  <p>New Cards: {source.newCards}</p>
                                  <p>
                                    Metadata changes: {source.metadataChanges}
                                  </p>
                                  <p>
                                    Metadata takeovers:{" "}
                                    {source.metadataTakeovers}
                                  </p>
                                  <p>
                                    Blocked Card creations:{" "}
                                    {source.blockedCreations ?? "Unknown"}
                                  </p>
                                  {source.blockedReason && (
                                    <p>{source.blockedReason}</p>
                                  )}
                                  <p>
                                    Unchanged records and pending reviews count
                                    as processed successes. Card changes are
                                    separate from source record counts. Metadata
                                    takeovers are included in metadata changes.
                                    These are saved attempt counts, not the live
                                    review queue.
                                  </p>
                                </>
                              ) : (
                                <p>
                                  Source counts were not recorded for this
                                  attempt.
                                </p>
                              )}
                              {(source.failures ?? []).map((failure) => (
                                <FieldError
                                  key={failure.operation + failure.reason}
                                >
                                  {failure.operation.replaceAll("-", " ")}:{" "}
                                  {failure.reason}
                                </FieldError>
                              ))}
                            </section>
                          ))
                        ) : (
                          <p>
                            Source details were not recorded for this attempt.
                          </p>
                        )}
                        <p>
                          Retryable error groups:{" "}
                          {step.outcomes.retryableErrors}
                        </p>
                        <p>
                          Cards without a hosted image (snapshot):{" "}
                          {step.outcomes.cardsWithoutHostedImage ?? "Unknown"}
                        </p>
                      </>
                    )}
                    {step.name === "host-images" && (
                      <p>
                        Source images count records, not distinct Cards. A Card
                        can have images from both Sources. A working fallback
                        counts as coverage. Hosted-image snapshots include newly
                        hosted images. Missing and invalid images are not
                        transfer failures.
                      </p>
                    )}
                    {step.name === "host-assets" && (
                      <p>
                        Assets are grouped by type. Missing means unavailable;
                        Failed means a technical operation did not succeed.
                      </p>
                    )}
                    {(step.evidence ?? []).map((operation) => (
                      <section
                        key={operation.name + operation.recordedAt}
                        className="flex flex-col gap-2"
                      >
                        <h3>{operation.name.replaceAll("-", " ")}</h3>
                        {operation.name === "submit-embedding-inputs" && (
                          <>
                            <p>
                              Eligible Cards still need image preparation. One
                              job can contain many input images. Reused jobs are
                              a snapshot of saved jobs, not new submissions;
                              Card snapshots can overlap.
                            </p>
                            <p>
                              Failed provider submissions were rejected. If
                              acceptance is unknown, the provider may have
                              accepted the job: manual Restart can cause a
                              duplicate charge. Known provider jobs are reused.
                            </p>
                          </>
                        )}
                        <details>
                          <summary className="cursor-pointer">
                            Execution details
                          </summary>
                          <p>
                            Executed during:{" "}
                            {steps.get(operation.origin) ?? operation.origin}
                          </p>
                          <p>
                            Observed:{" "}
                            <time dateTime={operation.recordedAt}>
                              {new Date(operation.recordedAt).toLocaleString()}
                            </time>
                          </p>
                        </details>
                        <dl>
                          {operation.counts.map((count) => (
                            <div
                              key={count.name}
                              className="flex flex-wrap gap-x-2"
                            >
                              <dt>
                                {count.name} ({count.kind.replaceAll("-", " ")}
                                ):
                              </dt>
                              <dd>
                                {count.value ?? "Unknown"} {count.unit}
                              </dd>
                            </div>
                          ))}
                        </dl>
                      </section>
                    ))}
                  </div>
                </details>
              ))}
            </section>
          ) : view.reportError ? null : attemptNumber ? (
            <FieldError>
              The selected attempt report was not recorded for this run.
            </FieldError>
          ) : selected.state === "pending" && selected.attemptNumber === 0 ? (
            <p>Waiting for worker. No attempt has started.</p>
          ) : selected.attemptNumber > 0 ? (
            <FieldError>
              Reporting incomplete. The attempt report is unavailable; do not
              infer outcomes from old totals.
            </FieldError>
          ) : (
            <p>
              Legacy run: no attempt history was recorded. Saved totals below
              are legacy, not evidence of individual attempts.
            </p>
          )}
          {!attempt &&
            !view.reportError &&
            !attemptNumber &&
            selected.attemptNumber === 0 &&
            selected.state !== "pending" && (
              <section
                aria-label="Ingestion outcomes"
                className="flex flex-col gap-2"
              >
                <h2>Legacy ingestion totals</h2>
                {selected.outcomes.version ||
                selected.outcomes.cardsWithoutHostedImage !== undefined ? (
                  <>
                    <p>
                      Cards without a usable hosted image:{" "}
                      {selected.outcomes.cardsWithoutHostedImage ??
                        "Unavailable for this attempt"}
                    </p>
                    <p>
                      Source records with missing images:{" "}
                      {sourceCountsAvailable
                        ? selected.outcomes.missingSourceImages
                        : "Unavailable for this attempt"}
                    </p>
                    <p>
                      Source records with invalid images:{" "}
                      {sourceCountsAvailable
                        ? selected.outcomes.invalidSourceImages
                        : "Unavailable for this attempt"}
                    </p>
                  </>
                ) : (
                  <p>
                    Legacy image-gap count: {selected.outcomes.missingImages}.
                    This saved run mixed source records and Cards; its Card
                    count is not available.
                  </p>
                )}
                <p>
                  Hosting only:{" "}
                  {sourceCountsAvailable
                    ? selected.outcomes.hostingOnly
                    : "Unavailable for this attempt"}
                </p>
                <p>
                  Retryable error groups: {selected.outcomes.retryableErrors}
                </p>
                <p>Image repairs: {selected.outcomes.imageRepairs}</p>
                <p>Metadata takeovers: {selected.outcomes.metadataTakeovers}</p>
                <p>New Cards: {selected.outcomes.newCards}</p>
                <p>Skipped source records: {selected.outcomes.skipped}</p>
                <p>Pending review: {selected.outcomes.pendingReview}</p>
                <p>
                  Image repairs do not change metadata ownership or publish
                  Expansion Sets. Missing images remain unfinished. Error groups
                  count failed source, image, or embedding operations; they are
                  not a count of failed Cards.
                </p>
                <p>
                  A source-image gap does not mean a Card lacks a hosted image.
                  A working image from either source keeps the Card out of the
                  missing-Card count.
                </p>
              </section>
            )}
          {selected.state !== "success" && (
            <CatalogRestart
              key={selected.id}
              id={selected.id}
              busy={
                busy || Boolean(view.active && view.active.id !== selected.id)
              }
              onRestart={(data) => restart.mutate({ id: selected.id, data })}
            />
          )}
        </section>
      ) : (
        <p>No catalog run yet. Start runs the catalog commands in order.</p>
      )}
    </PageContainer>
  )
}

function CatalogRestart({
  id,
  busy,
  onRestart,
}: {
  id: string
  busy: boolean
  onRestart: (data: CatalogRunRetryInputBody) => void
}) {
  const [open, setOpen] = useState(false)
  const preview = usePreviewCatalogRestart(id, {
    query: { enabled: open, retry: false, refetchOnWindowFocus: false },
  })
  const data = preview.data?.status === 200 ? preview.data.data.data : undefined
  return (
    <section aria-label="Restart">
      <Button
        disabled={busy || open}
        onClick={() => {
          setOpen(true)
        }}
      >
        Restart
      </Button>
      {open && (
        <section aria-label="Restart preview" className="flex flex-col gap-3">
          <h2>Restart preview</h2>
          {preview.isFetching ? (
            <p role="status">Checking saved work…</p>
          ) : preview.isError || !data ? (
            <div>
              <FieldError>
                {preview.data?.status !== 200
                  ? (preview.data?.data.detail ??
                    "Could not load Restart preview.")
                  : "Could not load Restart preview."}
              </FieldError>
              <Button variant="outline" onClick={() => void preview.refetch()}>
                Retry preview
              </Button>
            </div>
          ) : (
            <>
              <p>
                Keep completed outer steps:{" "}
                {data.retained
                  .map((name) => steps.get(name) ?? name)
                  .join(", ") || "None"}
                .
              </p>
              <p>
                Repeat from the saved checkpoint:{" "}
                {data.repeated
                  .map((name) => steps.get(name) ?? name)
                  .join(", ")}
                .
              </p>
              <p>
                Current saved source records:{" "}
                {Object.entries(data.work.sourceRecords)
                  .map(([work, count]) => count + " " + work)
                  .join(", ") || "None"}
                . Discovery can find more records. Final records and records
                waiting only for review do not repeat source ingestion;
                non-Final availability checks can repeat.
              </p>
              <p>
                Current image check candidates: {data.work.imageCards} Cards.
                Current eligible embedding inputs:{" "}
                {data.work.eligibleEmbeddings} Cards. Restart reselects current
                work; these counts can change during earlier steps.
              </p>
              <p>
                Known provider jobs to reuse:{" "}
                {data.work.knownJobs.join(", ") || "None"}.
              </p>
              {data.requiresConfirmation && (
                <FieldError>
                  Provider acceptance is unknown for{" "}
                  {data.work.unknownSubmissions.length} saved submissions.
                  Restart may create another billable job and duplicate charges.
                  Continue only if you accept this risk.
                </FieldError>
              )}
              <Button
                disabled={busy}
                onClick={() => {
                  setOpen(false)
                  onRestart({
                    previewToken: data.token,
                    confirmUnknownAcceptance: data.requiresConfirmation,
                  })
                }}
              >
                {data.requiresConfirmation
                  ? "Accept risk and restart"
                  : "Start new attempt"}
              </Button>
            </>
          )}
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
        </section>
      )}
    </section>
  )
}

function elapsedSeconds(start: string, end: number) {
  return Math.max(0, Math.floor((end - Date.parse(start)) / 1000))
}

function hasSourceCounts(outcomes: CatalogIngestionOutcomes) {
  return (
    outcomes.sourceCountsAvailable ??
    (!outcomes.version || outcomes.cardsWithoutHostedImage !== undefined)
  )
}
