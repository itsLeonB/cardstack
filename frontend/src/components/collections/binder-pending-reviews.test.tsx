import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from "@tanstack/react-router"
import { IDBFactory, IDBKeyRange, IDBObjectStore } from "fake-indexeddb"
import { BinderView } from "./binder-view"
import {
  listPageReviews,
  loadPageReview,
  savePageReview,
} from "@/lib/page-review-store"
import type { PendingPageReview } from "@/lib/page-review-store"
import { catalogCard, fakeBinder, stubBinderApi } from "@/test-binder-api"

// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@/lib/session", () => ({
  useSession: () => ({
    user: { id: "user-1", name: null, email: null },
    isAuthenticated: true,
    isLoading: false,
  }),
}))

const reviewFor = (page: number): PendingPageReview => ({
  userId: "user-1",
  collectionId: "col-1",
  page,
  pageVersion: `page-${page}:2:2`,
  grid: { rows: 2, columns: 2 },
  // One cell per Slot on the captured Page grid.
  cells: Array.from({ length: 4 }, () => ({
    photo: new Blob(["cell"]),
    match: { status: "failed" as const },
  })),
})

function renderBinder() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  // The scan screen's leave blocker needs a router, as in the app.
  const root = createRootRoute()
  const binder = createRoute({
    getParentRoute: () => root,
    path: "/",
    component: () => <BinderView collectionId="col-1" />,
  })
  const router = createRouter({
    routeTree: root.addChildren([binder]),
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
  // Photos come back from fake IndexedDB as plain objects, which jsdom cannot turn into object URLs.
  URL.createObjectURL = vi.fn(() => "blob:photo")
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe("BinderView pending Page reviews", () => {
  it.each([false, true])(
    "resumes shifted reviews (%s)",
    async (failStorage) => {
      const user = userEvent.setup()
      const first = catalogCard("card-1", "First Card", "1")
      const chosen = catalogCard("card-2", "Chosen Card", "2")
      const binder = fakeBinder({ leafCount: 2, catalog: [first, chosen] })
      stubBinderApi(binder)
      const review = reviewFor(3)
      review.cells[0] = {
        photo: new Blob(["cell"]),
        match: {
          status: "matched",
          confident: false,
          candidates: [first, chosen],
        },
        cardId: chosen.id,
      }
      review.cells[1]!.mark = "empty"
      review.cells[2]!.mark = "unidentified"
      review.cells[3]!.mark = "empty"
      review.photo = new Blob(["page photo"])
      await savePageReview(review)
      await savePageReview(reviewFor(4))
      const original = await listPageReviews("user-1", "col-1")
      renderBinder()
      await screen.findByText("Page 1 of 4")
      await user.click(
        await screen.findByRole("button", { name: "Go to Page 3" })
      )
      await screen.findByText("Page 3 of 4")
      const put = IDBObjectStore.prototype.put
      const storage = vi
        .spyOn(IDBObjectStore.prototype, "put")
        .mockImplementation(function (this: IDBObjectStore, ...args) {
          const request = put.apply(this, args)
          if (failStorage && args[0].page === 4) this.transaction.abort()
          return request
        })
      await user.click(screen.getByRole("button", { name: "Add Page before" }))
      if (failStorage) {
        await screen.findByRole("button", { name: "Recover pending scans" })
        expect(screen.queryByRole("button", { name: "Resume" })).toBeNull()
        expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull()
        expect(await listPageReviews("user-1", "col-1")).toEqual(original)
        // A new view must read the durable recovery state, not stale query data.
        cleanup()
        renderBinder()
        await screen.findByRole("button", { name: "Recover pending scans" })
        expect(screen.queryByRole("button", { name: "Resume" })).toBeNull()
        storage.mockRestore()
        await user.click(
          screen.getByRole("button", { name: "Recover pending scans" })
        )
      } else storage.mockRestore()
      await waitFor(() =>
        expect(
          screen.queryByText("This Page has an unfinished scan.")
        ).toBeNull()
      )
      await user.click(
        await screen.findByRole("button", { name: "Go to Page 4" })
      )
      await screen.findByText("Page 4 of 6")
      expect(
        await loadPageReview({
          userId: "user-1",
          collectionId: "col-1",
          page: 4,
        })
      ).toEqual({ ...original[0], page: 4, revision: expect.any(String) })
      await user.click(await screen.findByRole("button", { name: "Resume" }))
      expect(await screen.findByText("Chosen Card")).toBeTruthy()
      await user.click(await screen.findByRole("button", { name: "Confirm" }))
      await waitFor(() =>
        expect(
          binder.requests.find((request) => request.method === "PUT")?.path
        ).toBe("/collections/col-1/binder/pages/4")
      )
      expect(
        binder.requests.find((request) => request.method === "PUT")?.body
      ).toEqual({
        expectedVersion: "page-3:2:2",
        operationId: expect.stringMatching(
          /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i
        ),
        slots: [
          { state: "card", cardId: "card-2" },
          { state: "empty" },
          { state: "unidentified" },
          { state: "empty" },
        ],
      })
      await screen.findByRole("button", { name: "Scan this Page" })
      await waitFor(() =>
        expect(
          screen.queryByRole("button", { name: "Go to Page 4" })
        ).toBeNull()
      )
    }
  )

  it("lists the pending Pages under the jump form, and a number jumps to that Page", async () => {
    const user = userEvent.setup()
    stubBinderApi(fakeBinder())
    await savePageReview(reviewFor(4))
    renderBinder()
    await screen.findByText("Page 1 of 20")

    const notice = await screen.findByRole("group", { name: "Pending scans" })
    expect(notice.textContent).toBe("Page 4 has a pending scan")

    await user.click(
      within(notice).getByRole("button", { name: "Go to Page 4" })
    )
    expect(await screen.findByText("Page 4 of 20")).toBeTruthy()
  })

  it("drops the notice once the Page's review is discarded from its banner", async () => {
    const user = userEvent.setup()
    stubBinderApi(fakeBinder())
    await savePageReview(reviewFor(1))
    renderBinder()

    await screen.findByRole("group", { name: "Pending scans" })
    await user.click(screen.getByRole("button", { name: "Discard" }))
    const dialog = await screen.findByRole("alertdialog")
    await user.click(within(dialog).getByRole("button", { name: "Discard" }))

    await waitFor(() =>
      expect(screen.queryByRole("group", { name: "Pending scans" })).toBeNull()
    )
  })

  it("Start over discards the review and opens the photo step", async () => {
    const user = userEvent.setup()
    stubBinderApi(fakeBinder())
    await savePageReview(reviewFor(1))
    renderBinder()
    await screen.findByText("Page 1 of 20")

    await user.click(
      await screen.findByRole("button", { name: "Scan this Page" })
    )
    const dialog = await screen.findByRole("alertdialog")
    await user.click(within(dialog).getByRole("button", { name: "Start over" }))

    expect(
      await screen.findByRole("heading", { name: "Scan Page 1" })
    ).toBeTruthy()
    expect(screen.queryByText("Check each cell.")).toBeNull()
  })

  it("Resume opens the pending review's cells", async () => {
    const user = userEvent.setup()
    stubBinderApi(fakeBinder())
    await savePageReview(reviewFor(1))
    renderBinder()
    await screen.findByText("Page 1 of 20")

    await user.click(
      await screen.findByRole("button", { name: "Scan this Page" })
    )
    const dialog = await screen.findByRole("alertdialog")
    await user.click(within(dialog).getByRole("button", { name: "Resume" }))

    expect(await screen.findByText("Check each cell.")).toBeTruthy()
  })

  it("drops the notice once Confirm saves the Page's review", async () => {
    const user = userEvent.setup()
    stubBinderApi(fakeBinder())
    await savePageReview(reviewFor(1))
    renderBinder()
    await screen.findByText("Page 1 of 20")
    await screen.findByRole("group", { name: "Pending scans" })

    await user.click(screen.getByRole("button", { name: "Scan this Page" }))
    const dialog = await screen.findByRole("alertdialog")
    await user.click(within(dialog).getByRole("button", { name: "Resume" }))
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await screen.findByRole("button", { name: "Scan this Page" })

    await waitFor(() =>
      expect(screen.queryByRole("group", { name: "Pending scans" })).toBeNull()
    )
    expect(
      await loadPageReview({ userId: "user-1", collectionId: "col-1", page: 1 })
    ).toBeUndefined()
  })
})
