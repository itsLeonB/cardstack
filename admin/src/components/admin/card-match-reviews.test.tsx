import { afterEach, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
  waitFor,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { CardMatchReviews } from "./card-match-reviews"
import type { CardSourceRecord } from "@/generated/models"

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

// Existing flow fixtures describe a full queue; serve them through the paged API contract.
function reviewServer(
  handler: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
) {
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const response = await handler(input, init)
    if (init?.method === "POST" || !response.ok) return response
    const body: { data: CardSourceRecord[] } = await response.json()
    const url = new URL(String(input))
    const pending = body.data.filter((record) => record.work === "review")
    const saved = body.data.filter(
      (record) =>
        ["same", "different"].includes(record.decision) &&
        record.reason !== "card-merge-required"
    )
    const reason = url.searchParams.get("reason")
    const filtered = pending.filter(
      (record) => !reason || record.reason === reason
    )
    const records = url.searchParams.get("view") === "saved" ? saved : filtered
    const limit = Number(url.searchParams.get("limit") ?? 20)
    const page = Math.min(
      Number(url.searchParams.get("page") ?? 1),
      Math.max(1, Math.ceil(records.length / limit))
    )
    return Response.json({
      data: records.slice((page - 1) * limit, page * limit),
      meta: {
        total: records.length,
        page,
        limit,
        pending: filtered.length,
        pendingAll: pending.length,
        expansionSets: [],
        saved: saved.length,
        reasons: [
          ...new Set(pending.map((record) => record.reason).filter(Boolean)),
        ].sort(),
      },
    })
  })
}

it("orders View before eligible Expansion Sets and keeps selections only while eligible", async () => {
  const savedScopes: (string | null)[] = []
  let delayView = false
  let finishView!: (response: Response) => void
  const delayedView = new Promise<Response>((resolve) => {
    finishView = resolve
  })
  let delayReason = false
  let finishReason!: (response: Response) => void
  const delayedReason = new Promise<Response>((resolve) => {
    finishReason = resolve
  })
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input))
      if (url.pathname === "/catalog/series")
        return json({
          series: [
            {
              id: "series",
              expansionSets: [{ id: "shared", name: "Shared", code: "BOTH" }],
            },
          ],
          ungroupedExpansionSets: [
            { id: "pending-only", name: "Pending only", code: "P" },
            { id: "saved-only", name: "Saved only", code: "S" },
            { id: "empty", name: "Empty", code: "ZERO" },
          ],
        })
      if (url.searchParams.get("view") === "saved")
        savedScopes.push(url.searchParams.get("expansionSetId"))
      if (delayView && url.searchParams.get("view") === "saved")
        return delayedView
      if (delayReason && url.searchParams.has("reason")) return delayedReason
      return Response.json({
        data: [],
        meta: {
          page: 1,
          limit: 20,
          total: 0,
          pending: 0,
          pendingAll: 24,
          saved: 0,
          reasons: ["review-pending", "source-identity-changed"],
          expansionSets: [
            { expansionSetId: "shared", pending: 23, saved: 1 },
            { expansionSetId: "pending-only", pending: 1, saved: 0 },
            { expansionSetId: "saved-only", pending: 0, saved: 1 },
          ],
        },
      })
    })
  )
  renderReviews("")
  await screen.findByRole("option", { name: "Shared (BOTH)" })
  expect(screen.getAllByRole("combobox")).toEqual([
    screen.getByRole("combobox", { name: "View" }),
    screen.getByRole("combobox", { name: "Expansion Set" }),
    screen.getByRole("combobox", { name: "Hold reason" }),
  ])
  const set = screen.getByLabelText<HTMLSelectElement>("Expansion Set")
  const options = () =>
    within(set)
      .getAllByRole("option")
      .map((option) => option.textContent)
  expect(options()).toEqual([
    "All Expansion Sets",
    "Shared (BOTH)",
    "Pending only (P)",
  ])
  fireEvent.change(set, { target: { value: "shared" } })
  await screen.findByRole("option", { name: "source-identity-changed" })
  delayReason = true
  fireEvent.change(screen.getByLabelText("Hold reason"), {
    target: { value: "source-identity-changed" },
  })
  await screen.findByText("Loading Card Match Reviews...")
  expect(set.value).toBe("shared")
  expect(options()).toContain("Pending only (P)")
  delayReason = false
  finishReason(new Response(null, { status: 503 }))
  await screen.findByRole("alert")
  expect(set.value).toBe("shared")
  expect(screen.getByLabelText<HTMLSelectElement>("Hold reason").value).toBe(
    "source-identity-changed"
  )
  expect(options()).toContain("Pending only (P)")
  fireEvent.change(screen.getByLabelText("View"), {
    target: { value: "saved" },
  })
  await waitFor(() =>
    expect(options()).toEqual([
      "All Expansion Sets",
      "Shared (BOTH)",
      "Saved only (S)",
    ])
  )
  expect(set.value).toBe("shared")
  fireEvent.change(screen.getByLabelText("View"), {
    target: { value: "pending" },
  })
  await screen.findByRole("option", { name: "Pending only (P)" })
  fireEvent.change(set, { target: { value: "pending-only" } })
  savedScopes.length = 0
  delayView = true
  fireEvent.change(screen.getByLabelText("View"), {
    target: { value: "saved" },
  })
  await screen.findByText("Loading Card Match Reviews...")
  expect(set.value).toBe("pending-only")
  expect(options()).toContain("Pending only (P)")
  finishView(new Response(null, { status: 503 }))
  await screen.findByRole("alert")
  expect(set.value).toBe("pending-only")
  expect(options()).toContain("Pending only (P)")
  delayView = false
  fireEvent.click(screen.getByRole("button", { name: "Retry reviews" }))
  await waitFor(() => expect(savedScopes).toContain(null))
  expect(set.value).toBe("")
  expect(options()).not.toContain("Pending only (P)")
})

