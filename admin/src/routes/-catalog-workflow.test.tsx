import { afterEach, beforeEach, expect, it, vi } from "vitest"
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
import type { AuthGate } from "@/lib/clerk-auth"
import type { CatalogRunView } from "@/generated/models/catalogRunView"
import type { CatalogStepReport } from "@/generated/models/catalogStepReport"
import type { CatalogAttempt } from "@/generated/models/catalogAttempt"
import { unknownCatalogSummary } from "@/test-catalog-attempt"
import { routeTree } from "@/routeTree.gen"

// Clerk is the identity boundary; router, query client, generated calls, and route stay real.
// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@clerk/react", () =>
  import("@/test-clerk").then((m) => m.clerkModule())
)

const runID = "00000000-0000-4000-8000-000000000001"
const run = {
  attempt: null,
  attemptNumber: 0,
  id: runID,
  state: "active",
  step: "host-images",
  error: "",
  outcomes: {
    missingImages: 0,
    missingSourceImages: 0,
    invalidSourceImages: 0,
    hostingOnly: 0,
    retryableErrors: 0,
    imageRepairs: 0,
    metadataTakeovers: 0,
    newCards: 0,
    skipped: 0,
    pendingReview: 0,
  },
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
}

it("cancels Restart without work and requires an explicit choice for unknown provider acceptance", async () => {
  current = {
    active: null,
    selected: { ...run, state: "failed", step: "submit-embeddings" },
  }
  unknownAcceptance = true
  renderAdminAt("/catalog-workflow?run=" + runID)
  fireEvent.click(await screen.findByRole("button", { name: "Restart" }))
  expect(
    await screen.findByText("Known provider jobs to reuse: batches/known.")
  ).toBeTruthy()
  expect(
    screen.getByRole("region", { name: "Restart preview" }).textContent
  ).toContain("duplicate charges")
  expect(screen.queryByRole("button", { name: "Start new attempt" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
  expect(posts).toEqual([])
  expect(screen.queryByRole("region", { name: "Restart preview" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Restart" }))
  fireEvent.click(
    await screen.findByRole("button", { name: "Accept risk and restart" })
  )
  await waitFor(() =>
    expect(posts).toEqual(["/admin/catalog-runs/" + runID + "/retry"])
  )
  expect(postBodies).toEqual([
    { previewToken: "current-preview", confirmUnknownAcceptance: true },
  ])
})
let current: CatalogRunView
let posts: string[]
let postBodies: unknown[]
let readStatus: number
let postStatus: number
let losePostResponse: boolean
let unknownAcceptance: boolean

beforeEach(() => {
  vi.stubEnv("VITE_CLERK_PUBLISHABLE_KEY", "pk_test_catalog")
  current = { active: null, selected: null }
  posts = []
  postBodies = []
  readStatus = 200
  postStatus = 200
  losePostResponse = false
  unknownAcceptance = false
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, options?: RequestInit) => {
      const url = new URL(input, "http://localhost")
      if (url.pathname === "/admin/check")
        return new Response(null, { status: 204 })
      if (url.pathname.endsWith("/restart-preview"))
        return Response.json({
          data: {
            token: "current-preview",
            step: current.selected?.step,
            retained: ["ingest-asia"],
            repeated: [current.selected?.step],
            knownJobs: ["batches/known"],
            requiresConfirmation: unknownAcceptance,
            work: {
              sourceRecords: { unfinished: 2, review: 1 },
              imageCards: 3,
              eligibleEmbeddings: 2,
              knownJobs: ["batches/known"],
              unknownSubmissions: unknownAcceptance ? [runID] : [],
            },
          },
        })
      if (options?.method === "POST") {
        posts.push(url.pathname)
        postBodies.push(
          options.body ? JSON.parse(String(options.body)) : undefined
        )
        if (postStatus !== 200)
          return Response.json(
            { detail: "Worker is unavailable" },
            { status: postStatus }
          )
        const saved = { ...run, step: current.selected?.step ?? "ingest-asia" }
        current = { active: saved, selected: saved }
        if (losePostResponse) throw new Error("controlled lost Start response")
        return Response.json({ data: { admitted: true, run: saved } })
      }
      if (readStatus === 0) throw new Error("controlled offline fixture")
      return Response.json({ data: current }, { status: readStatus })
    })
  )
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

it("shows provider waiting separately from failures and reopens saved collection results", async () => {
  const collection = {
    name: "collect-embeddings",
    operation: "collect-embeddings",
    status: "waiting-for-provider",
    affectedCount: null,
    finishedAt: null,
    outcomes: null,
    unit: "results",
    error: "Invalid results were kept separate from saved results.",
    startedAt: run.createdAt,
    evidence: [
      {
        name: "collect-embedding-results",
        origin: "collect-embeddings",
        recordedAt: run.updatedAt,
        counts: [
          {
            name: "Completed jobs",
            unit: "jobs",
            kind: "attempt-change",
            value: 3,
          },
          {
            name: "Jobs observed processing",
            unit: "jobs",
            kind: "snapshot",
            value: 1,
          },
          {
            name: "Failed jobs",
            unit: "jobs",
            kind: "attempt-change",
            value: 1,
          },
          {
            name: "Saved embeddings",
            unit: "results",
            kind: "attempt-change",
            value: 1,
          },
          {
            name: "Awaiting embeddings",
            unit: "results",
            kind: "snapshot",
            value: 2,
          },
          {
            name: "Invalid embeddings",
            unit: "results",
            kind: "attempt-change",
            value: 1,
          },
          {
            name: "Stale discarded embeddings",
            unit: "results",
            kind: "attempt-change",
            value: 1,
          },
          {
            name: "Failed-to-save embeddings",
            unit: "results",
            kind: "attempt-change",
            value: 0,
          },
        ],
      },
    ],
  } satisfies CatalogStepReport
  const attempt: CatalogAttempt = {
    id: runID,
    number: 1,
    version: 1,
    summary: unknownCatalogSummary,
    complete: true,
    status: "waiting-for-provider",
    finishedAt: null,
    startedAt: run.createdAt,
    updatedAt: run.updatedAt,
    steps: [
      {
        name: "ingest-asia",
        operation: "ingest-asia",
        status: "partially-failed",
        unit: "records",
        error: "Source listing failed.",
        affectedCount: null,
        startedAt: null,
        finishedAt: null,
        outcomes: null,
      },
      collection,
    ],
  }
  current = {
    active: run,
    selected: { ...run, step: "collect-embeddings", attemptNumber: 1, attempt },
  }
  await renderAdminAt("/catalog-workflow?run=" + runID).load()
  expect(
    await screen.findByText(
      "Waiting for provider. Pending jobs are not failures. Saved results are kept."
    )
  ).toBeTruthy()
  expect(screen.getByText("Source listing failed.")).toBeTruthy()
  expect(screen.getByText(collection.error)).toBeTruthy()
  const counts = screen
    .getByRole("heading", { name: "collect embedding results" })
    .closest("section")!
  expect(counts.textContent).toContain("Completed jobs (attempt change):3 jobs")
  expect(counts.textContent).toContain(
    "Awaiting embeddings (snapshot):2 results"
  )
  expect(counts.textContent).toContain(
    "Invalid embeddings (attempt change):1 results"
  )
  expect(counts.textContent).toContain(
    "Stale discarded embeddings (attempt change):1 results"
  )
  expect(counts.textContent).toContain(
    "Failed-to-save embeddings (attempt change):0 results"
  )
  const savedCollection: CatalogStepReport = {
    ...collection,
    status: "partially-failed",
    finishedAt: run.updatedAt,
    evidence: [
      ...collection.evidence,
      {
        ...collection.evidence[0],
        recordedAt: "2026-01-01T00:01:00Z",
        counts: [
          {
            name: "Saved embeddings",
            unit: "results",
            kind: "attempt-change",
            value: 2,
          },
          {
            name: "Jobs observed processing",
            unit: "jobs",
            kind: "snapshot",
            value: 0,
          },
          {
            name: "Awaiting embeddings",
            unit: "results",
            kind: "snapshot",
            value: 0,
          },
        ],
      },
    ],
  }
  current = {
    active: null,
    selected: {
      ...current.selected!,
      state: "failed",
      attempt: {
        ...attempt,
        status: "partially-failed",
        finishedAt: run.updatedAt,
        steps: [attempt.steps[0], savedCollection],
      },
    },
  }
  cleanup()
  await renderAdminAt("/catalog-workflow?run=" + runID).load()
  expect(await screen.findByText("Status: partially failed")).toBeTruthy()
  expect(
    screen.queryByText(
      "Waiting for provider. Pending jobs are not failures. Saved results are kept."
    )
  ).toBeNull()
  expect(screen.getByText("Source listing failed.")).toBeTruthy()
  expect(
    screen.getAllByText("Saved embeddings (attempt change):")[1].parentElement
      ?.textContent
  ).toContain("2 results")
  expect(posts).toEqual([])
})

function renderAdminAt(path: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const auth: AuthGate = { isSignedIn: async () => true }
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [path] }),
    context: { queryClient, auth },
  })
  render(<RouterProvider router={router} />)
  return router
}

function liveProgress(): CatalogRunView {
  const live = {
    ...run,
    attemptNumber: 1,
    attempt: {
      id: runID,
      number: 1,
      version: 1,
      summary: unknownCatalogSummary,
      complete: false,
      status: "running",
      startedAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:02Z",
      heartbeatAt: "2026-01-01T00:00:10Z",
      finishedAt: null,
      steps: [
        {
          name: "host-images",
          operation: "Read source records",
          processed: 3,
          total: 12,
          status: "running" as const,
          startedAt: run.createdAt,
          finishedAt: null,
          error: "",
          affectedCount: null,
          unit: "source records",
          outcomes: null,
        },
      ],
    },
  }
  return { active: live, selected: live }
}

it.each([true, false])(
  "reopens the saved restarted attempt and legacy totals (source counts available: %s)",
  async (sourceCountsAvailable) => {
    current = { active: null, selected: { ...run, state: "failed" } }
    const live = liveProgress().selected!
    const saved: CatalogRunView = {
      active: null,
      selected: {
        ...live,
        state: "success",
        attemptNumber: 2,
        legacyOutcomes: {
          ...run.outcomes,
          version: 1,
          sourceCountsAvailable,
          newCards: 91,
          missingImages: 7,
          cardsWithoutHostedImage: 6,
          hostingOnly: 5,
          missingSourceImages: 4,
          invalidSourceImages: 3,
        },
        attempt: {
          ...live.attempt!,
          number: 2,
          status: "completed",
          complete: true,
          finishedAt: run.updatedAt,
          steps: [],
        },
      },
    }
    const baseFetch = fetch
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, options?: RequestInit) => {
        const response = await baseFetch(input, options)
        if (options?.method === "POST") current = saved
        return response
      })
    )
    renderAdminAt("/catalog-workflow?run=" + runID)
    fireEvent.click(await screen.findByRole("button", { name: "Restart" }))
    fireEvent.click(
      await screen.findByRole("button", { name: "Start new attempt" })
    )
    await screen.findByRole("heading", { name: "Attempt 2" })
    cleanup()
    renderAdminAt("/catalog-workflow?run=" + runID)
    expect(
      await screen.findByRole("heading", { name: "Attempt 2" })
    ).toBeTruthy()
    fireEvent.click(screen.getByText("Legacy totals before Restart"))
    expect(screen.getByText(/New Cards: 91/)).toBeTruthy()
    expect(
      screen.getByText(
        "Saved image gaps (mixed legacy total): 7; Cards without a hosted image: 6; hosting only: " +
          (sourceCountsAvailable ? "5" : "Unknown") +
          "."
      )
    ).toBeTruthy()
    expect(
      screen.getByText(
        "Source records with missing images: " +
          (sourceCountsAvailable ? "4" : "Unknown") +
          "; source records with invalid images: " +
          (sourceCountsAvailable ? "3" : "Unknown") +
          "."
      )
    ).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Restart" })).toBeNull()
  }
)

