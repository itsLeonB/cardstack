import { afterEach, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { CardImageReadiness } from "./card-image-readiness"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function renderReadiness() {
  return render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <CardImageReadiness setId="set-1" cardId="card-1" />
    </QueryClientProvider>
  )
}

function json<T>(data: T, status = 200) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { "content-type": "application/json" },
  })
}

it("shows per-source readiness and a non-Final Collector fallback only for the current Card and set", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input))
      if (
        url.pathname !== "/admin/card-source-records" ||
        url.searchParams.get("expansionSetId") !== "set-1"
      ) {
        return json([], 400)
      }
      return json([
        {
          id: "collector",
          cardId: "card-1",
          source: "tcgcollector",
          upstreamId: "collector-1",
          imageState: "hosted",
          selected: true,
          final: false,
          work: "check-asia",
        },
        ...["unknown", "missing", "invalid", "fetch-failed", "validated"].map(
          (imageState) => ({
            id: imageState,
            cardId: "card-1",
            source: "pokemon-asia",
            upstreamId: imageState,
            imageState,
            selected: false,
            final: false,
            work: imageState === "validated" ? "hosting-only" : "unfinished",
          })
        ),
        {
          id: "other",
          cardId: "card-2",
          source: "pokemon-asia",
          upstreamId: "other-card",
          imageState: "hosted",
          selected: true,
          final: true,
        },
        {
          id: "unlinked",
          source: "pokemon-asia",
          upstreamId: "unlinked-source",
          imageState: "unknown",
          selected: false,
          final: false,
          work: "review",
        },
      ])
    })
  )
  renderReadiness()
  expect(
    await screen.findByText(
      "Selected source image: Collector (fallback). Non-Final."
    )
  ).toBeTruthy()
  for (const label of [
    "Hosted",
    "Not checked",
    "Missing image",
    "Invalid image",
    "Fetch failed",
    "Validated, not hosted",
  ]) {
    expect(screen.getAllByRole("cell", { name: label }).length).toBeGreaterThan(
      0
    )
  }
  expect(screen.queryByText("other-card")).toBeNull()
  expect(screen.getByText("unlinked-source")).toBeTruthy()
  expect(screen.getByText("Hosting only")).toBeTruthy()
  expect(screen.getByText("Admin review; no ingestion")).toBeTruthy()
  expect(screen.getAllByText("Unfinished; check again").length).toBeGreaterThan(
    0
  )
})

it("shows saved Final proof even when an Admin image is selected", async () => {
  let selected = false
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json([
        {
          id: "asia",
          cardId: "card-1",
          source: "pokemon-asia",
          upstreamId: "asia-1",
          imageState: "hosted",
          selected,
          final: true,
          work: "final",
        },
      ])
    )
  )
  renderReadiness()
  expect(
    await screen.findByText("Selected source image: None proven. Final.")
  ).toBeTruthy()
  selected = true
  fireEvent.click(
    screen.getByRole("button", { name: "Refresh image readiness" })
  )
  expect(
    await screen.findByText("Selected source image: Asia. Final.")
  ).toBeTruthy()
})

it("shows a failed read inline and lets the Admin retry to an empty result", async () => {
  let failed = true
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json([], failed ? 503 : 200))
  )
  renderReadiness()
  expect(await screen.findByRole("alert")).toHaveProperty(
    "textContent",
    "Could not load image readiness."
  )
  expect(screen.queryByText(/Non-Final/)).toBeNull()
  failed = false
  fireEvent.click(screen.getByRole("button", { name: "Retry image readiness" }))
  expect(
    await screen.findByText("No linked source records for this Card.")
  ).toBeTruthy()
})
