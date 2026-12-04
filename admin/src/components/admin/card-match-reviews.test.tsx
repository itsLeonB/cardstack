import { afterEach, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { CardMatchReviews } from "./card-match-reviews"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function json<T>(data: T, status = 200) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { "content-type": "application/json" },
  })
}

function renderReviews() {
  return render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <CardMatchReviews setId="set-1" />
    </QueryClientProvider>
  )
}

it("renders upstream text without HTML and rejects unsafe image and source links", async () => {
  const name = "<img src=x onerror=alert(1)>"
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json([
        {
          id: "unsafe",
          source: "pokemon-asia",
          upstreamId: "untrusted",
          number: "001",
          name,
          reason: "comparison-unavailable",
          work: "unfinished",
          imageUrl: "javascript:alert(1)",
          referenceUrl: "https://untrusted.test/",
          candidates: [],
        },
      ])
    )
  )
  renderReviews()
  expect(await screen.findByText(`Asia 001: ${name}`)).toBeTruthy()
  const queue = screen.getByRole("region", { name: "Card Match Reviews" })
  expect(within(queue).queryByRole("link")).toBeNull()
  expect(within(queue).queryByRole("img")).toBeNull()
  expect(within(queue).getByText("Image unavailable.")).toBeTruthy()
})

it("lets an Admin retry a failed queue read", async () => {
  let failed = true
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json([], failed ? 500 : 200))
  )
  renderReviews()
  expect(await screen.findByRole("alert")).toHaveProperty(
    "textContent",
    "Could not load Card Match Reviews."
  )
  failed = false
  fireEvent.click(screen.getByRole("button", { name: "Retry reviews" }))
  expect(
    await screen.findByText("No pending source records in this set.")
  ).toBeTruthy()
})

it("shows held source evidence and candidate images without resolution actions", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input))
      if (
        url.pathname !== "/admin/card-source-records" ||
        url.searchParams.get("expansionSetId") !== "set-1"
      )
        return json([], 400)
      return json([
        {
          id: "held",
          source: "tcgcollector",
          upstreamId: "123",
          number: "094",
          name: "Basic Darkness Energy",
          imageUrl: "https://cards.test/collector.webp",
          referenceUrl: "https://www.tcgcollector.com/cards/123/energy",
          reason: "likely-image-match",
          work: "review",
          candidates: [
            {
              cardId: "asia-card",
              source: "pokemon-asia",
              upstreamId: "456",
              number: "DAR",
              name: "Energi Dasar",
              imageUrl: "https://cards.test/asia.webp",
              referenceUrl:
                "https://asia.pokemon-card.com/id/card-search/detail/456/",
              reason: "local-image-similarity",
              similarity: 0.98,
            },
          ],
        },
        {
          id: "missing",
          source: "pokemon-asia",
          upstreamId: "789",
          number: "002",
          name: "Missing picture",
          reason: "comparison-unavailable",
          work: "unfinished",
          candidates: [],
        },
        {
          id: "linked",
          cardId: "ready",
          source: "pokemon-asia",
          upstreamId: "999",
          number: "003",
          name: "Ready Card",
          reason: "",
          work: "final",
          candidates: [],
        },
      ])
    })
  )
  renderReviews()
  expect(
    await screen.findByText(
      "2 pending records: 1 for review, 1 awaiting retry."
    )
  ).toBeTruthy()
  const queue = screen.getByRole("region", { name: "Card Match Reviews" })
  expect(within(queue).getByText("094")).toBeTruthy()
  expect(within(queue).getByText("DAR")).toBeTruthy()
  expect(within(queue).getByText("123")).toBeTruthy()
  expect(within(queue).getByText("456")).toBeTruthy()
  expect(within(queue).getByText("likely-image-match")).toBeTruthy()
  expect(within(queue).getByText("local-image-similarity")).toBeTruthy()
  expect(
    within(queue)
      .getByRole("img", { name: "Collector 094: Basic Darkness Energy" })
      .getAttribute("src")
  ).toBe("https://cards.test/collector.webp")
  expect(
    within(queue)
      .getByRole("img", { name: "Asia DAR: Energi Dasar" })
      .getAttribute("src")
  ).toBe("https://cards.test/asia.webp")
  expect(within(queue).getByText("Image unavailable.")).toBeTruthy()
  expect(within(queue).queryByText("Ready Card")).toBeNull()
  expect(
    within(queue)
      .getAllByRole("button")
      .map((button) => button.textContent)
  ).toEqual(["Refresh reviews"])
})