it("retries a failed Restart preview without dispatching work", async () => {
  current = { active: null, selected: { ...run, state: "failed" } }
  const baseFetch = fetch
  let fail = true
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options?: RequestInit) => {
      if (input.endsWith("/restart-preview") && fail)
        return Promise.resolve(
          Response.json({ detail: "Preview unavailable" }, { status: 503 })
        )
      return baseFetch(input, options)
    })
  )
  renderAdminAt("/catalog-workflow?run=" + runID)
  fireEvent.click(await screen.findByRole("button", { name: "Restart" }))
  await screen.findByText("Preview unavailable")
  fail = false
  fireEvent.click(screen.getByRole("button", { name: "Retry preview" }))
  expect(
    await screen.findByRole("button", { name: "Start new attempt" })
  ).toBeTruthy()
  expect(posts).toEqual([])
})

it.each(["during", "after"])(
  "keeps worker-check results with their attempt when selection changes %s the check",
  async (timing) => {
    vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-01-01T00:01:00Z"))
    current = liveProgress()
    const old = current.selected!
    const other = {
      ...old,
      attemptNumber: 2,
      attempt: {
        ...old.attempt!,
        id: "00000000-0000-4000-8000-000000000002",
        number: 2,
      },
    }
    let resolve!: (response: Response) => void
    const delayed = new Promise<Response>((done) => {
      resolve = done
    })
    const baseFetch = fetch
    vi.stubGlobal(
      "fetch",
      vi.fn((input: string, options?: RequestInit) => {
        if (String(input).endsWith("/worker-status")) return delayed
        return baseFetch(input, options)
      })
    )
    const router = renderAdminAt(
      "/catalog-workflow?run=" + runID + "&attempt=1"
    )
    fireEvent.click(
      await screen.findByRole("button", { name: "Check worker status" })
    )
    const message =
      "A catalog worker still owns execution. Slow work does not mean it stopped."
    if (timing === "after") {
      await act(async () =>
        resolve(Response.json({ data: { status: "running" } }))
      )
      expect(await screen.findByText(message)).toBeTruthy()
    }
    current = { active: other, selected: other }
    await act(async () => {
      await router.navigate({
        to: "/catalog-workflow",
        search: { run: runID, attempt: 2 },
      })
    })
    await screen.findByRole("heading", { name: "Attempt 2" })
    if (timing === "during")
      await act(async () =>
        resolve(Response.json({ data: { status: "running" } }))
      )
    expect(screen.queryByText(message)).toBeNull()
    expect(
      screen
        .getByRole("button", { name: "Check worker status" })
        .hasAttribute("disabled")
    ).toBe(false)
  }
)

it.each(["http", "network"])(
  "shows worker-check %s failures as a toast",
  async (kind) => {
    vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-01-01T00:01:00Z"))
    current = liveProgress()
    const baseFetch = fetch
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string, options?: RequestInit) => {
        if (String(input).endsWith("/worker-status")) {
          if (kind === "network") throw new Error("private-worker-error")
          return Response.json(
            { detail: "Could not check worker status." },
            { status: 503 }
          )
        }
        return baseFetch(input, options)
      })
    )
    renderAdminAt("/catalog-workflow")
    fireEvent.click(
      await screen.findByRole("button", { name: "Check worker status" })
    )
    expect(
      await within(
        screen.getByRole("region", { name: /Notifications/ })
      ).findByText(/Could not check worker status/)
    ).toBeTruthy()
    expect(screen.queryByText("private-worker-error")).toBeNull()
  }
)