function renderReviews(setId: string | undefined = "set-1") {
  return render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <CardMatchReviews setId={setId} />
    </QueryClientProvider>
  )
}

it("reports completed decisions without counting untouched follow-up rows", async () => {
  let saved = false
  const created = {
    id: "created",
    name: "New Card",
    expansionSetId: "set-1",
    acceptedExpansionSetId: "set-1",
    cardId: "new-card",
    number: "001",
    source: "pokemon-asia",
    upstreamId: "1",
    decision: "different",
    reason: "",
    work: "unfinished",
    reviewVersion: "receipt",
    candidates: [],
  }
  const followup = {
    id: "followup",
    name: "Follow-up Card",
    expansionSetId: "set-1",
    acceptedExpansionSetId: "set-1",
    cardId: "old-card",
    decisionCardId: "proposed",
    number: "002",
    source: "pokemon-asia",
    upstreamId: "2",
    decision: "same",
    reason: "card-merge-required",
    work: "review",
    reviewVersion: "receipt",
    candidates: [],
  }
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input))
      if (url.pathname.endsWith("/preview"))
        return json({
          expansionSetId: "set-1",
          decision: "different",
          count: 1,
          version: "before",
          reviews: [
            {
              review: {
                ...created,
                cardId: undefined,
                acceptedExpansionSetId: undefined,
                decision: "pending",
                reason: "review-pending",
                work: "review",
              },
            },
          ],
        })
      if (url.pathname.endsWith("/resolve")) {
        saved = true
        return json({ count: 1, reviews: [created] })
      }
      return Response.json({
        data: saved
          ? [followup]
          : [{ ...created, decision: "pending", work: "review" }, followup],
        meta: {
          total: saved ? 1 : 2,
          page: 1,
          limit: 20,
          pending: saved ? 1 : 2,
          pendingAll: saved ? 1 : 2,
          saved: saved ? 1 : 0,
          expansionSets: [],
          reasons: [],
        },
      })
    })
  )
  renderReviews()
  const trigger = await screen.findByRole("button", {
    name: "Create different cards for all",
  })
  await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
  fireEvent.click(trigger)
  const dialog = await screen.findByRole("alertdialog")
  const confirm = await within(dialog).findByRole("button", {
    name: "Confirm 1 reviews",
  })
  await waitFor(() => expect(confirm).toHaveProperty("disabled", false))
  fireEvent.click(confirm)
  const results = await screen.findByRole("region", {
    name: "Bulk review results",
  })
  expect(
    within(results).getByText("1 decisions saved. 0 need follow-up.")
  ).toBeTruthy()
  fireEvent.click(within(results).getByText("Review results"))
  expect(within(results).getByText("Separate Card created.")).toBeTruthy()
  expect(within(results).queryByText(/Follow-up Card/)).toBeNull()
  expect(
    await screen.findByRole("button", { name: "Reopen decision" })
  ).toBeTruthy()
})

