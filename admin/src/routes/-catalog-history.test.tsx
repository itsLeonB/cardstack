import { afterEach, expect, it, vi } from "vitest"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { QueryClient } from "@tanstack/react-query"
import {
  RouterProvider,
  createMemoryHistory,
  createRouter,
} from "@tanstack/react-router"
import type { CatalogRun } from "@/generated/models/catalogRun"
import type { CatalogAttempt } from "@/generated/models/catalogAttempt"
import { unknownCatalogSummary } from "@/test-catalog-attempt"
import { routeTree } from "@/routeTree.gen"

// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@clerk/react", () =>
  import("@/test-clerk").then((m) => m.clerkModule())
)

const olderID = "abcdefab-cdef-4000-8000-abcdefabcdef"
const latestID = "00000000-0000-4000-8000-000000000002"
const date = "2026-01-01T00:00:00Z"
const outcomes = {
  missingImages: 0,
  missingSourceImages: 0,
  invalidSourceImages: 0,
  hostingOnly: 0,
  retryableErrors: 0,
  imageRepairs: 0,
  metadataTakeovers: 0,
  newCards: 0,
  skipped: 0,
  pendingReview: 999,
}
const earlier: CatalogAttempt = {
  id: "00000000-0000-4000-8000-000000000003",
  number: 1,
  version: 1,
  summary: unknownCatalogSummary,
  complete: true,
  status: "failed",
  startedAt: date,
  updatedAt: date,
  finishedAt: date,
  steps: [
    {
      name: "ingest-asia",
      operation: "ingest-asia",
      status: "completed-with-warnings",
      startedAt: date,
      finishedAt: date,
      error: "",
      affectedCount: null,
      unit: "records",
      outcomes: { ...outcomes, pendingReview: 7 },
    },
  ],
}
const latest: CatalogAttempt = {
  ...earlier,
  id: latestID,
  number: 2,
  status: "completed",
  steps: [],
}
const saved: CatalogRun = {
  id: olderID,
  state: "success",
  step: "collect-embeddings",
  error: "",
  outcomes,
  attemptNumber: 2,
  attempt: latest,
  createdAt: date,
  updatedAt: date,
}

function renderHistory(
  delayed?: Promise<Response>,
  selectedOverride?: CatalogRun
) {
  vi.stubEnv("VITE_CLERK_PUBLISHABLE_KEY", "pk_test_catalog")
  const reads: string[] = []
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const url = new URL(input, "http://localhost")
      if (url.pathname === "/admin/check")
        return new Response(null, { status: 204 })
      reads.push(url.search)
      const run = url.searchParams.get("run") ?? latestID
      const attempt = url.searchParams.get("attempt")
      if (attempt === "2" && delayed) return delayed
      return Response.json({
        data: {
          active: null,
          runs: [
            {
              id: latestID,
              state: "success",
              attemptCount: 1,
              createdAt: "2026-01-02T00:00:00Z",
            },
            { id: olderID, state: "success", attemptCount: 2, createdAt: date },
          ],
          selected: selectedOverride ?? {
            ...saved,
            id: run,
            attemptNumber: run === latestID ? 1 : 2,
            attempt:
              run === latestID
                ? { ...latest, number: 1 }
                : attempt === "1"
                  ? earlier
                  : latest,
          },
          attempts:
            run === latestID
              ? []
              : [
                  {
                    number: 2,
                    status: "completed",
                    complete: true,
                    startedAt: date,
                  },
                  {
                    number: 1,
                    status: "failed",
                    complete: true,
                    startedAt: date,
                  },
                ],
        },
      })
    })
  )
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: ["/catalog-workflow"] }),
    context: { queryClient, auth: { isSignedIn: async () => true } },
  })
  render(<RouterProvider router={router} />)
  return { router, reads }
}