it("keeps slow work running when independent heartbeats are fresh", async () => {
  vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-01-01T00:01:00Z"))
  current = liveProgress()
  current.selected!.attempt!.heartbeatAt = "2026-01-01T00:00:59Z"
  renderAdminAt("/catalog-workflow")
  expect(
    await screen.findByText("Status: running", {}, { timeout: 10000 })
  ).toBeTruthy()
  expect(
    screen.queryByRole("button", { name: "Check worker status" })
  ).toBeNull()
  expect(screen.getByText("Elapsed: 60 seconds")).toBeTruthy()
})

it("shows saved live counts after reload and only known percentages", async () => {
  current = liveProgress()
  renderAdminAt("/catalog-workflow")
  expect(
    await screen.findByText(
      "Processed: 3 of 12 source records (25%)",
      {},
      { timeout: 10000 }
    )
  ).toBeTruthy()
  expect(screen.getByText("Last progress update:")).toBeTruthy()
  expect(screen.queryByText(/ETA/)).toBeNull()
  cleanup()
  current.selected!.attempt!.steps[0].total = undefined
  renderAdminAt("/catalog-workflow")
  expect(
    await screen.findByText("Processed: 3 source records · Total unknown")
  ).toBeTruthy()
  expect(screen.queryByText(/25%/)).toBeNull()
})

it("polls every five seconds, pauses hidden tabs, refreshes on return and stops finished reports", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] })
  vi.setSystemTime(new Date("2026-01-01T00:00:10Z"))
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
  current = liveProgress()
  renderAdminAt("/catalog-workflow")
  await screen.findByText("Attempt 1")
  const reads = () =>
    vi
      .mocked(fetch)
      .mock.calls.filter(
        ([input, options]) =>
          String(input).includes("/admin/catalog-runs") &&
          options?.method !== "POST"
      ).length
  const initial = reads()
  await act(() => vi.advanceTimersByTimeAsync(4999))
  expect(reads()).toBe(initial)
  await act(() => vi.advanceTimersByTimeAsync(1))
  expect(reads()).toBe(initial + 1)
  await act(() => new Promise((resolve) => setTimeout(resolve, 20)))
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden")
  fireEvent(document, new Event("visibilitychange"))
  await act(() => vi.advanceTimersByTimeAsync(15000))
  expect(reads()).toBe(initial + 1)
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
  fireEvent(document, new Event("visibilitychange"))
  await act(() => new Promise((resolve) => setTimeout(resolve, 20)))
  await waitFor(() => expect(reads()).toBe(initial + 2))
  current.active = null
  current.selected!.state = "success"
  current.selected!.attempt!.status = "completed"
  current.selected!.attempt!.finishedAt = "2026-01-01T00:00:30Z"
  await act(() => vi.advanceTimersByTimeAsync(5000))
  await screen.findByText("Status: completed")
  const finishedReads = reads()
  await act(() => vi.advanceTimersByTimeAsync(15000))
  expect(reads()).toBe(finishedReads)
})

it.each([undefined, 1])(
  "watches a pending retry only without an explicit saved attempt: %s",
  async (attemptNumber) => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] })
    vi.setSystemTime(new Date("2026-01-01T00:01:00Z"))
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
    current = liveProgress()
    current.selected!.state = "pending"
    current.selected!.attempt!.status = "failed"
    current.selected!.attempt!.finishedAt = "2026-01-01T00:00:30Z"
    const router = renderAdminAt(
      "/catalog-workflow?run=" +
        runID +
        (attemptNumber ? "&attempt=" + attemptNumber : "")
    )
    await screen.findByText("Status: failed")
    const reads = () =>
      vi
        .mocked(fetch)
        .mock.calls.filter(
          ([input, options]) =>
            String(input).includes("/admin/catalog-runs") &&
            options?.method !== "POST"
        ).length
    const initial = reads()
    await act(() => vi.advanceTimersByTimeAsync(5000))
    expect(reads()).toBe(initial + (attemptNumber ? 0 : 1))
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)))
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden")
    fireEvent(document, new Event("visibilitychange"))
    await act(() => vi.advanceTimersByTimeAsync(10000))
    const hidden = reads()
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
    fireEvent(document, new Event("visibilitychange"))
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)))
    expect(reads()).toBe(hidden + (attemptNumber ? 0 : 1))
    if (!attemptNumber) {
      current = liveProgress()
      current.selected!.attempt!.number = 2
      current.selected!.attemptNumber = 2
      await act(() => vi.advanceTimersByTimeAsync(5000))
      await screen.findByRole("heading", { name: "Attempt 2" })
    }
    expect(router.state.location.search.attempt).toBe(attemptNumber)
    expect(posts).toEqual([])
  }
)

it.each(["during", "after"])(
  "hides a running worker-check result when the same attempt finishes %s the check",
  async (timing) => {
    vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-01-01T00:01:00Z"))
    current = liveProgress()
    let resolve!: (response: Response) => void
    const delayed = new Promise<Response>((done) => {
      resolve = done
    })
    const baseFetch = fetch
    vi.stubGlobal(
      "fetch",
      vi.fn((input: string, options?: RequestInit) =>
        String(input).endsWith("/worker-status")
          ? delayed
          : baseFetch(input, options)
      )
    )
    const router = renderAdminAt("/catalog-workflow?run=" + runID)
    fireEvent.click(
      await screen.findByRole("button", { name: "Check worker status" })
    )
    const message =
      "A catalog worker still owns execution. Slow work does not mean it stopped."
    if (timing === "after") {
      await act(async () =>
        resolve(Response.json({ data: { status: "running" } }))
      )
      expect(await screen.findByText(message)).toBeTruthy()
    }
    current.active = null
    current.selected!.state = "success"
    current.selected!.attempt!.status = "completed"
    current.selected!.attempt!.finishedAt = "2026-01-01T00:01:00Z"
    await act(() => router.options.context!.queryClient.invalidateQueries())
    await screen.findByText("Status: completed")
    if (timing === "during") {
      await act(async () =>
        resolve(Response.json({ data: { status: "running" } }))
      )
    }
    expect(screen.queryByText(message)).toBeNull()
  }
)

it("keeps unknown worker ownership unconfirmed without changing the saved attempt", async () => {
  vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-01-01T00:01:00Z"))
  current = liveProgress()
  const baseFetch = fetch
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, options?: RequestInit) =>
      String(input).endsWith("/worker-status")
        ? Response.json({ data: { status: "unknown" } })
        : baseFetch(input, options)
    )
  )
  renderAdminAt("/catalog-workflow")
  fireEvent.click(
    await screen.findByRole("button", { name: "Check worker status" })
  )
  expect(
    await screen.findByText(
      "Worker status is not confirmed. Read the saved report before any Restart."
    )
  ).toBeTruthy()
  expect(screen.getByText("Status: running")).toBeTruthy()
  expect(screen.queryByText(/A catalog worker still owns execution/)).toBeNull()
  expect(screen.queryByText(/Worker stopped/)).toBeNull()
  expect(posts).toEqual([])
})