it("reopens an old cross-set merge proposal from the Pending queue", async () => {
  let reopened = false
  vi.stubGlobal(
    "fetch",
    reviewServer(async (_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST") {
        expect(JSON.parse(String(init.body))).toEqual({
          expansionSetId: "set-2",
          decision: "reopen",
          reviewVersion: "legacy-version",
        })
        reopened = true
      }
      const record = {
        id: "legacy",
        expansionSetId: "set-2",
        acceptedExpansionSetId: "set-1",
        cardId: "original",
        decisionCardId: reopened ? undefined : "proposed",
        name: "Moved Card",
        source: "pokemon-asia",
        upstreamId: "2",
        number: "002",
        decision: reopened ? "pending" : "same",
        reason: reopened ? "review-pending" : "card-merge-required",
        work: "review",
        reviewVersion: "legacy-version",
        candidates: [],
      }
      return json(init?.method === "POST" ? record : [record])
    })
  )
  renderReviews()
  expect(
    await screen.findByText(/This saved pair spans different Expansion Sets/)
  ).toBeTruthy()
  expect(screen.queryByRole("link", { name: "Open Card merge" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Reopen decision" }))
  expect(
    await screen.findByRole("button", { name: "Create a different Card" })
  ).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm same Card" })).toBeNull()
})

it("keeps follow-up rows pending when no reviews still need a bulk decision", async () => {
  const submissions: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input))
      if (url.pathname.endsWith("/preview"))
        return json({
          expansionSetId: "set-1",
          decision: "same",
          count: 0,
          version: "empty",
          reviews: [],
        })
      if (init?.method === "POST")
        submissions.push(JSON.parse(String(init.body)))
      return Response.json({
        data: [
          {
            id: "follow-up",
            expansionSetId: "set-1",
            acceptedExpansionSetId: "set-1",
            name: "Follow-up Card",
            source: "pokemon-asia",
            upstreamId: "1",
            number: "001",
            decision: "same",
            reason: "card-merge-required",
            work: "review",
            candidates: [],
          },
        ],
        meta: {
          total: 1,
          page: 1,
          limit: 20,
          pending: 1,
          pendingAll: 1,
          saved: 0,
          expansionSets: [],
          reasons: [],
        },
      })
    })
  )
  renderReviews()
  const trigger = await screen.findByRole("button", {
    name: "Confirm all as same Card",
  })
  await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
  fireEvent.click(trigger)
  const dialog = await screen.findByRole("alertdialog")
  expect(
    await within(dialog).findByText(/No reviews still need a decision/)
  ).toBeTruthy()
  expect(
    within(dialog).getByRole("button", { name: "Confirm 0 reviews" })
  ).toHaveProperty("disabled", true)
  fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }))
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull())
  expect(
    screen.getByText("Asia 001: Follow-up Card", { exact: true })
  ).toBeTruthy()
  expect(screen.getByText(/1 pending reviews remaining/)).toBeTruthy()
  expect(submissions).toEqual([])
})

