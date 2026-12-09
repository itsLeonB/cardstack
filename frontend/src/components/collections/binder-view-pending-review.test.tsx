import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { IDBFactory, IDBKeyRange, IDBObjectStore } from "fake-indexeddb"
import { Blob as NodeBlob } from "node:buffer"
import { toast } from "sonner"
import { BinderView } from "./binder-view"
import {
  listPageReviews,
  savePageReview,
  savePageInsertion,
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
  it.each(["absent", "unavailable"])(
    "never sends Add Page without a durable claim when IndexedDB is %s",
    async (storage) => {
      const binder = fakeBinder({ leafCount: 2 })
      stubBinderApi(binder)
      if (storage === "absent") vi.stubGlobal("indexedDB", undefined)
      else
        vi.spyOn(indexedDB, "open").mockImplementation(() => {
          throw new Error("Storage unavailable")
        })
      const error = vi.spyOn(toast, "error")
      renderWithClient(<BinderView collectionId="col-1" />)
      const add = await screen.findByRole("button", { name: "Add Page before" })
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      fireEvent.click(add)
      await waitFor(() => expect(error).toHaveBeenCalled())
      expect(
        binder.requests.filter((request) => request.method === "POST")
      ).toEqual([])
      expect(
        screen.getByRole("button", { name: "Scan this Page" })
      ).toBeTruthy()
    }
  )

  it("claims before taking the capacity snapshot, so a racing last-Page autosave cannot overflow", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    await savePageReview(pendingReview(1))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText(BANNER)
    let racingSave: Promise<boolean> | undefined
    const getAll = IDBObjectStore.prototype.getAll
    const snapshot = vi
      .spyOn(IDBObjectStore.prototype, "getAll")
      .mockImplementation(function (this: IDBObjectStore, ...args) {
        if (!racingSave)
          racingSave = savePageReview(pendingReview(4)).then(
            () => true,
            () => false
          )
        return getAll.apply(this, args)
      })
    fireEvent.click(screen.getByRole("button", { name: "Add Page before" }))
    await screen.findByText("Page 1 of 4")
    await waitFor(() =>
      expect(binder.requests.some((request) => request.method === "POST")).toBe(
        true
      )
    )
    expect(await racingSave).toBe(false)
    snapshot.mockRestore()
    await screen.findByRole("button", { name: "Go to Page 2" })
    expect(
      (await listPageReviews("user-1", "col-1")).map((review) => review.page)
    ).toEqual([2])
    expect(binder.leafCount).toBe(2)
  })

  it("requires Web Locks for insertion rather than sending an unowned request", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    Object.defineProperty(navigator, "locks", {
      configurable: true,
      value: undefined,
    })
    const error = vi.spyOn(toast, "error")
    renderWithClient(<BinderView collectionId="col-1" />)
    const add = await screen.findByRole("button", { name: "Add Page before" })
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    fireEvent.click(add)
    await waitFor(() =>
      expect(error).toHaveBeenCalledWith(
        "This action needs HTTPS and a browser with Web Locks support."
      )
    )
    expect(binder.requests.some((request) => request.method === "POST")).toBe(
      false
    )
  })

  it("claims insertion before POST across two independent binder views", async () => {
    stubBinderApi(fakeBinder({ leafCount: 2 }))
    const fetch = globalThis.fetch
    let finish: ((response: Response) => void) | undefined
    let posts = 0
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST") {
        posts++
        return new Promise<Response>((resolve) => {
          finish = resolve
        })
      }
      return fetch(input, init)
    })
    await savePageReview(pendingReview(1))
    const first = renderWithClient(<BinderView collectionId="col-1" />)
    const second = renderWithClient(<BinderView collectionId="col-1" />)
    const firstView = within(first.container)
    const secondView = within(second.container)
    await firstView.findByText(BANNER)
    await secondView.findByText(BANNER)
    fireEvent.click(firstView.getByRole("button", { name: "Add Page before" }))
    await waitFor(() => expect(posts).toBe(1))
    fireEvent.click(secondView.getByRole("button", { name: "Add Page before" }))
    await secondView.findByText(/Pending scans are blocked/)
    expect(posts).toBe(1)
    fireEvent.click(
      secondView.getByRole("button", { name: "I verified the Page was added" })
    )
    await secondView.findByText(
      "Another tab is saving this binder. Try again when it finishes."
    )
    expect(
      (await listPageReviews("user-1", "col-1")).map((review) => review.page)
    ).toEqual([1])
    finish?.(
      new Response(JSON.stringify({ detail: "Try again" }), { status: 503 })
    )
    await firstView.findByText(BANNER)
    fireEvent.click(
      secondView.getByRole("button", {
        name: "I verified the Page was not added",
      })
    )
    await secondView.findByText(BANNER)
    expect(posts).toBe(1)
  })

  it.each(["Clear", "Move"])(
    "waits for a pending Slot %s before adding a Page",
    async (action) => {
      Element.prototype.scrollIntoView = vi.fn()
      const binder = fakeBinder({
        leafCount: 2,
        cardCount: 1,
        filled: {
          1: {
            "1,1": {
              state: "card",
              card: catalogCard("pikachu", "Pikachu", "025"),
            },
          },
        },
      })
      stubBinderApi(binder)
      const fetch = globalThis.fetch
      let finish: (() => void) | undefined
      vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
        if (
          (String(input).endsWith("/slots/move") ||
            init?.method === "DELETE") &&
          !finish
        )
          return new Promise<Response>((resolve) => {
            finish = () => {
              void fetch(input, init).then(resolve)
            }
          })
        return fetch(input, init)
      })
      renderWithClient(<BinderView collectionId="col-1" />)
      const add = await screen.findByRole("button", { name: "Add Page before" })
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      fireEvent.click(
        screen.getByRole("button", {
          name: "Row 1, column 1: Pikachu, Base Set",
        })
      )
      fireEvent.click(screen.getByRole("button", { name: action }))
      if (action === "Move")
        fireEvent.click(
          screen.getByRole("button", { name: "Row 1, column 2: empty" })
        )
      await waitFor(() => expect(finish).toBeTypeOf("function"))
      expect(add.hasAttribute("disabled")).toBe(true)
      fireEvent.click(add)
      expect(
        binder.requests.some((request) =>
          request.path.endsWith("/binder/pages")
        )
      ).toBe(false)
      finish?.()
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      fireEvent.click(add)
      await waitFor(() =>
        expect(
          binder.requests.some(
            (request) =>
              request.method === "POST" &&
              request.path.endsWith("/binder/pages")
          )
        ).toBe(true)
      )
    }
  )

  it.each([false, true])(
    "keeps ordinary actions available on storage failure unless insertion is known: %s",
    async (known) => {
      const binder = fakeBinder({ leafCount: 2 })
      stubBinderApi(binder)
      if (known)
        await savePageInsertion({
          userId: "user-1",
          collectionId: "col-1",
          page: 0,
          boundary: 1,
          operationId: "known",
          outcome: "unknown",
        })
      vi.spyOn(indexedDB, "open").mockImplementation(() => {
        throw new Error("Storage unavailable")
      })
      renderWithClient(<BinderView collectionId="col-1" />)
      const addLeaf = await screen.findByRole("button", {
        name: "Add Leaf after",
      })
      if (known) {
        expect(
          await screen.findByText(/Pending scans are blocked/)
        ).toBeTruthy()
        expect(addLeaf.hasAttribute("disabled")).toBe(true)
        expect(
          screen.queryByRole("button", { name: "Scan this Page" })
        ).toBeNull()
        return
      }
      await waitFor(() => expect(addLeaf.hasAttribute("disabled")).toBe(false))
      expect(
        await screen.findByRole("button", { name: "Scan this Page" })
      ).toBeTruthy()
      fireEvent.click(addLeaf)
      expect(await screen.findByText("Page 3 of 6")).toBeTruthy()
      expect(
        binder.requests.some(
          (request) =>
            request.method === "POST" && request.path.endsWith("/binder/leaves")
        )
      ).toBe(true)
    }
  )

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
    await screen.findByText(BANNER)
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Add Page after" })
          .hasAttribute("disabled")
      ).toBe(false)
    )

    fireEvent.click(screen.getByRole("button", { name: "Add Page after" }))
    await waitFor(() =>
      expect(
        binder.requests.some(
          (request) =>
            request.method === "POST" && request.path.endsWith("/binder/pages")
        )
      ).toBe(true)
    )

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