it("does not infer interruption from stale progress or a stale heartbeat", async () => {
  vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-01-01T00:01:00Z"))
  current = liveProgress()
  renderAdminAt("/catalog-workflow")
  const check = await screen.findByRole(
    "button",
    {
      name: "Check worker status",
    },
    { timeout: 10000 }
  )
  expect(screen.getByText("Status: running")).toBeTruthy()
  const baseFetch = fetch
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, options?: RequestInit) => {
      if (String(input).endsWith("/worker-status")) {
        current.selected!.attempt!.status = "interrupted"
        current.selected!.attempt!.finishedAt = "2026-01-01T00:01:00Z"
        return Response.json({ data: { status: "interrupted" } })
      }
      return baseFetch(input, options)
    })
  )
  fireEvent.click(check)
  expect(await screen.findByText("Status: interrupted")).toBeTruthy()
  expect(posts).toEqual([])
  expect(
    screen.getByText(
      "Worker stopped. Restart still checks saved checkpoints and provider jobs."
    )
  ).toBeTruthy()
})
it.each([
  { outcome: "submitted", submitted: 1, rejected: 0, unknown: 0 },
  { outcome: "reused", submitted: 0, rejected: 0, unknown: 0 },
  { outcome: "rejected", submitted: 0, rejected: 1, unknown: 0 },
  { outcome: "unknown", submitted: 0, rejected: 0, unknown: 1 },
])(
  "reopens saved embedding submission counts and guidance: $outcome",
  async ({ submitted, rejected, unknown }) => {
    current = {
      active: null,
      selected: {
        ...run,
        state: "success",
        attemptNumber: 2,
        attempt: {
          id: runID,
          number: 1,
          version: 1,
          summary: unknownCatalogSummary,
          complete: true,
          status: "completed",
          startedAt: run.createdAt,
          updatedAt: run.updatedAt,
          finishedAt: run.updatedAt,
          steps: [
            {
              name: "submit-embeddings",
              operation: "submit-embeddings",
              status: rejected || unknown ? "partially-failed" : "completed",
              startedAt: run.createdAt,
              finishedAt: run.updatedAt,
              error: "",
              affectedCount: null,
              unit: "jobs",
              outcomes: null,
              evidence: [
                {
                  name: "submit-embedding-inputs",
                  origin: "submit-embeddings",
                  recordedAt: run.updatedAt,
                  counts: [
                    {
                      name: "Cards checked",
                      unit: "Cards",
                      kind: "snapshot",
                      value: 7,
                    },
                    {
                      name: "Cards already embedded",
                      unit: "Cards",
                      kind: "snapshot",
                      value: 1,
                    },
                    {
                      name: "Cards without usable images",
                      unit: "Cards",
                      kind: "snapshot",
                      value: 2,
                    },
                    {
                      name: "Eligible Cards",
                      unit: "Cards",
                      kind: "snapshot",
                      value: 1,
                    },
                    {
                      name: "Prepared input images",
                      unit: "images",
                      kind: "attempt-change",
                      value: 1,
                    },
                    {
                      name: "Confirmed new provider jobs",
                      unit: "jobs",
                      kind: "attempt-change",
                      value: submitted,
                    },
                    {
                      name: "Reused provider jobs",
                      unit: "jobs",
                      kind: "snapshot",
                      value: 2,
                    },
                    {
                      name: "Failed provider submissions",
                      unit: "jobs",
                      kind: "attempt-change",
                      value: rejected,
                    },
                    {
                      name: "Unknown provider acceptance",
                      unit: "jobs",
                      kind: "attempt-change",
                      value: unknown,
                    },
                  ],
                },
              ],
            },
          ],
        },
      },
    }
    for (let load = 0; load < 2; load++) {
      renderAdminAt("/catalog-workflow?run=" + runID + "&attempt=1")
      const heading = await screen.findByRole("heading", {
        name: "submit embedding inputs",
      })
      const report = heading.closest("section")!
      const counts = within(report)
      for (const [name, value] of [
        ["Cards checked (snapshot):", "7 Cards"],
        ["Cards without usable images (snapshot):", "2 Cards"],
        ["Eligible Cards (snapshot):", "1 Cards"],
        ["Prepared input images (attempt change):", "1 images"],
        ["Confirmed new provider jobs (attempt change):", submitted + " jobs"],
        ["Reused provider jobs (snapshot):", "2 jobs"],
        ["Failed provider submissions (attempt change):", rejected + " jobs"],
        ["Unknown provider acceptance (attempt change):", unknown + " jobs"],
      ]) {
        const term = counts.getByText(name)
        expect(term.nextElementSibling?.textContent).toBe(value)
      }
      expect(
        counts.getByText(/Eligible Cards still need image preparation/)
      ).toBeTruthy()
      expect(counts.getByText(/unknown.*duplicate charge/i)).toBeTruthy()
      expect(screen.queryByRole("button", { name: "Restart" })).toBeNull()
      cleanup()
    }
  }
)

it("separates image coverage and asset outcomes from hidden execution details", async () => {
  current = {
    active: null,
    selected: {
      ...run,
      state: "failed",
      attemptNumber: 1,
      attempt: {
        id: "media-attempt",
        number: 1,
        version: 1,
        summary: unknownCatalogSummary,
        complete: true,
        status: "partially-failed",
        startedAt: run.createdAt,
        finishedAt: run.updatedAt,
        updatedAt: run.updatedAt,
        steps: [
          {
            name: "host-images",
            operation: "host-images",
            status: "partially-failed",
            startedAt: run.createdAt,
            finishedAt: run.updatedAt,
            error: "",
            affectedCount: null,
            unit: "operations",
            outcomes: null,
            evidence: [
              {
                name: "Card image coverage",
                origin: "ingest-asia",
                recordedAt: run.updatedAt,
                counts: [
                  {
                    name: "Cards with a hosted image",
                    unit: "Cards",
                    kind: "snapshot",
                    value: 1,
                  },
                  {
                    name: "Missing Source images",
                    unit: "Source images",
                    kind: "snapshot",
                    value: 1,
                  },
                  {
                    name: "Cards using fallback",
                    unit: "Cards",
                    kind: "snapshot",
                    value: 1,
                  },
                  {
                    name: "Invalid Source images",
                    unit: "Source images",
                    kind: "snapshot",
                    value: null,
                  },
                ],
              },
              {
                name: "Card image transfers",
                origin: "ingest-asia",
                recordedAt: run.updatedAt,
                counts: [
                  {
                    name: "Newly hosted images",
                    unit: "images",
                    kind: "attempt-change",
                    value: 1,
                  },
                  {
                    name: "Upload failures",
                    unit: "images",
                    kind: "attempt-change",
                    value: 2,
                  },
                ],
              },
            ],
          },
          {
            name: "host-assets",
            operation: "host-assets",
            status: "completed-with-warnings",
            startedAt: run.createdAt,
            finishedAt: run.updatedAt,
            error: "",
            affectedCount: null,
            unit: "operations",
            outcomes: null,
            evidence: [
              {
                name: "Expansion Set logos",
                origin: "host-images",
                recordedAt: run.updatedAt,
                counts: [
                  {
                    name: "Missing",
                    unit: "assets",
                    kind: "snapshot",
                    value: 3,
                  },
                  {
                    name: "Failed",
                    unit: "assets",
                    kind: "attempt-change",
                    value: 0,
                  },
                ],
              },
            ],
          },
        ],
      },
    },
  }
  for (let load = 0; load < 2; load++) {
    renderAdminAt("/catalog-workflow?run=" + runID)
    await screen.findByRole("heading", { name: "Card image coverage" })
    expect(
      screen.getByText(/Source images count records, not distinct Cards/)
    ).toBeTruthy()
    expect(
      screen.getByText("Cards with a hosted image (snapshot):")
    ).toBeTruthy()
    expect(screen.getByText("Cards using fallback (snapshot):")).toBeTruthy()
    expect(screen.getByText("Unknown Source images")).toBeTruthy()
    expect(
      screen.getByText("Newly hosted images (attempt change):")
    ).toBeTruthy()
    fireEvent.click(
      screen.getByText("Host catalog assets · completed with warnings")
    )
    expect(
      screen.getByRole("heading", { name: "Expansion Set logos" })
    ).toBeTruthy()
    const origin = screen.getAllByText(
      "Executed during: Repair and discover Cards"
    )[0]
    expect(origin.closest("details")?.open).toBe(false)
    fireEvent.click(origin.closest("details")!.querySelector("summary")!)
    expect(origin.closest("details")?.open).toBe(true)
    cleanup()
  }
})