it("discloses a moved Card's destination Expansion Set before creating it", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input))
      if (url.pathname === "/catalog/series")
        return json({
          series: [],
          ungroupedExpansionSets: [
            { id: "set-1", name: "Original Set", code: "OLD" },
            { id: "set-2", name: "Destination Set", code: "NEW" },
          ],
        })
      if (url.pathname.endsWith("/preview"))
        return json({
          expansionSetId: "set-1",
          decision: "different",
          count: 1,
          version: "moved",
          reviews: [
            {
              review: {
                id: "moved",
                expansionSetId: "set-2",
                name: "Moved Card",
                number: "002",
                source: "pokemon-asia",
                upstreamId: "2",
              },
            },
          ],
        })
      return Response.json({
        data: [],
        meta: {
          total: 0,
          page: 1,
          limit: 20,
          pending: 1,
          pendingAll: 1,
          saved: 0,
          expansionSets: [{ expansionSetId: "set-1", pending: 1, saved: 0 }],
          reasons: [],
        },
      })
    })
  )
  renderReviews("")
  await screen.findByRole("option", { name: "Original Set (OLD)" })
  fireEvent.change(screen.getByLabelText("Expansion Set"), {
    target: { value: "set-1" },
  })
  const trigger = screen.getByRole("button", {
    name: "Create different cards for all",
  })
  await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
  fireEvent.click(trigger)
  const dialog = await screen.findByRole("alertdialog")
  expect(
    await within(dialog).findByText(
      "Create a separate Card in Destination Set (NEW)."
    )
  ).toBeTruthy()
  expect(
    within(dialog).getByText("Different from the selected Expansion Set.")
  ).toBeTruthy()
})

it.each([
  [
    Response.json(
      { detail: "Every review needs a target Card" },
      { status: 409 }
    ),
    "Every review needs a target Card",
  ],
  [
    new Response("<private proxy>", { status: 502 }),
    "Could not preview the reviews.",
  ],
] as const)(
  "shows a safe failed preview inside the confirmation dialog without saving: %s",
  async (failure, message) => {
    const submissions: unknown[] = []
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input))
        if (url.pathname.endsWith("/preview")) return failure
        if (init?.method === "POST")
          submissions.push(JSON.parse(String(init.body)))
        return Response.json({
          data: [],
          meta: {
            total: 0,
            page: 1,
            limit: 20,
            pending: 1,
            pendingAll: 1,
            saved: 0,
            expansionSets: [],
            reasons: [],
          },
        })
      })
    )
    renderReviews()
    const trigger = await screen.findByRole("button", {
      name: "Confirm all as same Card",
    })
    await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
    fireEvent.click(trigger)
    const dialog = await screen.findByRole("alertdialog")
    expect(await within(dialog).findByRole("alert")).toHaveProperty(
      "textContent",
      message
    )
    expect(submissions).toEqual([])
    expect(
      within(dialog).getByRole("button", { name: /Confirm.*reviews/ })
    ).toHaveProperty("disabled", true)
  }
)

