import { afterEach, beforeEach, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { QueryClient } from "@tanstack/react-query"
import {
  RouterProvider,
  createMemoryHistory,
  createRouter,
} from "@tanstack/react-router"
import type { AuthGate } from "@/lib/clerk-auth"
import type { CatalogRunView } from "@/generated/models/catalogRunView"
import { routeTree } from "@/routeTree.gen"

// Clerk is the identity boundary; router, query client, generated calls, and route stay real.
// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@clerk/react", () =>
  import("@/test-clerk").then((m) => m.clerkModule())
)

const runID = "00000000-0000-4000-8000-000000000001"
const run = {
  id: runID,
  state: "active",
  step: "host-images",
  error: "",
  outcomes: {
    missingImages: 0,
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
let current: CatalogRunView
let posts: string[]
let readStatus: number
let postStatus: number
let losePostResponse: boolean

beforeEach(() => {
  vi.stubEnv("VITE_CLERK_PUBLISHABLE_KEY", "pk_test_catalog")
  current = { active: null, selected: null }
  posts = []
  readStatus = 200
  postStatus = 200
  losePostResponse = false
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, options?: RequestInit) => {
      const url = new URL(input, "http://localhost")
      if (url.pathname === "/admin/check")
        return new Response(null, { status: 204 })
      if (options?.method === "POST") {
        posts.push(url.pathname)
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
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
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
    expect(
      screen.getByText(/manual Restart may create another billable job/)
    ).not.toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Restart" }))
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
        missingImages: 2,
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
  expect(outcomes.textContent).toContain("Missing source images: 2")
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
