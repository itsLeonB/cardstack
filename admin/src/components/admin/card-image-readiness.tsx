import { useQuery } from "@tanstack/react-query"
import { Button } from "@/components/ui/button"
import { customFetch } from "@/lib/http"

type ImageState =
  "unknown" | "missing" | "invalid" | "fetch-failed" | "validated" | "hosted"

interface SourceImage {
  id: string
  source: string
  upstreamId: string
  cardId?: string
  imageState: ImageState
  selected: boolean
  final: boolean
  work: "final" | "hosting-only" | "check-asia" | "review" | "unfinished"
}

const WORK_LABELS = {
  final: "Skipped: Final",
  "hosting-only": "Hosting only",
  "check-asia": "Check for Asia; keep Collector image",
  review: "Admin review; no ingestion",
  unfinished: "Unfinished; check again",
}

const STATE_LABELS = {
  unknown: "Not checked",
  missing: "Missing image",
  invalid: "Invalid image",
  "fetch-failed": "Fetch failed",
  validated: "Validated, not hosted",
  hosted: "Hosted",
} satisfies Record<ImageState, string>

function sourceName(source: string) {
  if (source === "pokemon-asia") return "Asia"
  if (source === "tcgcollector") return "Collector"
  return source
}

export function CardImageReadiness({
  setId,
  cardId,
}: {
  setId: string
  cardId: string
}) {
  const query = useQuery({
    queryKey: ["card-source-records", setId],
    queryFn: async ({ signal }) => {
      const response = await customFetch<{
        status: number
        data: { data: SourceImage[] }
      }>(
        `${import.meta.env.VITE_API_BASE_URL || "http://localhost:8080"}/admin/card-source-records?expansionSetId=${encodeURIComponent(setId)}`,
        {
          method: "GET",
          signal,
        }
      )
      if (response.status !== 200) {
        throw new Error("Could not load image readiness.")
      }
      return response.data.data
    },
  })
  const sources = query.data?.filter((record) => record.cardId === cardId) ?? []
  const selected = sources.find((record) => record.selected)
  const unlinked = query.data?.filter((record) => !record.cardId) ?? []

  return (
    <section
      aria-label="Source image readiness"
      className="flex flex-col gap-4"
    >
      <h3 className="font-semibold">Source image readiness</h3>
      <p>
        Image source does not change metadata ownership. Final requires a
        confirmed Asia link and a validated, hosted Asia image.
      </p>
      {query.isPending ? (
        <p role="status">Loading image readiness...</p>
      ) : query.isError ? (
        <p role="alert">Could not load image readiness.</p>
      ) : (
        <>
          <p>
            Selected source image:{" "}
            {selected ? sourceName(selected.source) : "None proven"}
            {selected?.source === "tcgcollector" ? " (fallback)" : ""}.{" "}
            {sources.some((record) => record.final) ? "Final" : "Non-Final"}.
          </p>
          {sources.length === 0 && unlinked.length === 0 ? (
            <p>No linked source records for this Card.</p>
          ) : (
            <div
              role="region"
              aria-label="Source images"
              tabIndex={0}
              className="overflow-x-auto"
            >
              <table className="w-full text-left text-sm">
                <caption>
                  Current Card and unlinked source records in this set
                </caption>
                <thead>
                  <tr>
                    <th scope="col" className="p-2">
                      Source
                    </th>
                    <th scope="col" className="p-2">
                      Upstream ID
                    </th>
                    <th scope="col" className="p-2">
                      Readiness
                    </th>
                    <th scope="col" className="p-2">
                      Selection
                    </th>
                    <th scope="col" className="p-2">
                      Routine work
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {[...sources, ...unlinked].map((record) => (
                    <tr key={record.id}>
                      <th scope="row" className="p-2">
                        {sourceName(record.source)}
                      </th>
                      <td className="p-2 break-all">{record.upstreamId}</td>
                      <td className="p-2">
                        {STATE_LABELS[record.imageState] ?? record.imageState}
                      </td>
                      <td className="p-2">
                        {!record.cardId
                          ? "No linked Card"
                          : record.selected
                            ? "Selected"
                            : "Not selected"}
                      </td>
                      <td className="p-2">{WORK_LABELS[record.work]}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
      <Button
        type="button"
        variant="outline"
        disabled={query.isFetching}
        onClick={() => void query.refetch()}
      >
        {query.isError ? "Retry image readiness" : "Refresh image readiness"}
      </Button>
    </section>
  )
}