it("discards a late preview after changing Expansion Sets and blocks confirmation while reviews refresh", async () => {
  let finishPreview!: (response: Response) => void
  const oldPreview = new Promise<Response>((resolve) => {
    finishPreview = resolve
  })
  let finishRefresh!: (response: Response) => void
  const refresh = new Promise<Response>((resolve) => {
    finishRefresh = resolve
  })
  let refreshing = false
  let previewFinished = false
  const submissions: unknown[] = []
  const queue = () =>
    Response.json({
      data: [],
      meta: {
        total: 0,
        page: 1,
        limit: 20,
        pending: 1,
        pendingAll: 2,
        saved: 0,
        expansionSets: [],
        reasons: [],
      },
    })
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input))
      if (url.pathname.endsWith("/preview")) {
        const body = JSON.parse(String(init?.body))
        if (body.expansionSetId === "set-1") {
          const response = await oldPreview
          previewFinished = true
          return response
        }
        return json({
          expansionSetId: "set-2",
          decision: "different",
          count: 2,
          version: "second-set",
          reviews: [],
        })
      }
      if (url.pathname.endsWith("/resolve")) {
        submissions.push(JSON.parse(String(init?.body)))
        return json({ count: 2, reviews: [] })
      }
      return refreshing ? refresh : queue()
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const ui = (setId: string) => (
    <QueryClientProvider client={client}>
      <CardMatchReviews setId={setId} />
    </QueryClientProvider>
  )
  const { rerender } = render(ui("set-1"))
  const trigger = await screen.findByRole("button", {
    name: "Create different cards for all",
  })
  await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
  fireEvent.click(trigger)
  await screen.findByText("Preparing all reviews...")
  rerender(ui("set-2"))
  finishPreview(
    json({
      expansionSetId: "set-1",
      decision: "different",
      count: 1,
      version: "old-set",
      reviews: [],
    })
  )
  await waitFor(() => expect(previewFinished).toBe(true))
  expect(screen.queryByRole("alertdialog")).toBeNull()
  const next = screen.getByRole("button", {
    name: "Create different cards for all",
  })
  await waitFor(() => expect(next).toHaveProperty("disabled", false))
  fireEvent.click(next)
  const dialog = await screen.findByRole("alertdialog")
  const confirm = await within(dialog).findByRole("button", {
    name: "Confirm 2 reviews",
  })
  refreshing = true
  const invalidation = client.invalidateQueries({
    queryKey: ["card-source-records"],
  })
  await waitFor(() => expect(confirm).toHaveProperty("disabled", true))
  fireEvent.click(confirm)
  expect(submissions).toEqual([])
  refreshing = false
  finishRefresh(queue())
  await invalidation
  await waitFor(() => expect(confirm).toHaveProperty("disabled", false))
  fireEvent.click(confirm)
  await screen.findByText("2 decisions saved. 0 need follow-up.")
  expect(submissions).toEqual([
    { expansionSetId: "set-2", decision: "different", version: "second-set" },
  ])
})

it("does not report a late bulk save as a result for the newly selected Expansion Set", async () => {
  let finishSave!: (response: Response) => void
  const pendingSave = new Promise<Response>((resolve) => {
    finishSave = resolve
  })
  let secondSetReads = 0
  const submissions: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input))
      if (url.pathname.endsWith("/preview")) {
        const body = JSON.parse(String(init?.body))
        return json({
          expansionSetId: body.expansionSetId,
          decision: "different",
          count: 1,
          version: body.expansionSetId,
          reviews: [],
        })
      }
      if (url.pathname.endsWith("/resolve")) {
        submissions.push(JSON.parse(String(init?.body)))
        return pendingSave
      }
      if (url.searchParams.get("expansionSetId") === "set-2") secondSetReads++
      return Response.json({
        data: [],
        meta: {
          total: 0,
          page: 1,
          limit: 20,
          pending: 1,
          pendingAll: 2,
          saved: 0,
          expansionSets: [],
          reasons: [],
        },
      })
    })
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const ui = (setId: string) => (
    <QueryClientProvider client={client}>
      <CardMatchReviews setId={setId} />
    </QueryClientProvider>
  )
  const { rerender } = render(ui("set-1"))
  const trigger = await screen.findByRole("button", {
    name: "Create different cards for all",
  })
  await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
  fireEvent.click(trigger)
  const dialog = await screen.findByRole("alertdialog")
  fireEvent.click(
    await within(dialog).findByRole("button", { name: "Confirm 1 reviews" })
  )
  await waitFor(() =>
    expect(submissions).toEqual([
      { expansionSetId: "set-1", decision: "different", version: "set-1" },
    ])
  )
  rerender(ui("set-2"))
  await waitFor(() => expect(secondSetReads).toBe(1))
  finishSave(
    json({
      count: 1,
      reviews: [
        {
          id: "old-source",
          expansionSetId: "set-1",
          name: "Old selection",
          work: "final",
          decision: "different",
        },
      ],
    })
  )
  await waitFor(() => expect(secondSetReads).toBeGreaterThan(1))
  expect(
    screen.queryByRole("region", { name: "Bulk review results" })
  ).toBeNull()
  expect(screen.queryByRole("alertdialog")).toBeNull()
  const next = screen.getByRole("button", {
    name: "Create different cards for all",
  })
  await waitFor(() => expect(next).toHaveProperty("disabled", false))
  fireEvent.click(next)
  expect(await screen.findByRole("alertdialog")).toHaveProperty(
    "textContent",
    expect.stringContaining("set-2:")
  )
})

