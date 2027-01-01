import { toast } from "sonner"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import type { CatalogFailureReport } from "@/generated/models/catalogFailureReport"

export function CatalogFailureDetails({
  failures,
}: {
  failures: CatalogFailureReport[]
}) {
  const [copyStatus, setCopyStatus] = useState<string | null>(null)
  return (
    <section aria-label="Failure details" className="flex flex-col gap-3">
      <p>Groups describe operations, not a count of failed Cards.</p>
      {failures.map((failure) => {
        const source =
          failure.source === "pokemon-asia"
            ? "Pokémon Asia"
            : failure.source === "tcgcollector"
              ? "TCG Collector"
              : "Not source-specific"
        const operation = failure.operation.replaceAll("-", " ")
        const severity =
          failure.severity === "warning"
            ? "Warning"
            : failure.severity === "intervention"
              ? "Intervention required"
              : "Retryable error"
        const lines = [
          `Source: ${source}`,
          `Operation: ${operation}`,
          `Severity: ${severity}`,
          `Reason: ${failure.reason}`,
          `Observed: ${failure.recordedAt}`,
          `Affected ${failure.unit}: ${failure.affectedCount ?? "Unknown"}`,
          `Identifiers: ${failure.identifiers?.length ? failure.identifiers.join(", ") : "Unknown"}`,
          `Impact: ${failure.impact}`,
          `Next action: ${failure.action}`,
        ]
        return (
          <details
            key={source + operation + failure.reason}
            className="rounded-md border p-3"
          >
            <summary className="cursor-pointer">
              {source} · {operation} · {severity}
            </summary>
            <div className="mt-3 flex flex-col items-start gap-2 break-words">
              {lines.map((line) => (
                <p key={line}>{line}</p>
              ))}
              <Button
                variant="outline"
                onClick={async () => {
                  setCopyStatus(null)
                  try {
                    await navigator.clipboard.writeText(lines.join("\n"))
                    toast.dismiss("catalog-copy")
                    setCopyStatus("Safe details copied.")
                  } catch {
                    toast.error(
                      "Could not copy. Select the details and copy them manually.",
                      { id: "catalog-copy" }
                    )
                  }
                }}
              >
                Copy safe details
              </Button>
            </div>
          </details>
        )
      })}
      {copyStatus && <p role="status">{copyStatus}</p>}
    </section>
  )
}
