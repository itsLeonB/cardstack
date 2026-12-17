import { Button } from "@/components/ui/button"
import type { CatalogRunSummary } from "@/generated/models/catalogRunSummary"
import type { GetCatalogRunParams } from "@/generated/models/getCatalogRunParams"

export function CatalogRunHistory({
  runs,
  run,
  onSelect,
}: {
  runs: CatalogRunSummary[]
  run?: string
  onSelect: (search: GetCatalogRunParams) => void
}) {
  return (
    <form
      aria-label="Run history"
      action="/catalog-workflow"
      method="get"
      className="flex flex-col items-start gap-2"
      onSubmit={(event) => {
        event.preventDefault()
        const id = String(new FormData(event.currentTarget).get("run") ?? "")
        onSelect(id ? { run: id } : {})
      }}
    >
      <label htmlFor="catalog-run">Catalog run</label>
      <select
        id="catalog-run"
        name="run"
        key={run ?? "latest"}
        defaultValue={run ?? ""}
        className="min-h-12 max-w-full rounded-md border bg-background px-3 py-2 text-foreground"
      >
        <option value="">
          Latest run{runs[0] ? ` · ${runLabel(runs[0])}` : ""}
        </option>
        {runs.map((item) => (
          <option key={item.id} value={item.id}>
            {runLabel(item)}
          </option>
        ))}
      </select>
      <Button type="submit" variant="outline">
        View run
      </Button>
    </form>
  )
}

function runLabel(run: CatalogRunSummary) {
  return `${new Date(run.createdAt).toLocaleString()} · ${run.state.replaceAll("-", " ")} · ${run.attemptCount} ${run.attemptCount === 1 ? "attempt" : "attempts"}`
}