it("keeps a rejected batch open and requires a new preview before retrying", async () => {
  let previews = 0
  const submissions: unknown[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input))
      if (url.pathname.endsWith("/preview")) {
        previews++
        return json({
          expansionSetId: "set-1",
          decision: "different",
          count: 1,
          version: previews === 1 ? "old" : "fresh",
          reviews: [
            {
              review: {
                id: "source-1",
                name: "Source Card",
                number: "1",
                source: "tcgcollector",
                upstreamId: "1",
              },
            },
          ],
        })
      }
      if (url.pathname.endsWith("/resolve")) {
        submissions.push(JSON.parse(String(init?.body)))
        return submissions.length === 1
          ? Response.json(
              { detail: "Source evidence changed; preview again" },
              { status: 409 }
            )
          : json({ count: 1, reviews: [] })
      }
      return Response.json({
        data: [],
        meta: {
          total: 0,
          page: 1,
          limit: 20,
          pending: 1,
          pendingAll: 1,
          saved: 0,
          expansionSets: [],
          reasons: [],
        },
      })
    })
  )
  renderReviews()
  const trigger = await screen.findByRole("button", {
    name: "Create different cards for all",
  })
  await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
  fireEvent.click(trigger)
  const dialog = await screen.findByRole("alertdialog")
  fireEvent.click(
    within(dialog).getByRole("button", { name: "Confirm 1 reviews" })
  )
  const error = await within(dialog).findByRole("alert")
  expect(error.textContent).toBe("Source evidence changed; preview again")
  expect(error.querySelector("svg[aria-hidden=true]")).not.toBeNull()
  expect(dialog.getAttribute("aria-describedby")?.split(" ")).toContain(
    error.id
  )
  expect(
    within(dialog).getByRole("button", { name: "Confirm 1 reviews" })
  ).toHaveProperty("disabled", true)
  expect(screen.queryByText("1 reviews saved.")).toBeNull()
  fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }))
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull())
  fireEvent.click(trigger)
  const refreshed = await screen.findByRole("alertdialog")
  const confirm = await within(refreshed).findByRole("button", {
    name: "Confirm 1 reviews",
  })
  await waitFor(() => expect(confirm).toHaveProperty("disabled", false))
  expect(within(refreshed).queryByRole("alert")).toBeNull()
  fireEvent.click(confirm)
  await screen.findByText("1 decisions saved. 0 need follow-up.")
  expect(submissions).toEqual([
    { expansionSetId: "set-1", decision: "different", version: "old" },
    { expansionSetId: "set-1", decision: "different", version: "fresh" },
  ])
})

