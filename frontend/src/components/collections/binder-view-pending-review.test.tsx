import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { IDBFactory, IDBKeyRange } from "fake-indexeddb"
import { Blob as NodeBlob } from "node:buffer"
import { toast } from "sonner"
import { BinderView } from "./binder-view"
import { listPageReviews, savePageReview } from "@/lib/page-review-store"
import type { PendingPageReview } from "@/lib/page-review-store"
import { fakeBinder, stubBinderApi } from "@/test-binder-api"

// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@/lib/session", () => ({
  useSession: () => ({
    user: { id: "user-1", name: null, email: null },
    isAuthenticated: true,
    isLoading: false,
  }),
}))

beforeEach(() => {
  // A fresh in-memory database for every test.
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

// SAFETY: Node's Blob reads the same as the DOM Blob that a cell's photo is typed as.
const photo = () => new NodeBlob(["cell"]) as Blob

// A pending review on the default binder (2 rows by 2 columns, so 4 cells).
function pendingReview(page: number, cells = 4): PendingPageReview {
  return {
    userId: "user-1",
    collectionId: "col-1",
    page,
    grid: { rows: 1, columns: cells },
    cells: Array.from({ length: cells }, () => ({
      photo: photo(),
      match: { status: "failed" as const },
      mark: "empty" as const,
    })),
  }
}

function renderWithClient(ui: React.ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>
  )
}

function goToPage(page: number) {
  fireEvent.change(screen.getByRole("spinbutton", { name: "Page number" }), {
    target: { value: String(page) },
  })
  fireEvent.click(screen.getByRole("button", { name: "Go to page" }))
}

const BANNER = "This Page has an unfinished scan."

describe("BinderView Add Page", () => {
  it.each(["refused", "network"])(
    "keeps pending reviews on their Pages when Add Page is %s",
    async (failure) => {
      const binder = fakeBinder({
        leafCount: 2,
        writeError: { status: 400, detail: "Cannot add this Page." },
      })
      const fetchMock = stubBinderApi(binder)
      const error = vi.spyOn(toast, "error")
      await savePageReview(pendingReview(1))
      const original = await listPageReviews("user-1", "col-1")
      renderWithClient(<BinderView collectionId="col-1" />)
      await screen.findByText(BANNER)
      if (failure === "network")
        fetchMock.mockRejectedValueOnce(new TypeError("offline"))

      fireEvent.click(screen.getByRole("button", { name: "Add Page before" }))

      await waitFor(() => expect(error).toHaveBeenCalled())
      expect(screen.getByText("Page 1 of 4")).toBeTruthy()
      expect(await listPageReviews("user-1", "col-1")).toEqual(original)
      if (failure === "network") {
        expect(screen.queryByRole("button", { name: "Resume" })).toBeNull()
        expect(
          await screen.findByRole("button", {
            name: "I verified the Page was not added",
          })
        ).toBeTruthy()
        cleanup()
        renderWithClient(<BinderView collectionId="col-1" />)
        fireEvent.click(
          await screen.findByRole("button", {
            name: "I verified the Page was not added",
          })
        )
      }
      expect(await screen.findByText(BANNER)).toBeTruthy()
      expect(
        await screen.findByRole("button", { name: "Go to Page 1" })
      ).toBeTruthy()
      expect(screen.queryByRole("button", { name: "Go to Page 2" })).toBeNull()
    }
  )

  it("does not move reviews before the server saves and blocks a second correction while saving", async () => {
    stubBinderApi(fakeBinder({ leafCount: 2 }))
    const fetch = globalThis.fetch
    let finish: ((response: Response) => void) | undefined
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST")
        return new Promise<Response>((resolve) => {
          finish = resolve
        })
      return fetch(input, init)
    })
    await savePageReview(pendingReview(1))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText(BANNER)
    fireEvent.click(screen.getByRole("button", { name: "Add Page before" }))
    await waitFor(() => expect(finish).toBeTypeOf("function"))
    expect(await listPageReviews("user-1", "col-1")).toHaveLength(1)
    expect(screen.queryByRole("button", { name: "Resume" })).toBeNull()
    expect(
      screen
        .getByRole("button", { name: "Add Page before" })
        .hasAttribute("disabled")
    ).toBe(true)
    expect(
      screen
        .getByRole("button", { name: "Add Leaf after" })
        .hasAttribute("disabled")
    ).toBe(true)
    finish?.(
      new Response(JSON.stringify({ detail: "Try again." }), { status: 503 })
    )
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Add Page before" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    expect(screen.getByRole("button", { name: "Go to Page 1" })).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Go to Page 2" })).toBeNull()
  })

  it("keeps an earlier review and shifts the empty final Page's review into new capacity", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    await savePageReview(pendingReview(1))
    await savePageReview(pendingReview(4))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 4")

    fireEvent.click(screen.getByRole("button", { name: "Add Page after" }))

    expect(await screen.findByText("Page 2 of 6")).toBeTruthy()
    expect(
      await screen.findByRole("button", { name: "Go to Page 1" })
    ).toBeTruthy()
    expect(
      await screen.findByRole("button", { name: "Go to Page 5" })
    ).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Go to Page 4" })).toBeNull()
    expect(
      binder.requests.find((request) => request.method === "POST")?.body
    ).toEqual({
      page: 1,
      placement: "after",
      reserveLastPage: true,
    })
  })
})

