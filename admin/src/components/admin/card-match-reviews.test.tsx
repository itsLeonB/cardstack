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

it("reopens a saved decision held by changed identity before resolving it", async () => {
  const record = {
    id: "changed-saved",
    expansionSetId: "set-1",
    source: "pokemon-asia",
    upstreamId: "saved-asia",
    number: "002",
    name: "Changed observation",
    cardId: "accepted",
    acceptedExpansionSetId: "set-1",
    acceptedNumber: "001",
    decision: "same",
    reason: "source-identity-changed",
    work: "review",
    reviewVersion: "changed-version",
    candidates: [],
  }
  const decisions: string[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST") {
        const body = JSON.parse(String(init.body))
        expect(body.reviewVersion).toBe(record.reviewVersion)
        decisions.push(body.decision)
        if (body.decision === "reopen") {
          record.decision = "pending"
          record.reason = "review-pending"
          record.reviewVersion = "reopened-version"
        } else {
          expect(body.decision).toBe("same")
          expect(body.cardId).toBe("accepted")
          record.decision = "same"
          record.reason = ""
          record.work = "final"
        }
        return json(record)
      }
      return json([record])
    })
  )
  renderReviews()
  fireEvent.change(await screen.findByLabelText("View"), {
    target: { value: "saved" },
  })
  fireEvent.click(
    await screen.findByRole("button", { name: "Reopen decision" })
  )
  await screen.findByRole("option", { name: "Saved decisions (0)" })
  fireEvent.change(screen.getByLabelText("View"), {
    target: { value: "pending" },
  })
  fireEvent.click(
    await screen.findByRole("button", {
      name: "Confirm correction to accepted Card",
    })
  )
  await screen.findByText("No pending Card Match Reviews match these filters.")
  expect(decisions).toEqual(["reopen", "same"])
})

it("compares a changed source with the accepted Card even without candidates", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json([
        {
          id: "changed",
          expansionSetId: "set-1",
          source: "pokemon-asia",
          upstreamId: "asia-one",
          number: "002",
          name: "Changed observation",
          imageUrl: "https://cards.test/new.webp",
          cardId: "accepted",
          acceptedExpansionSetId: "set-1",
          acceptedNumber: "001",
          reason: "source-identity-changed",
          work: "review",
          candidates: [],
          acceptedCard: {
            id: "accepted",
            expansionSetId: "set-1",
            localId: "001",
            name: "Accepted printing",
            imageUrl: "https://cards.test/accepted.webp",
          },
        },
      ])
    )
  )
  renderReviews()
  const evidence = await screen.findByRole("region", {
    name: "Accepted Card evidence",
  })
  expect(within(evidence).getByText("001: Accepted printing")).toBeTruthy()
  expect(
    within(evidence)
      .getByRole("img", { name: "001: Accepted printing" })
      .getAttribute("src")
  ).toBe("https://cards.test/accepted.webp")
  expect(
    screen
      .getByRole("img", { name: "Asia 002: Changed observation" })
      .getAttribute("src")
  ).toBe("https://cards.test/new.webp")
  expect(
    screen.getByRole("button", { name: "Confirm correction to accepted Card" })
  ).toBeTruthy()
})