it.each([
  ["same", "Confirm all as same Card"],
  ["different", "Create different cards for all"],
] as const)(
  "previews and confirms the set-wide %s action",
  async (decision, action) => {
    const submissions: unknown[] = []
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input))
        if (url.pathname === "/catalog/series")
          return json({
            series: [],
            ungroupedExpansionSets: [
              { id: "set-1", name: "Test Set", code: "TS" },
            ],
          })
        if (url.pathname.endsWith("/preview"))
          return json({
            expansionSetId: "set-1",
            decision,
            count: 21,
            version: "preview-v1",
            reviews: Array.from({ length: 21 }, (_, index) => ({
              review: {
                id: `source-${index}`,
                expansionSetId: "set-1",
                name: `Source ${index + 1}`,
                number: `${index + 1}`,
                upstreamId: `${index + 1}`,
                source: "tcgcollector",
              },
              target:
                decision === "same"
                  ? {
                      id: `target-${index}`,
                      name: `Chosen Card ${index + 1}`,
                      localId: `C${index + 1}`,
                    }
                  : undefined,
            })),
          })
        if (url.pathname.endsWith("/resolve")) {
          submissions.push(JSON.parse(String(init?.body)))
          return json({
            count: 21,
            reviews: Array.from({ length: 21 }, (_, index) => ({
              id: `source-${index}`,
              expansionSetId: "set-1",
              name: `Source ${index + 1}`,
              source: "tcgcollector",
              upstreamId: `${index + 1}`,
              decision,
              work: "final",
              reason: "",
            })),
          })
        }
        return Response.json({
          data: [],
          meta: {
            total: 0,
            page: 1,
            limit: 20,
            pending: submissions.length ? 0 : 21,
            pendingAll: submissions.length ? 0 : 21,
            saved: submissions.length ? 21 : 0,
            expansionSets: [
              {
                expansionSetId: "set-1",
                pending: submissions.length ? 0 : 21,
                saved: submissions.length ? 21 : 0,
              },
            ],
            reasons: [],
          },
        })
      })
    )
    renderReviews("")
    await screen.findByRole("option", { name: "Test Set (TS)" })
    fireEvent.change(screen.getByLabelText("Expansion Set"), {
      target: { value: "set-1" },
    })
    const trigger = await screen.findByRole("button", { name: action })
    await waitFor(() => expect(trigger).toHaveProperty("disabled", false))
    fireEvent.click(trigger)
    const dialog = await screen.findByRole("alertdialog")
    expect(
      within(dialog).getByText(
        /Test Set \(TS\): 21 reviews still need a decision/
      )
    ).toBeTruthy()
    expect(within(dialog).getByText(/Source 21 /)).toBeTruthy()
    if (decision === "same")
      expect(within(dialog).getByText(/Chosen Card 21 /)).toBeTruthy()
    expect(submissions).toEqual([])
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }))
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull())
    expect(submissions).toEqual([])
    fireEvent.click(screen.getByRole("button", { name: action }))
    const reopened = await screen.findByRole("alertdialog")
    fireEvent.click(
      within(reopened).getByRole("button", { name: "Confirm 21 reviews" })
    )
    expect(
      await screen.findByText("21 decisions saved. 0 need follow-up.")
    ).toBeTruthy()
    expect(submissions).toEqual([
      { expansionSetId: "set-1", decision, version: "preview-v1" },
    ])
    await waitFor(() =>
      expect(screen.getByLabelText("Expansion Set")).toHaveProperty("value", "")
    )
    expect(
      screen.getByText("21 decisions saved. 0 need follow-up.")
    ).toBeTruthy()
    await waitFor(() =>
      expect(document.activeElement).toBe(
        screen.getByLabelText("Expansion Set")
      )
    )
  }
)