it("keeps checkpoints and Restart visible when report reads fail", async () => {
  current = {
    active: null,
    selected: { ...run, state: "failed", attemptNumber: 1 },
    reportError:
      "Could not read saved reports. The current checkpoint is available.",
  }
  renderAdminAt("/catalog-workflow")
  expect(await screen.findByText(current.reportError!)).toBeTruthy()
  expect(screen.getByRole("button", { name: "Restart" })).toBeTruthy()
  expect(
    screen.getByRole("button", { name: "Start" }).hasAttribute("disabled")
  ).toBe(false)
  expect(screen.getByRole("button", { name: "Retry report" })).toBeTruthy()
  fireEvent.click(screen.getByText("Technical details"))
  expect(screen.getByText("Checkpoint: host-images")).toBeTruthy()
  expect(screen.queryByText("Could not load the workflow.")).toBeNull()
})

it("selects an earlier run-scoped attempt and reopens it after reload", async () => {
  const earlier = {
    id: "00000000-0000-4000-8000-000000000003",
    number: 1,
    version: 1,
    summary: unknownCatalogSummary,
    complete: true,
    status: "failed",
    startedAt: run.createdAt,
    updatedAt: run.updatedAt,
    finishedAt: run.updatedAt,
    steps: [],
  }
  const latest = { ...earlier, id: runID, number: 2, status: "completed" }
  current = {
    active: null,
    selected: { ...run, state: "success", attemptNumber: 2, attempt: latest },
    attempts: [
      {
        number: 2,
        status: "completed",
        startedAt: run.createdAt,
        complete: true,
      },
      { number: 1, status: "failed", startedAt: run.createdAt, complete: true },
    ],
  }
  const fetch = globalThis.fetch
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, options?: RequestInit) => {
      const url = new URL(input, "http://localhost")
      if (url.pathname === "/admin/catalog-runs" && options?.method !== "POST")
        return Promise.resolve(
          Response.json({
            data: {
              ...current,
              selected: {
                ...current.selected,
                attempt:
                  url.searchParams.get("attempt") === "1" ? earlier : latest,
              },
            },
          })
        )
      return fetch(input, options)
    })
  )
  const router = renderAdminAt("/catalog-workflow?run=" + runID)
  await screen.findByRole("heading", { name: "Attempt 2" })
  fireEvent.change(screen.getByRole("combobox", { name: "Saved attempt" }), {
    target: { value: "1" },
  })
  fireEvent.click(screen.getByRole("button", { name: "View attempt" }))
  expect(await screen.findByRole("heading", { name: "Attempt 1" })).toBeTruthy()
  expect(router.state.location.search).toEqual({ run: runID, attempt: 1 })
  cleanup()
  renderAdminAt("/catalog-workflow?run=" + runID + "&attempt=1")
  expect(await screen.findByRole("heading", { name: "Attempt 1" })).toBeTruthy()
  expect(
    screen.getByRole<HTMLSelectElement>("combobox", { name: "Saved attempt" })
      .value
  ).toBe("1")
})

for (const available of [true, false])
  it(`shows saved step source counts only when available: ${available}`, async () => {
    current = {
      active: null,
      selected: {
        ...run,
        state: "failed",
        attemptNumber: 1,
        outcomes: { ...run.outcomes, skipped: 999 },
        attempt: {
          id: runID,
          number: 1,
          version: 1,
          summary: unknownCatalogSummary,
          complete: true,
          status: "completed",
          startedAt: run.createdAt,
          updatedAt: run.updatedAt,
          finishedAt: run.updatedAt,
          steps: [
            {
              name: "ingest-asia",
              operation: "ingest-asia",
              status: "completed",
              startedAt: run.createdAt,
              finishedAt: run.updatedAt,
              error: "",
              affectedCount: null,
              unit: "operations",
              outcomes: {
                ...run.outcomes,
                version: 1,
                sourceCountsAvailable: available,
                sources: [
                  {
                    source: "pokemon-asia",
                    status: "partially-failed",
                    version: 1,
                    expansionSets: 1,
                    discoveredRecords: 3,
                    listingSize: 3,
                    processed: 1,
                    failed: 1,
                    unchanged: 0,
                    pendingReview: 0,
                    newCards: 0,
                    metadataChanges: 1,
                    metadataTakeovers: 1,
                    blockedCreations: 1,
                    blockedReason:
                      "Incomplete Source discovery blocks new Cards. Completed repairs and matches were kept.",
                    failures: [
                      {
                        operation: "discover-source",
                        reason:
                          "Source discovery failed; completed observations were kept.",
                      },
                    ],
                  },
                  {
                    source: "tcgcollector",
                    status: "partially-failed",
                    failures: [],
                    version: 1,
                    expansionSets: 1,
                    discoveredRecords: 0,
                    listingSize: null,
                    processed: 2,
                    failed: 0,
                    unchanged: 1,
                    pendingReview: 1,
                    newCards: 0,
                    metadataChanges: 0,
                    metadataTakeovers: 0,
                    blockedCreations: null,
                  },
                ],
                missingSourceImages: 2,
                invalidSourceImages: 3,
                hostingOnly: 4,
                skipped: 5,
              },
            },
          ],
        },
      },
    }
    renderAdminAt("/catalog-workflow")
    await screen.findByRole("heading", { name: "Attempt 1" })
    fireEvent.click(screen.getByText("Repair and discover Cards · completed"))
    expect(
      screen.getByText(
        "Source records with missing images: " +
          (available ? 2 : "Unavailable for this attempt")
      )
    ).toBeTruthy()
    expect(
      screen.getByText(
        "Source records with invalid images: " +
          (available ? 3 : "Unavailable for this attempt")
      )
    ).toBeTruthy()
    expect(
      screen.getByText(
        "Hosting only: " + (available ? 4 : "Unavailable for this attempt")
      )
    ).toBeTruthy()
    expect(screen.getByText("Skipped source records: 5")).toBeTruthy()
    expect(
      screen.getByRole("heading", { name: "Source: Pokémon Asia" })
    ).toBeTruthy()
    expect(
      screen.getByRole("heading", { name: "Source: TCG Collector" })
    ).toBeTruthy()
    expect(
      screen.getByText(
        "discover source: Source discovery failed; completed observations were kept."
      )
    ).toBeTruthy()
    expect(screen.queryByText("Skipped source records: 999")).toBeNull()
    const asia = screen
      .getByRole("heading", { name: "Source: Pokémon Asia" })
      .closest("section")!
    const collector = screen
      .getByRole("heading", { name: "Source: TCG Collector" })
      .closest("section")!
    expect(
      within(asia).getByText("Discovered Card Source Records: 3")
    ).toBeTruthy()
    expect(within(asia).getByText("Processed source records: 1")).toBeTruthy()
    expect(within(asia).getByText("Failed source records: 1")).toBeTruthy()
    expect(within(asia).getByText("Metadata takeovers: 1")).toBeTruthy()
    expect(within(asia).getByText("Blocked Card creations: 1")).toBeTruthy()
    expect(within(collector).getByText("Listing size: Unknown")).toBeTruthy()
    expect(
      within(collector).getByText("Blocked Card creations: Unknown")
    ).toBeTruthy()
    expect(
      within(collector).getByText("Unchanged source records: 1")
    ).toBeTruthy()
    expect(within(collector).getByText("Pending reviews: 1")).toBeTruthy()
    expect(
      within(collector).getByText("Processed source records: 2")
    ).toBeTruthy()
  })

