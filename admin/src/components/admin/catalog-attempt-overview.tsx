import type { CatalogAttempt } from "@/generated/models/catalogAttempt"

export function CatalogAttemptOverview({
  attempt,
}: {
  attempt: CatalogAttempt
}) {
  const { summary, recovery } = attempt
  return (
    <>
      <section aria-label="Attempt summary" className="flex flex-col gap-2">
        <h3>Attempt summary</h3>
        {attempt.version < 2 && (
          <p>
            This report version did not record distinct Card totals or review
            queue snapshots.
          </p>
        )}
        <p>
          New Cards (distinct, attempt changes):{" "}
          {summary?.newCards ?? "Unknown"}
        </p>
        <p>
          Updated Cards (distinct, attempt changes):{" "}
          {summary?.updatedCards ?? "Unknown"}
        </p>
        <p>
          Image repairs (attempt changes): {summary?.imageRepairs ?? "Unknown"}
        </p>
        <p>
          Pending reviews (attempt snapshot):{" "}
          {summary?.pendingReview ?? "Unknown"}
        </p>
        <p>Warning groups: {summary?.warningGroups ?? "Unknown"}</p>
        <p>Failure groups: {summary?.failureGroups ?? "Unknown"}</p>
        <p>Step totals by status (each step counts once):</p>
        {Object.entries(summary?.stepStatuses ?? {}).map(([status, total]) => (
          <p key={status}>
            {status.replaceAll("-", " ")}: {total}
          </p>
        ))}
        <p>
          These totals describe this attempt only. Card changes can overlap
          image repairs. Reviews are a saved snapshot, not the live queue.
          Unknown does not mean zero.
        </p>
      </section>
      {recovery && (
        <section
          aria-label="Recovery across attempts"
          className="flex flex-col gap-2"
        >
          <h3>Recovery across attempts</h3>
          <p>
            Compared with earlier attempts through attempt {recovery.comparedTo}
            .
          </p>
          <p>
            Missing evidence, skipped work and incomplete reports do not confirm
            recovery. Unresolved rechecks still need positive evidence for the
            same failure.
          </p>
          {(
            [
              ["Confirmed recoveries", recovery.recovered],
              ["Recurring failures", recovery.recurring],
              ["New failures", recovery.new],
              ["Unresolved rechecks", recovery.unresolved],
            ] as const
          ).map(([label, failures]) => (
            <details key={label} className="rounded-md border p-3">
              <summary className="cursor-pointer">
                {label}: {failures.length}
              </summary>
              <div className="mt-3 flex flex-col gap-3 break-words">
                {failures.map((failure) => (
                  <div
                    key={[
                      failure.step,
                      failure.source,
                      failure.operation,
                      failure.reason,
                      failure.identifiers?.join(","),
                    ].join(":")}
                  >
                    <p>
                      {failure.step.replaceAll("-", " ")} ·{" "}
                      {failure.source ?? "Not source-specific"} ·{" "}
                      {failure.operation.replaceAll("-", " ")}
                    </p>
                    <p>{failure.reason}</p>
                    <p>
                      Affected {failure.unit}:{" "}
                      {failure.affectedCount ?? "Unknown"}
                    </p>
                    <p>
                      Identifiers:{" "}
                      {failure.identifiers?.length
                        ? failure.identifiers.join(", ")
                        : "Unknown"}
                    </p>
                  </div>
                ))}
              </div>
            </details>
          ))}
        </section>
      )}
    </>
  )
}