it.each(["pending", "saved"])(
  "pages the %s queue, resets filters, and clamps after its last decision",
  async (view) => {
    let resolved = false
    const requests: URL[] = []
    const record = (index: number) => ({
      id: String(index),
      expansionSetId: "set-1",
      source: "pokemon-asia",
      upstreamId: String(index),
      number: String(index),
      name: `Printing ${index}`,
      work: "review",
      reason: "review-pending",
      decision: view === "saved" ? "same" : "pending",
      reviewVersion: "full-set-version",
      candidates: [],
    })
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "POST") {
          expect(JSON.parse(String(init.body))).toEqual({
            expansionSetId: "set-1",
            reviewVersion: "full-set-version",
            decision: view === "saved" ? "reopen" : "different",
          })
          resolved = true
          return json({})
        }
        const url = new URL(String(input))
        expect(url.pathname).toBe("/admin/card-match-reviews")
        expect(url.searchParams.get("limit")).toBe("20")
        expect(url.searchParams.get("expansionSetId")).toBe("set-1")
        requests.push(url)
        const page = resolved ? 1 : Number(url.searchParams.get("page"))
        return Response.json({
          data:
            page === 2
              ? [record(21)]
              : Array.from({ length: 20 }, (_, i) => record(i + 1)),
          meta: {
            page,
            limit: 20,
            total: resolved ? 20 : 21,
            pending: resolved ? 20 : 21,
            pendingAll: resolved ? 20 : 21,
            expansionSets: [
              {
                expansionSetId: "set-1",
                pending: resolved ? 20 : 21,
                saved: resolved ? 20 : 21,
              },
            ],
            saved: resolved ? 20 : 21,
            reasons: ["review-pending", "source-identity-changed"],
          },
        })
      })
    )
    renderReviews()
    await screen.findByText("Page 1 of 2")
    if (view === "saved") {
      fireEvent.change(screen.getByLabelText("View"), {
        target: { value: "saved" },
      })
      await screen.findByRole("button", { name: "Next" })
    }
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Next" }).hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Next" }))
    await screen.findByText("Page 2 of 2")
    expect(await screen.findByText("Asia 21: Printing 21")).toBeTruthy()
    fireEvent.change(screen.getByLabelText("View"), {
      target: { value: view === "saved" ? "pending" : "saved" },
    })
    await screen.findByText("Page 1 of 2")
    fireEvent.change(screen.getByLabelText("View"), { target: { value: view } })
    await screen.findByText("Page 1 of 2")
    if (view === "pending") {
      await waitFor(() =>
        expect(
          screen.getByRole("button", { name: "Next" }).hasAttribute("disabled")
        ).toBe(false)
      )
      fireEvent.click(screen.getByRole("button", { name: "Next" }))
      await screen.findByText("Page 2 of 2")
      fireEvent.change(screen.getByLabelText("Hold reason"), {
        target: { value: "source-identity-changed" },
      })
      await screen.findByText("Page 1 of 2")
      expect(requests.at(-1)?.searchParams.get("reason")).toBe(
        "source-identity-changed"
      )
    }
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Next" }).hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Next" }))
    await screen.findByText("Page 2 of 2")
    fireEvent.click(
      await screen.findByRole("button", {
        name: view === "saved" ? "Reopen decision" : "Create a different Card",
      })
    )
    await screen.findByText("Page 1 of 1")
    await waitFor(() =>
      expect(requests.at(-1)?.searchParams.get("page")).toBe("1")
    )
    expect(screen.queryByText("Asia 21: Printing 21")).toBeNull()
    expect(
      screen.getByRole("button", { name: "Next" }).hasAttribute("disabled")
    ).toBe(true)
    resolved = false
    fireEvent.click(screen.getByRole("button", { name: "Refresh reviews" }))
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Next" }).hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Next" }))
    expect(await screen.findByText("Asia 21: Printing 21")).toBeTruthy()
    expect(screen.getByText("Page 2 of 2")).toBeTruthy()
    expect(requests.at(-1)?.searchParams.get("page")).toBe("2")
  }
)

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
    reviewServer(async (_input: RequestInfo | URL, init?: RequestInit) => {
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
    reviewServer(async () =>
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
      reviewServer(async (_input: RequestInfo | URL, init?: RequestInit) => {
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
    fireEvent.click(
      await screen.findByRole("button", { name: "Reopen decision" })
    )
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
    reviewServer(async (_input: RequestInfo | URL, init?: RequestInit) => {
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
  const fetcher = reviewServer(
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
    reviewServer(async (_input: RequestInfo | URL, init?: RequestInit) => {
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
  const error = await screen.findByRole("alert")
  expect(error.textContent).toBe(
    "Source evidence changed; refresh the review before deciding"
  )
  expect(error.querySelector("svg[aria-hidden=true]")).not.toBeNull()
  expect(error.closest("li")?.getAttribute("aria-describedby")).toBe(error.id)
  expect(screen.getByText("Asia M-P: Stale review")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Refresh reviews" })).toBeTruthy()
})

it("shows a required Card Merge without offering source reassignment", async () => {
  vi.stubGlobal(
    "fetch",
    reviewServer(async () =>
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
  const fetcher = reviewServer(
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
    reviewServer(async () =>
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
    reviewServer(async () => json([], failed ? 500 : 200))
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
    reviewServer(async (input: RequestInfo | URL) => {
      const url = new URL(String(input))
      if (
        url.pathname !== "/admin/card-match-reviews" ||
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