it("labels a pending first run as waiting, not legacy", async () => {
  const pending = { ...run, state: "pending" }
  current = { active: pending, selected: pending }
  renderAdminAt("/catalog-workflow")
  expect(
    await screen.findByText("Waiting for worker. No attempt has started.")
  ).toBeTruthy()
  expect(screen.queryByText(/Legacy run:/)).toBeNull()
  expect(
    screen.queryByRole("heading", { name: "Legacy ingestion totals" })
  ).toBeNull()
})

it("updates elapsed time while the saved report has not changed", async () => {
  const clock = vi
    .spyOn(Date, "now")
    .mockReturnValue(Date.parse("2026-01-01T00:00:01Z"))
  const live = {
    ...run,
    attemptNumber: 1,
    attempt: {
      id: runID,
      number: 1,
      version: 1,
      summary: unknownCatalogSummary,
      complete: false,
      status: "running",
      startedAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:00Z",
      finishedAt: null,
      steps: [
        {
          name: "host-images",
          operation: "host-images",
          status: "running" as const,
          startedAt: "2026-01-01T00:00:00Z",
          finishedAt: null,
          error: "",
          affectedCount: null,
          unit: "operations",
          outcomes: null,
        },
      ],
    },
  }
  current = { active: live, selected: live }
  renderAdminAt("/catalog-workflow")
  expect(await screen.findByText("Elapsed: 1 seconds")).toBeTruthy()
  clock.mockReturnValue(Date.parse("2026-01-01T00:00:05Z"))
  await waitFor(
    () => expect(screen.getByText("Elapsed: 5 seconds")).toBeTruthy(),
    { timeout: 1800 }
  )
  expect(screen.getByText("Step elapsed: 5 seconds")).toBeTruthy()
})

it("expands saved failure groups and copies only the displayed safe details", async () => {
  const user = userEvent.setup()
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  })
  const failure = {
    source: "pokemon-asia",
    operation: "compare-source-image",
    reason: "Operation failed.",
    severity: "retryable-error" as const,
    recordedAt: "2026-01-01T00:01:00Z",
    affectedCount: 2,
    unit: "Card Source Records",
    identifiers: ["123", "124"],
    impact: "Completed writes were kept.",
    action: "Check the service before manual Restart.",
  }
  current = {
    active: null,
    selected: {
      ...run,
      state: "failed",
      attemptNumber: 1,
      attempt: {
        id: runID,
        number: 1,
        version: 1,
        summary: unknownCatalogSummary,
        complete: true,
        status: "failed",
        startedAt: run.createdAt,
        updatedAt: run.updatedAt,
        finishedAt: run.updatedAt,
        steps: [
          {
            name: "host-images",
            operation: "host-images",
            status: "failed",
            startedAt: run.createdAt,
            finishedAt: run.updatedAt,
            error: "",
            affectedCount: null,
            unit: "operations",
            outcomes: null,
            failures: [
              failure,
              {
                ...failure,
                source: "tcgcollector",
                operation: "discover-source",
                reason: "The operation timed out.",
                affectedCount: null,
                identifiers: [],
                severity: "intervention",
              },
            ],
          },
        ],
      },
    },
  }
  renderAdminAt("/catalog-workflow?run=" + runID)
  const summary = await screen.findByText(
    "Pokémon Asia · compare source image · Retryable error"
  )
  expect(summary.closest("details")?.open).toBe(false)
  fireEvent.click(summary)
  expect(summary.closest("details")?.open).toBe(true)
  expect(screen.getByText("Affected Card Source Records: 2")).toBeTruthy()
  expect(screen.getByText("Affected Card Source Records: Unknown")).toBeTruthy()
  expect(screen.getByText("Identifiers: 123, 124")).toBeTruthy()
  const copy = screen.getAllByRole("button", { name: "Copy safe details" })[0]!
  for (let tabs = 0; tabs < 40 && document.activeElement !== copy; tabs++)
    await user.tab()
  expect(document.activeElement).toBe(copy)
  fireEvent.click(copy)
  await waitFor(() => expect(writeText).toHaveBeenCalledOnce())
  expect(writeText.mock.calls[0]?.[0]).toBe(
    [
      "Source: Pokémon Asia",
      "Operation: compare source image",
      "Severity: Retryable error",
      "Reason: Operation failed.",
      "Observed: 2026-01-01T00:01:00Z",
      "Affected Card Source Records: 2",
      "Identifiers: 123, 124",
      "Impact: Completed writes were kept.",
      "Next action: Check the service before manual Restart.",
    ].join("\n")
  )
  expect(await screen.findByText("Safe details copied.")).toBeTruthy()
  writeText.mockRejectedValueOnce(new Error("private clipboard exception"))
  await user.keyboard("{Enter}")
  expect(
    await within(
      screen.getByRole("region", { name: /Notifications/ })
    ).findByText("Could not copy. Select the details and copy them manually.")
  ).toBeTruthy()
  expect(screen.queryByText("private clipboard exception")).toBeNull()
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: undefined,
  })
  await user.keyboard("{Enter}")
  expect(
    await within(
      screen.getByRole("region", { name: /Notifications/ })
    ).findAllByText(
      "Could not copy. Select the details and copy them manually."
    )
  ).toHaveLength(1)
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  })
  await user.keyboard("{Enter}")
  expect(await screen.findByText("Safe details copied.")).toBeTruthy()
  await waitFor(() => expect(screen.queryByText(/Could not copy/)).toBeNull())
})

it("reopens a saved attempt after reload with failed steps expanded and technical details closed", async () => {
  current = {
    active: null,
    selected: {
      ...run,
      state: "failed",
      attemptNumber: 2,
      attempt: {
        id: "00000000-0000-4000-8000-000000000002",
        number: 2,
        version: 1,
        summary: unknownCatalogSummary,
        complete: true,
        status: "partially-failed",
        startedAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:01:00Z",
        finishedAt: "2026-01-01T00:01:00Z",
        steps: [
          {
            name: "ingest-asia",
            operation: "ingest-asia",
            status: "completed",
            startedAt: "2026-01-01T00:00:00Z",
            finishedAt: "2026-01-01T00:00:20Z",
            error: "",
            affectedCount: null,
            unit: "operations",
            outcomes: null,
          },
          {
            name: "host-images",
            operation: "host-images",
            status: "failed",
            startedAt: "2026-01-01T00:00:20Z",
            finishedAt: "2026-01-01T00:01:00Z",
            error: "Upload failed; completed writes were kept.",
            evidence: [
              {
                name: "repair-card-images",
                origin: "ingest-asia",
                recordedAt: "2026-01-01T00:00:20Z",
                counts: [
                  {
                    name: "Image repairs",
                    unit: "Cards",
                    kind: "attempt-change",
                    value: 3,
                  },
                ],
              },
            ],
            affectedCount: null,
            unit: "operations",
            outcomes: null,
          },
          ...["host-assets", "submit-embeddings", "collect-embeddings"].map(
            (name) => ({
              name,
              operation: name,
              status: "not-started" as const,
              startedAt: null,
              finishedAt: null,
              error: "",
              affectedCount: null,
              unit: "operations",
              outcomes: null,
            })
          ),
        ],
      },
    },
  }
  for (let load = 0; load < 2; load++) {
    renderAdminAt("/catalog-workflow?run=" + runID)
    expect(
      await screen.findByRole("heading", { name: "Attempt 2" })
    ).toBeTruthy()
    const failed = screen
      .getByText("Check and host Card images · failed")
      .closest("details")
    expect(failed?.open).toBe(true)
    expect(
      screen
        .getByText("Repair and discover Cards · completed")
        .closest("details")?.open
    ).toBe(false)
    expect(screen.getByText("Technical details").closest("details")?.open).toBe(
      false
    )
    expect(screen.getByText("Affected operations: Unknown")).toBeTruthy()
    expect(screen.getByText("Image repairs (attempt change):")).toBeTruthy()
    expect(screen.getByText("3 Cards")).toBeTruthy()
    expect(
      screen.getByText("Executed during: Repair and discover Cards")
    ).toBeTruthy()
    expect(screen.getByText("Elapsed: 60 seconds")).toBeTruthy()
    if (load === 0) {
      fireEvent.click(screen.getByText("Repair and discover Cards · completed"))
      fireEvent.click(screen.getByText("Technical details"))
      expect(
        screen.getByText("Technical details").closest("details")?.open
      ).toBe(true)
    }
    cleanup()
  }
})