it.each(["same", "different"])(
  "reopens a saved %s decision without changing its Card link",
  async (decision) => {
    let reopened = false
    let corrected = false
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "POST") {
          expect(JSON.parse(String(init.body))).toEqual(
            reopened
              ? {
                  expansionSetId: "set-1",
                  reviewVersion: "reopened-evidence",
                  decision: "same",
                  cardId: "accepted-card",
                }
              : {
                  expansionSetId: "set-1",
                  reviewVersion: "saved-evidence",
                  decision: "reopen",
                }
          )
          corrected = reopened
          reopened = true
          return json({})
        }
        if (corrected) return json([])
        return json([
          {
            id: "saved-source",
            expansionSetId: "set-1",
            source: "pokemon-asia",
            upstreamId: "saved-asia",
            number: "001",
            name: "Saved energy",
            cardId: "accepted-card",
            acceptedNumber: "001",
            acceptedExpansionSetId: "set-1",
            decision: reopened ? "pending" : decision,
            reason: reopened ? "review-pending" : "",
            work: reopened ? "review" : "final",
            reviewVersion: reopened ? "reopened-evidence" : "saved-evidence",
            candidates: [],
            decisionHistory: [
              {
                decision,
                reviewVersion: "prior-evidence",
                source: "pokemon-asia",
                upstreamId: "saved-asia",
                expansionSetId: "set-1",
                number: "0001",
                name: "Prior energy",
                reason: "similar-image",
                candidates: [],
                acceptedCardId: "accepted-card",
                acceptedNumber: "001",
                acceptedExpansionSetId: "set-1",
                acceptedCard: { Name: "Protected energy", LocalID: "001" },
              },
            ],
          },
        ])
      })
    )
    renderReviews()
    await screen.findByRole("option", { name: "Saved decisions (1)" })
    fireEvent.change(screen.getByLabelText("View"), {
      target: { value: "saved" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Reopen decision" }))
    await screen.findByRole("option", { name: "Saved decisions (0)" })
    fireEvent.change(screen.getByLabelText("View"), {
      target: { value: "pending" },
    })
    expect(await screen.findByText("Awaiting Admin review")).toBeTruthy()
    fireEvent.click(screen.getByText("Decision history (1)"))
    expect(screen.getByText("Asia 0001: Prior energy")).toBeTruthy()
    expect(
      screen.getByText("Accepted values: Protected energy; number: 001.")
    ).toBeTruthy()
    expect(
      screen.getByText("Accepted Card: accepted-card; set: set-1; number: 001.")
    ).toBeTruthy()
    fireEvent.click(
      screen.getByRole("button", {
        name: "Confirm correction to accepted Card",
      })
    )
    expect(
      await screen.findByText(
        "No pending Card Match Reviews match these filters."
      )
    ).toBeTruthy()
  }
)

it("resolves a moved observation from the accepted Card's set without redefining that Card", async () => {
  let resolved = false
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST") {
        expect(JSON.parse(String(init.body))).toEqual({
          expansionSetId: "set-2",
          reviewVersion: "moved-evidence",
          decision: "different",
        })
        resolved = true
        return json({})
      }
      return json(
        resolved
          ? []
          : [
              {
                id: "moved-source",
                expansionSetId: "set-2",
                source: "pokemon-asia",
                upstreamId: "asia-moved",
                number: "002",
                name: "Moved Card",
                cardId: "old-card",
                acceptedExpansionSetId: "set-1",
                acceptedNumber: "001",
                decision: "pending",
                reason: "source-identity-changed",
                work: "review",
                reviewVersion: "moved-evidence",
                candidates: [],
              },
            ]
      )
    })
  )
  renderReviews()
  const different = await screen.findByRole("button", {
    name: "Create a different Card",
  })
  expect(
    screen.queryByRole("button", {
      name: "Confirm correction to accepted Card",
    })
  ).toBeNull()
  fireEvent.click(different)
  expect(
    await screen.findByText(
      "No pending Card Match Reviews match these filters."
    )
  ).toBeTruthy()
})

it("records a same-Card proposal between existing Cards as merge-required", async () => {
  let proposed = false
  const fetcher = vi.fn(
    async (_input: RequestInfo | URL, init?: RequestInit) => {
      const record = {
        id: "linked-source",
        expansionSetId: "set-1",
        source: "pokemon-asia",
        upstreamId: "asia-existing",
        number: "DAR",
        name: "Existing energy",
        cardId: "original-card",
        decision: proposed ? "same" : "",
        reason: proposed ? "card-merge-required" : "",
        work: "review",
        reviewVersion: "existing-evidence",
        candidates: [
          {
            cardId: "other-card",
            source: "tcgcollector",
            upstreamId: "collector-existing",
            number: "100",
            name: "Other energy",
            reason: "similar-image",
          },
        ],
      }
      if (init?.method === "POST") {
        expect(JSON.parse(String(init.body))).toEqual({
          expansionSetId: "set-1",
          reviewVersion: "existing-evidence",
          decision: "same",
          cardId: "other-card",
        })
        proposed = true
        return json(record)
      }
      return json([record])
    }
  )
  vi.stubGlobal("fetch", fetcher)
  renderReviews()
  fireEvent.click(
    await screen.findByRole("button", { name: "Confirm same Card" })
  )
  expect(
    await screen.findByText(
      "Card Merge required. Both Cards and their holdings stay unchanged."
    )
  ).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm same Card" })).toBeNull()
})

it("keeps a stale review visible and shows the failed decision inline", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST")
        return new Response(
          JSON.stringify({
            detail:
              "Source evidence changed; refresh the review before deciding",
          }),
          {
            status: 409,
            headers: { "content-type": "application/problem+json" },
          }
        )
      return json([
        {
          id: "stale",
          expansionSetId: "set-1",
          source: "pokemon-asia",
          upstreamId: "asia-stale",
          number: "M-P",
          name: "Stale review",
          reason: "number-reused-by-source",
          work: "review",
          reviewVersion: "old-evidence",
          candidates: [],
        },
      ])
    })
  )
  renderReviews()
  fireEvent.click(
    await screen.findByRole("button", { name: "Create a different Card" })
  )
  expect((await screen.findByRole("alert")).textContent).toBe(
    "Source evidence changed; refresh the review before deciding"
  )
  expect(screen.getByText("Asia M-P: Stale review")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Refresh reviews" })).toBeTruthy()
})