describe("BinderView pending Page Reviews follow their Leaf", () => {
  it("moves a pending review to its new Page when a Leaf is added before it", async () => {
    stubBinderApi(fakeBinder())
    await savePageReview(pendingReview(4))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    goToPage(4)
    expect(await screen.findByText(BANNER)).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Add Leaf before" }))
    expect(await screen.findByText("Page 3 of 22")).toBeTruthy()

    goToPage(6)
    expect(await screen.findByText(BANNER)).toBeTruthy()
    goToPage(4)
    expect(await screen.findByText("Page 4 of 22")).toBeTruthy()
    await waitFor(() => expect(screen.queryByText(BANNER)).toBeNull())
  })

  it("discards the review of a removed Leaf's own Pages with a one-line message", async () => {
    stubBinderApi(fakeBinder({ leafCount: 4 }))
    await savePageReview(pendingReview(3))
    const info = vi.spyOn(toast, "info")
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 8")
    goToPage(3)
    expect(await screen.findByText(BANNER)).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Remove Leaf" }))

    expect(await screen.findByText("Page 3 of 6")).toBeTruthy()
    await waitFor(() =>
      expect(info).toHaveBeenCalledWith(
        "Discarded the pending review of Page 3 with its Leaf."
      )
    )
    await waitFor(() => expect(screen.queryByText(BANNER)).toBeNull())
  })

  it("moves a review after a removed Leaf down to its new Page", async () => {
    stubBinderApi(fakeBinder({ leafCount: 4 }))
    await savePageReview(pendingReview(5))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 8")
    goToPage(3)
    await screen.findByText("Page 3 of 8")
    expect(screen.queryByText(BANNER)).toBeNull()

    fireEvent.click(screen.getByRole("button", { name: "Remove Leaf" }))

    expect(await screen.findByText("Page 3 of 6")).toBeTruthy()
    expect(await screen.findByText(BANNER)).toBeTruthy()
  })

  it("lists the new Page number in the notice after a Leaf is added before it", async () => {
    stubBinderApi(fakeBinder())
    await savePageReview(pendingReview(4))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    goToPage(4)
    expect(
      await screen.findByRole("button", { name: "Go to Page 4" })
    ).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Add Leaf before" }))

    expect(
      await screen.findByRole("button", { name: "Go to Page 6" })
    ).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Go to Page 4" })).toBeNull()
  })

  it("drops a pending review from the notice when its Page's Leaf is removed", async () => {
    stubBinderApi(fakeBinder({ leafCount: 4 }))
    await savePageReview(pendingReview(3))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 8")
    goToPage(3)
    expect(
      await screen.findByRole("button", { name: "Go to Page 3" })
    ).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Remove Leaf" }))

    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Go to Page 3" })).toBeNull()
    )
  })
})

describe("BinderView discards a review whose Layout no longer matches", () => {
  it("discards it with a one-line message when the binder opens", async () => {
    stubBinderApi(fakeBinder())
    // Three cells on a 2 by 2 Layout.
    await savePageReview(pendingReview(1, 3))
    const info = vi.spyOn(toast, "info")
    renderWithClient(<BinderView collectionId="col-1" />)

    await waitFor(() =>
      expect(info).toHaveBeenCalledWith(
        "Discarded the pending review of Page 1: the Layout changed."
      )
    )
    expect(await screen.findByText("Page 1 of 20")).toBeTruthy()
    await waitFor(() => expect(screen.queryByText(BANNER)).toBeNull())
  })
})