it("shows unavailable source counts without hiding an available hosted Card count", async () => {
  current = {
    active: null,
    selected: {
      ...run,
      state: "failed",
      outcomes: {
        ...run.outcomes,
        version: 1,
        sourceCountsAvailable: false,
        cardsWithoutHostedImage: 3,
      },
    },
  }
  renderAdminAt(`/catalog-workflow?run=${runID}`)
  expect(
    await screen.findByText("Cards without a usable hosted image: 3")
  ).toBeTruthy()
  expect(
    screen.getByText(
      "Source records with missing images: Unavailable for this attempt"
    )
  ).toBeTruthy()
  expect(
    screen.getByText(
      "Source records with invalid images: Unavailable for this attempt"
    )
  ).toBeTruthy()
  expect(
    screen.getByText("Hosting only: Unavailable for this attempt")
  ).toBeTruthy()
  expect(screen.queryByText(/Legacy image-gap count/)).toBeNull()
})

it("shows new source counts when the hosted Card count is unavailable", async () => {
  current = {
    active: null,
    selected: {
      ...run,
      state: "failed",
      outcomes: {
        ...run.outcomes,
        version: 1,
        sourceCountsAvailable: true,
        missingSourceImages: 2,
        invalidSourceImages: 1,
      },
    },
  }
  renderAdminAt(`/catalog-workflow?run=${runID}`)
  expect(
    await screen.findByText(
      "Cards without a usable hosted image: Unavailable for this attempt"
    )
  ).toBeTruthy()
  expect(screen.getByText("Source records with missing images: 2")).toBeTruthy()
  expect(screen.getByText("Source records with invalid images: 1")).toBeTruthy()
  expect(screen.queryByText(/Legacy image-gap count/)).toBeNull()
})

it("keeps old saved image counts distinct from the new Card count", async () => {
  current = {
    active: null,
    selected: {
      ...run,
      state: "success",
      outcomes: { ...run.outcomes, missingImages: 7 },
    },
  }
  renderAdminAt(`/catalog-workflow?run=${runID}`)
  expect(await screen.findByText(/Legacy image-gap count: 7/)).toBeTruthy()
  expect(screen.queryByText(/Cards without a usable hosted image:/)).toBeNull()
})

it("opens the global identity queue, filters evidence, saves and reopens a decision", async () => {
  const records = [
    {
      id: "asia-one",
      expansionSetId: "set-one",
      source: "pokemon-asia",
      upstreamId: "1",
      number: "001",
      name: "First Card",
      work: "review",
      reason: "number-reused-by-source",
      reviewVersion: "one",
      decision: "",
      candidates: [],
    },
    {
      id: "asia-two",
      expansionSetId: "set-two",
      source: "pokemon-asia",
      upstreamId: "2",
      number: "DAR",
      name: "Held energy",
      work: "review",
      reason: "likely-image-match",
      reviewVersion: "two",
      decision: "",
      imageUrl: "https://asia.pokemon-card.com/energy.png",
      referenceUrl: "https://asia.pokemon-card.com/id/card-search/detail/2/",
      candidates: [
        {
          cardId: "existing",
          source: "tcgcollector",
          upstreamId: "22",
          number: "100",
          name: "Candidate energy",
          imageUrl: "https://static.tcgcollector.com/energy.png",
          referenceUrl: "https://www.tcgcollector.com/cards/22/energy",
          reason: "similar-image",
        },
      ],
    },
    {
      id: "retry",
      expansionSetId: "set-two",
      source: "pokemon-asia",
      upstreamId: "3",
      number: "003",
      name: "Retry only",
      work: "unfinished",
      reason: "comparison-image-unavailable",
      reviewVersion: "retry",
      decision: "",
      candidates: [],
    },
    {
      id: "metadata",
      expansionSetId: "set-one",
      source: "pokemon-asia",
      upstreamId: "4",
      number: "004",
      name: "Metadata only",
      work: "unfinished",
      reason: "metadata-unavailable",
      reviewVersion: "metadata",
      decision: "",
      candidates: [],
    },
  ]
  const originalFetch = globalThis.fetch
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, "http://localhost")
      if (url.pathname === "/catalog/series")
        return Response.json({
          data: {
            series: [
              {
                id: "series",
                expansionSets: [
                  { id: "set-one", code: "ONE", name: "First Set" },
                ],
              },
            ],
            ungroupedExpansionSets: [
              { id: "set-two", code: "TWO", name: "Second Set" },
            ],
          },
        })
      if (url.pathname === "/admin/card-match-reviews") {
        const allPending = records.filter((record) => record.work === "review")
        const set = url.searchParams.get("expansionSetId")
        const scoped = records.filter(
          (record) => !set || record.expansionSetId === set
        )
        const reason = url.searchParams.get("reason")
        const pending = scoped.filter(
          (record) =>
            record.work === "review" && (!reason || record.reason === reason)
        )
        const saved = scoped.filter((record) => record.decision === "same")
        return Response.json({
          data: url.searchParams.get("view") === "saved" ? saved : pending,
          meta: {
            total:
              url.searchParams.get("view") === "saved"
                ? saved.length
                : pending.length,
            page: 1,
            limit: 20,
            pending: pending.length,
            pendingAll: allPending.length,
            expansionSets: ["set-one", "set-two"].map((expansionSetId) => ({
              expansionSetId,
              pending: allPending.filter(
                (record) => record.expansionSetId === expansionSetId
              ).length,
              saved: records.filter(
                (record) =>
                  record.expansionSetId === expansionSetId &&
                  record.decision === "same"
              ).length,
            })),
            saved: saved.length,
            reasons: [...new Set(allPending.map((record) => record.reason))],
          },
        })
      }
      if (init?.method === "POST") {
        const body = JSON.parse(String(init.body))
        expect(body).toEqual(
          body.decision === "reopen"
            ? {
                expansionSetId: "set-two",
                reviewVersion: "two",
                decision: "reopen",
              }
            : {
                expansionSetId: "set-two",
                reviewVersion: "two",
                decision: "same",
                cardId: "existing",
              }
        )
        const record = records[1]
        record.decision = body.decision === "reopen" ? "pending" : "same"
        record.work = body.decision === "reopen" ? "review" : "final"
        record.reason = body.decision === "reopen" ? "review-pending" : ""
        return Response.json({ data: record })
      }
      return originalFetch(input, init)
    })
  )
  renderAdminAt("/catalog-workflow")
  fireEvent.click(
    await screen.findByRole("link", { name: "Review Card Matches" })
  )
  await screen.findByText(
    "2 pending reviews remaining (2 across all sets in this queue)."
  )
  expect(screen.queryByText(/Retry only|Metadata only/)).toBeNull()
  fireEvent.change(screen.getByLabelText("Expansion Set"), {
    target: { value: "set-two" },
  })
  expect(screen.queryByText("Asia 001: First Card")).toBeNull()
  await screen.findAllByText("Expansion Set: Second Set (TWO)")
  fireEvent.change(screen.getByLabelText("Hold reason"), {
    target: { value: "number-reused-by-source" },
  })
  expect(screen.queryByText("Asia DAR: Held energy")).toBeNull()
  await screen.findByRole("option", { name: "likely-image-match" })
  fireEvent.change(screen.getByLabelText("Hold reason"), {
    target: { value: "likely-image-match" },
  })
  expect(
    await screen.findByRole("img", { name: "Asia DAR: Held energy" })
  ).toBeTruthy()
  expect(
    screen.getByRole("img", { name: "Collector 100: Candidate energy" })
  ).toBeTruthy()
  expect(
    screen
      .getByRole("link", { name: "Source page: Asia 2" })
      .getAttribute("href")
  ).toContain("/detail/2/")
  await waitFor(() =>
    expect(
      screen
        .getByRole("button", { name: "Confirm same Card" })
        .hasAttribute("disabled")
    ).toBe(false)
  )
  fireEvent.click(screen.getByRole("button", { name: "Confirm same Card" }))
  await screen.findByText(
    "0 pending reviews remaining (1 across all sets in this queue)."
  )
  await waitFor(() =>
    expect(
      screen.getByLabelText<HTMLSelectElement>("Expansion Set").value
    ).toBe("")
  )
  expect(screen.queryByRole("option", { name: "Second Set (TWO)" })).toBeNull()
  fireEvent.change(screen.getByLabelText("View"), {
    target: { value: "saved" },
  })
  await screen.findByRole("option", { name: "Second Set (TWO)" })
  fireEvent.change(screen.getByLabelText("Expansion Set"), {
    target: { value: "set-two" },
  })
  fireEvent.click(
    await screen.findByRole("button", { name: "Reopen decision" })
  )
  await screen.findByRole("option", { name: "Saved decisions (0)" })
  await waitFor(() =>
    expect(
      screen.getByLabelText<HTMLSelectElement>("Expansion Set").value
    ).toBe("")
  )
  expect(screen.queryByRole("option", { name: "Second Set (TWO)" })).toBeNull()
  fireEvent.change(screen.getByLabelText("View"), {
    target: { value: "pending" },
  })
  fireEvent.change(screen.getByLabelText("Hold reason"), {
    target: { value: "" },
  })
  expect(await screen.findByText("Asia DAR: Held energy")).toBeTruthy()
})