it("shows a required Card Merge without offering source reassignment", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json([
        {
          id: "merge",
          expansionSetId: "set-1",
          source: "pokemon-asia",
          upstreamId: "asia-merge",
          number: "001",
          name: "Existing Card",
          cardId: "original-card",
          decision: "same",
          decisionCardId: "other-card",
          reason: "card-merge-required",
          work: "review",
          reviewVersion: "merge-evidence",
          candidates: [],
        },
      ])
    )
  )
  renderReviews()
  expect(
    await screen.findByText(
      "Card Merge required. Both Cards and their holdings stay unchanged."
    )
  ).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm same Card" })).toBeNull()
  expect(
    screen.queryByRole("button", { name: "Create a different Card" })
  ).toBeNull()
})

it.each([
  ["Confirm same Card", "same", "existing-card"],
  ["Create a different Card", "different", undefined],
  ["Leave pending", "pending", undefined],
])("saves %s and refreshes the review", async (label, decision, cardId) => {
  let resolved = false
  const fetcher = vi.fn(
    async (_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST") {
        expect(JSON.parse(String(init.body))).toEqual({
          expansionSetId: "set-1",
          reviewVersion: "current-evidence",
          decision,
          cardId,
        })
        resolved = true
        return json({})
      }
      return json(
        resolved && decision !== "pending"
          ? []
          : [
              {
                id: "source-1",
                expansionSetId: "set-1",
                source: "pokemon-asia",
                upstreamId: "asia-1",
                number: "DAR",
                name: "Energy",
                reason: resolved ? "review-pending" : "likely-duplicate",
                decision: resolved ? "pending" : "",
                work: "review",
                reviewVersion: "current-evidence",
                candidates: [
                  {
                    cardId: "existing-card",
                    source: "tcgcollector",
                    upstreamId: "collector-1",
                    number: "100",
                    name: "Energy",
                    reason: "similar-image",
                  },
                ],
              },
            ]
      )
    }
  )
  vi.stubGlobal("fetch", fetcher)
  renderReviews()
  fireEvent.click(await screen.findByRole("button", { name: label }))
  if (decision === "pending") {
    expect(
      await screen.findByText("review-pending", { selector: "dd" })
    ).toBeTruthy()
    expect(screen.getByText("Asia DAR: Energy")).toBeTruthy()
  } else {
    expect(
      await screen.findByText(
        "No pending Card Match Reviews match these filters."
      )
    ).toBeTruthy()
  }
  const post = fetcher.mock.calls.find(([, init]) => init?.method === "POST")
  expect(String(post?.[0])).toContain(
    "/admin/card-source-records/source-1/resolve"
  )
})

it("renders upstream text without HTML and rejects unsafe image and source links", async () => {
  const name = "<img src=x onerror=alert(1)>"
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json([
        {
          id: "unsafe",
          expansionSetId: "set-1",
          source: "pokemon-asia",
          upstreamId: "untrusted",
          number: "001",
          name,
          reason: "review-pending",
          work: "review",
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
    await screen.findByText(
      "No pending Card Match Reviews match these filters."
    )
  ).toBeTruthy()
})

it("shows held source evidence and candidate images", async () => {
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
          expansionSetId: "set-1",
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
          expansionSetId: "set-1",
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
          expansionSetId: "set-1",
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
      "1 pending reviews remaining (1 across all sets in this queue)."
    )
  ).toBeTruthy()
  const queue = screen.getByRole("region", { name: "Card Match Reviews" })
  expect(within(queue).getByText("094")).toBeTruthy()
  expect(within(queue).getByText("DAR")).toBeTruthy()
  expect(within(queue).getByText("123")).toBeTruthy()
  expect(within(queue).getByText("456")).toBeTruthy()
  expect(
    within(queue).getByText("likely-image-match", { selector: "dd" })
  ).toBeTruthy()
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
  fireEvent.error(
    within(queue).getByRole("img", { name: "Asia DAR: Energi Dasar" })
  )
  expect(within(queue).getByText("Image unavailable.")).toBeTruthy()
  expect(within(queue).queryByText("Ready Card")).toBeNull()
  expect(
    within(queue).getByRole("button", { name: "Confirm same Card" })
  ).toBeTruthy()
})