it.each([1, 2])(
  "keeps attempt %s and Restart usable when an older API omits the summary",
  async (number) => {
    const attempt = { ...earlier, number }
    Reflect.deleteProperty(attempt, "summary")
    renderHistory(undefined, { ...saved, state: "failed", attempt })
    expect(
      await screen.findByRole("heading", { name: "Attempt " + number })
    ).toBeTruthy()
    expect(screen.getByText("Pending reviews: 7")).toBeTruthy()
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Restart" })
        .disabled
    ).toBe(false)
    expect(
      screen.getByText("New Cards (distinct, attempt changes): Unknown")
    ).toBeTruthy()
  }
)

it("summarizes only the selected attempt and separates confirmed recovery from unresolved rechecks", async () => {
  const failure = {
    step: "ingest-asia",
    source: "pokemon-asia",
    operation: "fetch-card-detail",
    reason: "Source request failed.",
    severity: "retryable-error" as const,
    recordedAt: date,
    affectedCount: 1,
    unit: "source records",
    impact: "One record needs another check.",
    action: "Check source access.",
  }
  const attempt: CatalogAttempt = {
    ...latest,
    version: 2,
    summary: {
      stepStatuses: {
        completed: 2,
        "completed-with-warnings": 1,
        "partially-failed": 1,
        blocked: 1,
      },
      newCards: 2,
      updatedCards: 3,
      imageRepairs: 4,
      pendingReview: 5,
      warningGroups: 1,
      failureGroups: 2,
    },
    recovery: {
      comparedTo: 1,
      recovered: [{ ...failure, identifiers: ["recovered-record"] }],
      recurring: [{ ...failure, identifiers: ["recurring-record"] }],
      new: [{ ...failure, identifiers: ["new-record"] }],
      unresolved: [{ ...failure, identifiers: ["unresolved-record"] }],
    },
  }
  renderHistory(undefined, { ...saved, attempt })
  const summary = await screen.findByRole("region", { name: "Attempt summary" })
  expect(
    within(summary).getByText("New Cards (distinct, attempt changes): 2")
  ).toBeTruthy()
  expect(
    within(summary).getByText("Updated Cards (distinct, attempt changes): 3")
  ).toBeTruthy()
  expect(
    within(summary).getByText("Image repairs (attempt changes): 4")
  ).toBeTruthy()
  expect(
    within(summary).getByText("Pending reviews (attempt snapshot): 5")
  ).toBeTruthy()
  expect(within(summary).getByText("Warning groups: 1")).toBeTruthy()
  expect(within(summary).getByText("Failure groups: 2")).toBeTruthy()
  expect(within(summary).getByText("completed: 2")).toBeTruthy()
  const recovery = screen.getByRole("region", {
    name: "Recovery across attempts",
  })
  for (const label of [
    "Confirmed recoveries: 1",
    "Recurring failures: 1",
    "New failures: 1",
    "Unresolved rechecks: 1",
  ])
    expect(within(recovery).getByText(label)).toBeTruthy()
  fireEvent.click(within(recovery).getByText("Unresolved rechecks: 1"))
  expect(within(recovery).getByText(/unresolved-record/)).toBeTruthy()
  expect(
    within(recovery).getByText(
      /Missing evidence, skipped work and incomplete reports do not confirm recovery/
    )
  ).toBeTruthy()
  expect(screen.queryByText(/999/)).toBeNull()
})

it.each([
  {
    name: "legacy",
    selected: { ...saved, attemptNumber: 0, attempt: null },
    label: /Legacy run: no attempt history/,
    count: "Pending review: 999",
  },
  {
    name: "incomplete",
    selected: { ...saved, attempt: { ...earlier, complete: false } },
    label: /Reporting incomplete. Catalog work may have continued/,
    count: "Pending reviews: 7",
  },
  {
    name: "missing",
    selected: { ...saved, attempt: null },
    label: /Reporting incomplete. The attempt report is unavailable/,
    count: null,
  },
])(
  "labels $name reports without replacing missing evidence with current totals",
  async ({ selected, label, count }) => {
    renderHistory(undefined, selected)
    expect(await screen.findByText(label)).toBeTruthy()
    if (count) expect(screen.getByText(count)).toBeTruthy()
    else expect(screen.queryByText(/999/)).toBeNull()
  }
)

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