it("starts a run and opens its saved link", async () => {
  const router = renderAdminAt("/catalog-workflow")
  await screen.findByText(/No catalog run yet/)
  fireEvent.click(screen.getByRole("button", { name: "Start" }))
  await waitFor(() =>
    expect(router.state.location.search).toEqual({ run: runID })
  )
  expect(posts).toEqual(["/admin/catalog-runs"])
  expect((await screen.findByRole("status")).textContent).toContain(
    "Repair and discover Cards"
  )
  expect(
    screen.getByRole("button", { name: "Start" }).hasAttribute("disabled")
  ).toBe(true)
})

it.each(["failed", "active", "pending"])(
  "restarts the same %s run at its saved step",
  async (state) => {
    current = {
      active: state === "failed" ? null : { ...run, state },
      selected: {
        ...run,
        state,
        step: "collect-embeddings",
        error: "Saved safe failure",
      },
    }
    const router = renderAdminAt(`/catalog-workflow?run=${runID}`)
    expect((await screen.findByRole("status")).textContent).toContain(
      "Collect known embedding jobs"
    )
    expect(screen.getByRole("alert").textContent).toContain(
      "Saved safe failure"
    )
    fireEvent.click(screen.getByRole("button", { name: "Restart" }))
    await screen.findByRole("region", { name: "Restart preview" })
    expect(posts).toEqual([])
    fireEvent.click(
      await screen.findByRole("button", { name: "Start new attempt" })
    )
    await waitFor(() =>
      expect(posts).toEqual([`/admin/catalog-runs/${runID}/retry`])
    )
    await waitFor(() =>
      expect(router.state.location.search).toEqual({ run: runID })
    )
  }
)

it("shows saved outcomes without offering Restart for a finished run", async () => {
  current = {
    active: null,
    selected: {
      ...run,
      state: "success",
      outcomes: {
        missingImages: 0,
        cardsWithoutHostedImage: 0,
        missingSourceImages: 2,
        invalidSourceImages: 1,
        hostingOnly: 1,
        retryableErrors: 0,
        imageRepairs: 2,
        metadataTakeovers: 1,
        newCards: 3,
        skipped: 4,
        pendingReview: 1,
      },
    },
  }
  renderAdminAt(`/catalog-workflow?run=${runID}`)
  expect((await screen.findByRole("status")).textContent).toContain("success")
  expect(screen.queryByRole("button", { name: "Restart" })).toBeNull()
  const outcomes = screen.getByRole("region", { name: "Ingestion outcomes" })
  expect(outcomes.textContent).toContain(
    "Cards without a usable hosted image: 0"
  )
  expect(outcomes.textContent).toContain(
    "Source records with missing images: 2"
  )
  expect(outcomes.textContent).toContain(
    "Source records with invalid images: 1"
  )
  expect(outcomes.textContent).toContain("Hosting only: 1")
  expect(outcomes.textContent).toContain("Retryable error groups: 0")
  expect(outcomes.textContent).toContain("Image repairs: 2")
  expect(outcomes.textContent).toContain("Metadata takeovers: 1")
  expect(outcomes.textContent).toContain("New Cards: 3")
  expect(outcomes.textContent).toContain("Skipped source records: 4")
  expect(outcomes.textContent).toContain("Pending review: 1")
})

it("shows a load error with one manual retry", async () => {
  readStatus = 0
  renderAdminAt("/catalog-workflow")
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Could not load the workflow"
  )
  expect(
    screen.getByRole("button", { name: "Start" }).hasAttribute("disabled")
  ).toBe(true)
  readStatus = 200
  fireEvent.click(screen.getByRole("button", { name: "Retry loading" }))
  expect(await screen.findByText(/No catalog run yet/)).not.toBeNull()
})

it.each([false, true])(
  "recovers the saved run after a lost Start response (read fails: %s)",
  async (readFails) => {
    renderAdminAt("/catalog-workflow")
    await screen.findByText(/No catalog run yet/)
    losePostResponse = true
    readStatus = readFails ? 0 : 200
    fireEvent.click(screen.getByRole("button", { name: "Start" }))

    if (readFails) {
      await screen.findByText("Could not load the workflow.")
      expect(
        screen.getByRole("button", { name: "Start" }).hasAttribute("disabled")
      ).toBe(true)
      readStatus = 200
      fireEvent.click(screen.getByRole("button", { name: "Retry loading" }))
    }

    expect(
      await screen.findByRole("link", { name: `Run ${runID}` })
    ).not.toBeNull()
    expect(
      screen.getByRole("button", { name: "Start" }).hasAttribute("disabled")
    ).toBe(true)
    expect(posts).toEqual(["/admin/catalog-runs"])
  }
)

it("shows a mutation error without automatic replay", async () => {
  postStatus = 503
  renderAdminAt("/catalog-workflow")
  await screen.findByText(/No catalog run yet/)
  fireEvent.click(screen.getByRole("button", { name: "Start" }))
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Worker is unavailable"
  )
  expect(posts).toEqual(["/admin/catalog-runs"])
})