it("defaults to latest and submits run and collapsed attempt selection without changing the worker", async () => {
  const { router } = renderHistory()
  const select = await screen.findByRole<HTMLSelectElement>("combobox", {
    name: "Catalog run",
  })
  expect(select.value).toBe("")
  expect(
    within(select).getByRole("option", { name: /2 attempts/ }).textContent
  ).toContain("success")
  expect(
    within(select).getByRole("option", { name: /2 attempts/ }).textContent
  ).toContain(new Date(date).toLocaleString())
  const user = userEvent.setup()
  for (let tabs = 0; tabs < 30 && document.activeElement !== select; tabs++)
    await user.tab()
  expect(document.activeElement).toBe(select)
  await user.selectOptions(select, olderID)
  fireEvent.submit(screen.getByRole("form", { name: "Run history" }))
  await waitFor(() =>
    expect(router.state.location.search).toEqual({ run: olderID })
  )
  const disclosure = await screen.findByText("Previous attempts")
  expect(disclosure.closest("details")?.open).toBe(false)
  fireEvent.click(disclosure)
  const attempt = screen.getByRole<HTMLSelectElement>("combobox", {
    name: "Saved attempt",
  })
  for (let tabs = 0; tabs < 30 && document.activeElement !== attempt; tabs++)
    await user.tab()
  expect(document.activeElement).toBe(attempt)
  await user.selectOptions(attempt, "1")
  fireEvent.submit(screen.getByRole("form", { name: "Attempt history" }))
  await screen.findByRole("heading", { name: "Attempt 1" })
  expect(router.state.location.search).toEqual({ run: olderID, attempt: 1 })
  expect(screen.getByText("Pending reviews: 7")).toBeTruthy()
  expect(screen.queryByText(/999/)).toBeNull()
  const calls = vi.mocked(globalThis.fetch).mock.calls
  expect(calls.every((call) => call[1]?.method !== "POST")).toBe(true)
})

it.each([olderID.toUpperCase(), "AbCdEfAb-CdEf-4000-8000-aBcDeFaBcDeF"])(
  "selects the saved run from a case-insensitive UUID: %s",
  async (id) => {
    const { router } = renderHistory()
    await screen.findByRole("combobox", { name: "Catalog run" })
    await act(() =>
      router.navigate({
        to: "/catalog-workflow",
        search: { run: id },
      })
    )
    await screen.findByRole("heading", { name: "Attempt 2" })
    expect(
      screen.getByRole<HTMLSelectElement>("combobox", {
        name: "Catalog run",
      }).value
    ).toBe(olderID)
    fireEvent.submit(screen.getByRole("form", { name: "Run history" }))
    await waitFor(() =>
      expect(router.state.location.search).toEqual({ run: olderID })
    )
  }
)

it("does not replace a selected historical report with a late response for another attempt", async () => {
  let resolve!: (response: Response) => void
  const delayed = new Promise<Response>((done) => {
    resolve = done
  })
  const { router, reads } = renderHistory(delayed)
  await screen.findByRole("heading", { name: "Attempt 1" })
  void router.navigate({
    to: "/catalog-workflow",
    search: { run: olderID, attempt: 2 },
  })
  await waitFor(() => expect(reads).toContain(`?run=${olderID}&attempt=2`))
  await router.navigate({
    to: "/catalog-workflow",
    search: { run: olderID, attempt: 1 },
  })
  await screen.findByText("Pending reviews: 7")
  await act(async () => {
    resolve(Response.json({ data: { active: null, selected: saved } }))
  })
  await waitFor(() =>
    expect(screen.queryByText("Loading workflow…")).toBeNull()
  )
  expect(screen.getByRole("heading", { name: "Attempt 1" })).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Attempt 2" })).toBeNull()
  expect(screen.getByText("Pending reviews: 7")).toBeTruthy()
})
