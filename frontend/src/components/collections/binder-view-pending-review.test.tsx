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
import type { getBinderPage } from "@/generated/endpoints/binder/binder"
import {
  getGetBinderPageQueryKey,
  removeBinderLeaf,
} from "@/generated/endpoints/binder/binder"
import {
  listPageReviews,
  loadPageInsertion,
  loadLeafChange,
  saveLeafChange,
  setLeafChangeOutcome,
  shiftLeafReviews,
  withPageReviewLock,
  setPageReviewConfirmation,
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
    pageVersion: `page-${page}:2:2`,
    grid: cells === 4 ? { rows: 2, columns: 2 } : { rows: 1, columns: cells },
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
  const view = render(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>
  )
  return { ...view, queryClient }
}

function goToPage(page: number) {
  fireEvent.change(screen.getByRole("spinbutton", { name: "Page number" }), {
    target: { value: String(page) },
  })
  fireEvent.click(screen.getByRole("button", { name: "Go to page" }))
}

const BANNER = "This Page has an unfinished scan."

describe("BinderView Add Page", () => {
  it.each(["panel", "destination"])(
    "keeps the rendered %s revision when a move crosses a refetch",
    async (stale) => {
      Element.prototype.scrollIntoView = vi.fn()
      const binder = fakeBinder({
        leafCount: 3,
        cardCount: 2,
        filled: {
          1: {
            "1,1": {
              state: "card",
              card: catalogCard("bulbasaur", "Bulbasaur", "001"),
            },
          },
          2: {
            "1,1": {
              state: "card",
              card: catalogCard("pikachu", "Pikachu", "025"),
            },
          },
        },
      })
      stubBinderApi(binder)
      const first = renderWithClient(<BinderView collectionId="col-1" />)
      const firstView = within(first.container)
      const ready = await firstView.findByRole("button", {
        name: "Add Page before",
      })
      await waitFor(() => expect(ready.hasAttribute("disabled")).toBe(false))
      const turn = (page: number) => {
        fireEvent.change(
          firstView.getByRole("spinbutton", { name: "Page number" }),
          { target: { value: String(page) } }
        )
        fireEvent.click(firstView.getByRole("button", { name: "Go to page" }))
      }
      if (stale === "panel") {
        turn(2)
        fireEvent.click(
          await firstView.findByRole("button", {
            name: "Row 1, column 1: Pikachu, Base Set",
          })
        )
      }
      const second = renderWithClient(<BinderView collectionId="col-1" />)
      const secondView = within(second.container)
      const add = await secondView.findByRole("button", {
        name: "Add Page before",
      })
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      fireEvent.click(add)
      await waitFor(() =>
        expect(binder.filled[3]?.["1,1"]?.card?.id).toBe("pikachu")
      )
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      second.unmount()
      if (stale === "panel") {
        await first.queryClient.invalidateQueries({
          queryKey: getGetBinderPageQueryKey("col-1", 2),
        })
        await firstView.findByRole("button", {
          name: "Row 1, column 1: Bulbasaur, Base Set",
        })
        fireEvent.click(firstView.getByRole("button", { name: "Move" }))
        fireEvent.click(
          firstView.getByRole("button", { name: "Row 1, column 2: empty" })
        )
        await firstView.findByText(
          "This review moved or needs recovery. Open it again from the binder."
        )
      } else {
        turn(3)
        fireEvent.click(
          await firstView.findByRole("button", {
            name: "Row 1, column 1: Pikachu, Base Set",
          })
        )
        fireEvent.click(firstView.getByRole("button", { name: "Move" }))
        const fetch = globalThis.fetch
        let finish: (() => void) | undefined
        let pending: Promise<Response> | undefined
        vi.stubGlobal(
          "fetch",
          (input: RequestInfo | URL, init?: RequestInit) => {
            if (
              (init?.method ?? "GET") === "GET" &&
              String(input).endsWith("/binder/pages/1")
            ) {
              pending ??= new Promise<Response>((resolve) => {
                finish = () => {
                  void fetch(input, init).then(resolve)
                }
              })
              return pending.then((response) => response.clone())
            }
            return fetch(input, init)
          }
        )
        turn(1)
        try {
          await firstView.findByText("Page 1 of 6")
          await waitFor(() => expect(finish).toBeTypeOf("function"))
          fireEvent.click(
            firstView.getByRole("button", {
              name: "Row 1, column 1: Bulbasaur, Base Set",
            })
          )
          await firstView.findByText(
            "This review moved or needs recovery. Open it again from the binder."
          )
        } finally {
          finish?.()
        }
        await firstView.findByRole("button", { name: "Row 1, column 1: empty" })
      }
      expect(
        binder.requests.filter((request) =>
          request.path.endsWith("/binder/slots/move")
        )
      ).toEqual([])
      expect(
        firstView.queryByRole("button", { name: "Cancel move" })
      ).toBeNull()
      expect(binder.filled[3]?.["1,1"]?.card?.id).toBe("pikachu")
    }
  )

  it("retires a fenced review from the list while the selected Page is missing", async () => {
    Element.prototype.scrollIntoView = vi.fn()
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    const pending = {
      ...pendingReview(4),
      reviewId: "orphaned-review",
      confirmation: "saving" as const,
      confirmationAttemptId: crypto.randomUUID(),
    }
    await savePageReview(pending)
    expect((await removeBinderLeaf("col-1", 2)).status).toBe(200)
    const fetch = globalThis.fetch
    const resolved: string[] = []
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (
        init?.method === "POST" &&
        String(input).endsWith(
          `/pages/4/confirmations/${pending.confirmationAttemptId}/resolve`
        )
      ) {
        resolved.push(String(input))
        return Promise.resolve(
          new Response(JSON.stringify({ data: { outcome: "not-saved" } }), {
            status: 200,
          })
        )
      }
      return fetch(input, init)
    })
    renderWithClient(
      <BinderView
        collectionId="col-1"
        jumpTo={{ page: 4, row: 1, column: 1 }}
      />
    )
    fireEvent.click(
      await screen.findByRole("button", { name: "Retire Page 4 review" })
    )
    const gets = binder.requests.filter(
      (request) => request.method === "GET"
    ).length
    fireEvent.click(
      await screen.findByRole("button", { name: "Check result and retire" })
    )
    await waitFor(async () =>
      expect(await listPageReviews("user-1", "col-1")).toEqual([])
    )
    expect(resolved).toHaveLength(1)
    expect(
      binder.requests.filter((request) => request.method === "GET")
    ).toHaveLength(gets)
    expect(
      binder.requests.filter((request) => request.method === "PUT")
    ).toEqual([])
  })

  it("requires another inspection when the Leaf journal changes", async () => {
    const binder = fakeBinder({ leafCount: 3 })
    stubBinderApi(binder)
    const first = {
      userId: "user-1",
      collectionId: "col-1",
      page: -2 as const,
      operationId: "first-leaf",
      change: { kind: "remove" as const, leaf: 3 },
      outcome: "unknown" as const,
    }
    await saveLeafChange(first)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 6")
    fireEvent.click(
      await screen.findByRole("button", { name: "Refresh saved binder" })
    )
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "I verified the Leaf change saved" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    const second = { ...first, operationId: "second-leaf" }
    await withPageReviewLock(first, async () => {
      const refused = (await setLeafChangeOutcome(first, "refused"))!
      await shiftLeafReviews(refused)
      await saveLeafChange(second)
    })
    fireEvent.click(
      screen.getByRole("button", { name: "I verified the Leaf change saved" })
    )
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Refresh saved binder" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    expect(
      screen
        .getByRole("button", { name: "I verified the Leaf change saved" })
        .hasAttribute("disabled")
    ).toBe(true)
    expect(await loadLeafChange(second)).toEqual(second)
    fireEvent.click(
      screen.getByRole("button", { name: "Refresh saved binder" })
    )
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", {
            name: "I verified the Leaf change did not save",
          })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(
      screen.getByRole("button", {
        name: "I verified the Leaf change did not save",
      })
    )
    await waitFor(async () =>
      expect(await loadLeafChange(second)).toBeUndefined()
    )
    expect(
      binder.requests.filter((request) => request.method !== "GET")
    ).toEqual([])
  })

  it.each([
    { selected: 6, failRefresh: false },
    { selected: 2, failRefresh: false },
    { selected: 6, failRefresh: true },
  ])(
    "recovers the saved capacity with selected Page $selected (refresh fails: $failRefresh)",
    async ({ selected, failRefresh }) => {
      Element.prototype.scrollIntoView = vi.fn()
      const binder = fakeBinder({ leafCount: 3 })
      stubBinderApi(binder)
      expect((await removeBinderLeaf("col-1", 3)).status).toBe(200)
      const journal = {
        userId: "user-1",
        collectionId: "col-1",
        page: -2 as const,
        operationId: "committed-remove",
        change: { kind: "remove" as const, leaf: 3 },
        outcome: "committed" as const,
      }
      await saveLeafChange(journal)
      const fetch = globalThis.fetch
      let unavailable = false
      vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) =>
        unavailable
          ? Promise.resolve(new Response("{}", { status: 503 }))
          : fetch(input, init)
      )
      renderWithClient(
        <BinderView
          collectionId="col-1"
          jumpTo={{ page: selected, row: 1, column: 1 }}
        />
      )
      const recover = await screen.findByRole("button", {
        name: "Recover Leaf change",
      })
      unavailable = failRefresh
      fireEvent.click(recover)
      await waitFor(async () =>
        expect(await loadLeafChange(journal)).toBeUndefined()
      )
      if (failRefresh) {
        const refresh = await screen.findByRole("button", {
          name: "Refresh saved binder",
        })
        await waitFor(() =>
          expect(refresh.hasAttribute("disabled")).toBe(false)
        )
        unavailable = false
        fireEvent.click(refresh)
      }
      await screen.findByText(`Page ${Math.min(selected, 4)} of 4`)
      expect(
        screen.queryByRole("button", { name: "Recover Leaf change" })
      ).toBeNull()
      expect(
        binder.requests.filter((request) => request.method === "DELETE")
      ).toHaveLength(1)
    }
  )

  it("keeps an older in-flight query from overwriting the inspected binder", async () => {
    const binder = fakeBinder({ leafCount: 3 })
    stubBinderApi(binder)
    const journal = {
      userId: "user-1",
      collectionId: "col-1",
      page: -2 as const,
      operationId: "inspected",
      change: { kind: "remove" as const, leaf: 3 },
      outcome: "unknown" as const,
    }
    await saveLeafChange(journal)
    const fetch = globalThis.fetch
    let holdNext = false
    let release: (() => void) | undefined
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const response = await fetch(input, init)
        if (holdNext && String(input).endsWith("/binder/pages/1")) {
          holdNext = false
          await new Promise<void>((resolve) => {
            release = resolve
          })
        }
        return response
      }
    )
    const { queryClient } = renderWithClient(
      <BinderView collectionId="col-1" />
    )
    await screen.findByText("Page 1 of 6")
    await screen.findByRole("button", { name: "Refresh saved binder" })
    const key = getGetBinderPageQueryKey("col-1", 1)
    holdNext = true
    const oldRead = queryClient.refetchQueries({ queryKey: key, exact: true })
    try {
      await waitFor(() => expect(release).toBeTypeOf("function"))
      expect((await removeBinderLeaf("col-1", 3)).status).toBe(200)
      fireEvent.click(
        screen.getByRole("button", { name: "Refresh saved binder" })
      )
      await screen.findByText("Page 1 of 4")
      release?.()
      await oldRead
      const cached =
        queryClient.getQueryData<Awaited<ReturnType<typeof getBinderPage>>>(key)
      expect(
        cached?.status === 200 ? cached.data.data.layout.leafCount : undefined
      ).toBe(2)
    } finally {
      release?.()
    }
  })

  it("shows Leaf recovery even when the current Page cannot load", async () => {
    const journal = {
      userId: "user-1",
      collectionId: "col-1",
      page: -2 as const,
      operationId: "prepared-leaf",
      change: { kind: "remove" as const, leaf: 2 },
      outcome: "prepared" as const,
    }
    await saveLeafChange(journal)
    vi.stubGlobal(
      "fetch",
      async () =>
        new Response(JSON.stringify({ detail: "Page missing" }), {
          status: 404,
        })
    )
    renderWithClient(<BinderView collectionId="col-1" />)
    fireEvent.click(
      await screen.findByRole("button", { name: "Recover Leaf change" })
    )
    await waitFor(async () =>
      expect(await loadLeafChange(journal)).toBeUndefined()
    )
  })

  it.each(["local rollback", "response lost", "refresh failed"])(
    "keeps the last Leaf's %s recoverable on a valid refreshed Page",
    async (failureMode) => {
      const binder = fakeBinder({ leafCount: 2 })
      stubBinderApi(binder)
      await savePageReview(pendingReview(4))
      const fetch = globalThis.fetch
      let removed = false
      let failRefresh = failureMode === "refresh failed"
      vi.stubGlobal(
        "fetch",
        async (input: RequestInfo | URL, init?: RequestInit) => {
          if (
            removed &&
            failRefresh &&
            (!init?.method || init.method === "GET")
          )
            return new Response("{}", { status: 503 })
          const response = await fetch(input, init)
          if (
            init?.method === "DELETE" &&
            String(input).endsWith("/binder/leaves/2")
          ) {
            removed = true
            if (failureMode !== "local rollback")
              throw new TypeError("Response lost")
          }
          return response
        }
      )
      renderWithClient(<BinderView collectionId="col-1" />)
      await screen.findByText("Page 1 of 4")
      goToPage(4)
      await screen.findByText("Page 4 of 4")
      const remove = screen.getByRole("button", { name: "Remove Leaf" })
      await waitFor(() => expect(remove.hasAttribute("disabled")).toBe(false))
      const put = IDBObjectStore.prototype.put
      const failure =
        failureMode === "local rollback"
          ? vi
              .spyOn(IDBObjectStore.prototype, "put")
              .mockImplementation(function (this: IDBObjectStore, value, key) {
                const request = put.call(this, value, key)
                if (value.page === -1)
                  request.addEventListener(
                    "success",
                    () => this.transaction.abort(),
                    { once: true }
                  )
                return request
              })
          : undefined
      fireEvent.click(remove)
      if (failureMode === "refresh failed") {
        await screen.findByText(/displayed binder is stale/i)
        expect(
          screen
            .getByRole("button", { name: "I verified the Leaf change saved" })
            .hasAttribute("disabled")
        ).toBe(true)
        const refresh = screen.getByRole("button", {
          name: "Refresh saved binder",
        })
        await waitFor(() =>
          expect(refresh.hasAttribute("disabled")).toBe(false)
        )
        failRefresh = false
        fireEvent.click(refresh)
      }
      await screen.findByText("Page 2 of 2")
      failure?.mockRestore()
      expect(
        (await loadLeafChange({ userId: "user-1", collectionId: "col-1" }))
          ?.outcome
      ).toBe(failureMode === "local rollback" ? "committed" : "unknown")
      if (failureMode !== "local rollback")
        await screen.findByText(/fresh Page data does not prove/i)
      const recover = await screen.findByRole("button", {
        name:
          failureMode === "local rollback"
            ? "Recover Leaf change"
            : "I verified the Leaf change saved",
      })
      await waitFor(() => expect(recover.hasAttribute("disabled")).toBe(false))
      fireEvent.click(recover)
      await waitFor(async () =>
        expect(
          await loadLeafChange({ userId: "user-1", collectionId: "col-1" })
        ).toBeUndefined()
      )
      expect(
        binder.requests.filter((request) => request.method === "DELETE")
      ).toHaveLength(1)
      expect(await listPageReviews("user-1", "col-1")).toEqual([])
    }
  )

  it.each(["Add Leaf before", "Remove Leaf"])(
    "keeps %s blocked across remount after local rollback, then recovers without another Leaf request",
    async (action) => {
      const binder = fakeBinder({ leafCount: 3 })
      stubBinderApi(binder)
      await savePageReview(pendingReview(4))
      renderWithClient(<BinderView collectionId="col-1" />)
      const button = await screen.findByRole("button", { name: action })
      await waitFor(() => expect(button.hasAttribute("disabled")).toBe(false))
      const put = IDBObjectStore.prototype.put
      const failure = vi
        .spyOn(IDBObjectStore.prototype, "put")
        .mockImplementation(function (this: IDBObjectStore, value, key) {
          const request = put.call(this, value, key)
          if (value.page === -1)
            request.addEventListener(
              "success",
              () => this.transaction.abort(),
              { once: true }
            )
          return request
        })
      fireEvent.click(button)
      await screen.findByText(
        /Leaf (added|removed), but pending scans could not move/
      )
      failure.mockRestore()
      expect(button.hasAttribute("disabled")).toBe(true)
      expect(
        screen.queryByRole("button", { name: "Scan this Page" })
      ).toBeNull()
      expect(
        (await loadLeafChange({ userId: "user-1", collectionId: "col-1" }))
          ?.outcome
      ).toBe("committed")
      expect(
        (await listPageReviews("user-1", "col-1")).map((r) => r.page)
      ).toEqual([4])
      cleanup()
      renderWithClient(<BinderView collectionId="col-1" />)
      const recover = await screen.findByRole("button", {
        name: "Recover Leaf change",
      })
      expect(
        screen
          .getByRole("button", { name: "Add Page before" })
          .hasAttribute("disabled")
      ).toBe(true)
      expect(
        screen.queryByRole("button", { name: "Scan this Page" })
      ).toBeNull()
      expect(
        screen
          .getByRole("region", { name: "Binder page" })
          .hasAttribute("inert")
      ).toBe(true)
      fireEvent.click(recover)
      await waitFor(() =>
        expect(
          screen.getByRole("button", { name: action }).hasAttribute("disabled")
        ).toBe(false)
      )
      expect(
        await screen.findByRole("button", { name: "Scan this Page" })
      ).toBeTruthy()
      expect(
        (await listPageReviews("user-1", "col-1")).map((r) => r.page)
      ).toEqual([action === "Remove Leaf" ? 2 : 6])
      expect(
        await loadLeafChange({ userId: "user-1", collectionId: "col-1" })
      ).toBeUndefined()
      expect(binder.requests.filter((r) => r.method !== "GET")).toHaveLength(1)
    }
  )

  it("requires owner verification after an unknown Leaf response and never repeats the request", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    await savePageReview(pendingReview(1))
    const fetch = globalThis.fetch
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const response = await fetch(input, init)
        if (init?.method === "POST" && String(input).endsWith("/binder/leaves"))
          throw new TypeError("Response lost")
        return response
      }
    )
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText(BANNER)
    fireEvent.click(screen.getByRole("button", { name: "Add Leaf before" }))
    await screen.findByText(/The Leaf result is not known/)
    cleanup()
    renderWithClient(<BinderView collectionId="col-1" />)
    const verify = await screen.findByRole("button", {
      name: "I verified the Leaf change saved",
    })
    expect(
      screen.queryByRole("button", { name: "Recover Leaf change" })
    ).toBeNull()
    expect(
      screen
        .getByRole("button", { name: "Remove Leaf" })
        .hasAttribute("disabled")
    ).toBe(true)
    expect(verify.hasAttribute("disabled")).toBe(true)
    fireEvent.click(
      screen.getByRole("button", { name: "Refresh saved binder" })
    )
    await waitFor(() => expect(verify.hasAttribute("disabled")).toBe(false))
    fireEvent.click(verify)
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Remove Leaf" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    expect(
      (await listPageReviews("user-1", "col-1")).map((r) => r.page)
    ).toEqual([3])
    expect(binder.requests.filter((r) => r.method !== "GET")).toHaveLength(1)
  })

  it("persists preparation while the fresh capacity read is pending", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    const add = await screen.findByRole("button", { name: "Add Page before" })
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    const fetch = globalThis.fetch
    let rejectRead: ((reason: Error) => void) | undefined
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (
        (init?.method ?? "GET") === "GET" &&
        String(input).endsWith("/binder/pages/1")
      )
        return new Promise<Response>((_resolve, reject) => {
          rejectRead = reject
        })
      return fetch(input, init)
    })
    fireEvent.click(add)
    try {
      await waitFor(async () =>
        expect(
          (await loadPageInsertion({ userId: "user-1", collectionId: "col-1" }))
            ?.outcome
        ).toBe("prepared")
      )
      expect(
        binder.requests.filter((request) => request.method === "POST")
      ).toEqual([])
    } finally {
      rejectRead?.(new Error("Read interrupted"))
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    }
  })

  it("recovers an interrupted preparation without submitting or shifting reviews", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    await savePageReview(pendingReview(1))
    await savePageInsertion({
      userId: "user-1",
      collectionId: "col-1",
      page: 0,
      boundary: 1,
      operationId: "prepared-only",
      outcome: "prepared",
    })
    renderWithClient(<BinderView collectionId="col-1" />)
    const recover = await screen.findByRole("button", {
      name: "Recover pending scans",
    })
    await waitFor(() => expect(recover.hasAttribute("disabled")).toBe(false))
    fireEvent.click(recover)
    await screen.findByText(BANNER)
    expect(
      await loadPageInsertion({ userId: "user-1", collectionId: "col-1" })
    ).toBeUndefined()
    expect(
      (await listPageReviews("user-1", "col-1")).map((review) => review.page)
    ).toEqual([1])
    expect(
      binder.requests.filter((request) => request.method === "POST")
    ).toEqual([])
  })

  it.each([401, 403])(
    "retains an uncertain insertion after replay authentication fails with %s",
    async (status) => {
      const binder = fakeBinder({ leafCount: 2 })
      stubBinderApi(binder)
      const fetch = globalThis.fetch
      const bodies: unknown[] = []
      vi.stubGlobal(
        "fetch",
        async (input: RequestInfo | URL, init?: RequestInit) => {
          if (
            init?.method === "POST" &&
            String(input).endsWith("/binder/pages")
          ) {
            bodies.push(JSON.parse(String(init.body)))
            if (bodies.length === 1) {
              await fetch(input, init)
              throw new TypeError("Response lost")
            }
            if (bodies.length === 2)
              return new Response(JSON.stringify({ detail: "Sign in again" }), {
                status,
              })
          }
          return fetch(input, init)
        }
      )
      await savePageReview(pendingReview(1))
      renderWithClient(<BinderView collectionId="col-1" />)
      await screen.findByText(BANNER)
      fireEvent.click(screen.getByRole("button", { name: "Add Page before" }))
      const recover = await screen.findByRole("button", {
        name: "Recover pending scans",
      })
      await waitFor(() => expect(recover.hasAttribute("disabled")).toBe(false))
      const original = await loadPageInsertion({
        userId: "user-1",
        collectionId: "col-1",
      })
      fireEvent.click(recover)
      await screen.findByText(
        "The server result is not known. Recover pending scans to retry the same operation safely."
      )
      expect(
        await loadPageInsertion({ userId: "user-1", collectionId: "col-1" })
      ).toEqual(original)
      await waitFor(() => expect(recover.hasAttribute("disabled")).toBe(false))
      fireEvent.click(recover)
      await screen.findByRole("button", { name: "Go to Page 2" })
      expect(bodies).toHaveLength(3)
      expect(bodies[1]).toEqual(bodies[0])
      expect(bodies[2]).toEqual(bodies[0])
      expect(Object.keys(binder.pageInsertions)).toHaveLength(1)
    }
  )

  it.each(["saving", "confirmed"] as const)(
    "blocks Page and Leaf changes while a %s review needs cleanup",
    async (confirmation) => {
      const binder = fakeBinder({ leafCount: 2 })
      stubBinderApi(binder)
      const review = pendingReview(1)
      await savePageReview(review)
      await setPageReviewConfirmation(review, confirmation)
      renderWithClient(<BinderView collectionId="col-1" />)
      const add = await screen.findByRole("button", { name: "Add Page before" })
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      expect(screen.queryByRole("button", { name: "Resume" })).toBeNull()
      expect(screen.queryByRole("button", { name: "Discard" })).toBeNull()
      fireEvent.click(add)
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      fireEvent.click(screen.getByRole("button", { name: "Add Leaf before" }))
      await screen.findByText(
        "Finish cleaning up the saved scan before changing Leaves."
      )
      await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
      fireEvent.click(screen.getByRole("button", { name: "Remove Leaf" }))
      await screen.findByText(
        "Finish cleaning up the saved scan before changing Leaves."
      )
      expect(
        binder.requests.filter((request) => request.method !== "GET")
      ).toEqual([])
      expect((await listPageReviews("user-1", "col-1"))[0].confirmation).toBe(
        confirmation
      )
    }
  )

  it.each(["Add Leaf before", "Remove Leaf"])(
    "holds %s ownership until its review transaction commits",
    async (action) => {
      const binder = fakeBinder({ leafCount: 3 })
      stubBinderApi(binder)
      await savePageReview(pendingReview(4))
      const first = renderWithClient(<BinderView collectionId="col-1" />)
      const second = renderWithClient(<BinderView collectionId="col-1" />)
      const firstView = within(first.container)
      const secondView = within(second.container)
      const change = await firstView.findByRole("button", { name: action })
      const add = await secondView.findByRole("button", {
        name: "Add Page before",
      })
      await waitFor(() =>
        expect(
          change.hasAttribute("disabled") || add.hasAttribute("disabled")
        ).toBe(false)
      )
      const fetch = globalThis.fetch
      let afterHttp = false
      vi.stubGlobal(
        "fetch",
        async (input: RequestInfo | URL, init?: RequestInit) => {
          const response = await fetch(input, init)
          if (
            init?.method !== "GET" &&
            String(input).includes("/binder/leaves")
          )
            afterHttp = true
          return response
        }
      )
      let held = false
      let release = false
      const getAll = IDBObjectStore.prototype.getAll
      const storage = vi
        .spyOn(IDBObjectStore.prototype, "getAll")
        .mockImplementation(function (this: IDBObjectStore, ...args) {
          const request = getAll.apply(this, args)
          if (afterHttp && !held) {
            held = true
            request.addEventListener(
              "success",
              () => {
                const keepAlive = () => {
                  const read = this.get("keep-alive")
                  read.onsuccess = () => {
                    if (!release) keepAlive()
                  }
                }
                keepAlive()
              },
              { once: true }
            )
          }
          return request
        })
      const error = vi.spyOn(toast, "error")
      try {
        fireEvent.click(change)
        await waitFor(() => expect(held).toBe(true))
        expect(change.hasAttribute("disabled")).toBe(true)
        fireEvent.click(add)
        await waitFor(() =>
          expect(error).toHaveBeenCalledWith(
            "Another tab is saving this binder. Try again when it finishes."
          )
        )
        fireEvent.click(secondView.getByRole("button", { name: "Remove Leaf" }))
        await secondView.findByText(
          "Another tab is saving this binder. Try again when it finishes."
        )
        expect(
          binder.requests.filter((request) => request.method !== "GET")
        ).toHaveLength(1)
      } finally {
        release = true
        storage.mockRestore()
      }
      await waitFor(() => expect(change.hasAttribute("disabled")).toBe(false))
      expect(
        (await listPageReviews("user-1", "col-1")).map((review) => review.page)
      ).toEqual([action === "Remove Leaf" ? 2 : 6])
    }
  )

  it.each([
    {
      action: "Add Page before",
      sourcePage: 1,
      newPage: 2,
      pickedBefore: false,
    },
    {
      action: "Add Page before",
      sourcePage: 1,
      newPage: 2,
      pickedBefore: true,
    },
    {
      action: "Add Leaf before",
      sourcePage: 1,
      newPage: 3,
      pickedBefore: false,
    },
    { action: "Remove Leaf", sourcePage: 3, newPage: 1, pickedBefore: false },
  ])(
    "rejects a stale rendered move after another tab's $action (picked before: $pickedBefore), then permits a fresh move",
    async ({ action, sourcePage, newPage, pickedBefore }) => {
      Element.prototype.scrollIntoView = vi.fn()
      const binder = fakeBinder({
        leafCount: 4,
        cardCount: 1,
        filled: {
          [sourcePage]: {
            "1,1": {
              state: "card",
              card: catalogCard("pikachu", "Pikachu", "025"),
            },
          },
        },
      })
      stubBinderApi(binder)
      const first = renderWithClient(<BinderView collectionId="col-1" />)
      const firstView = within(first.container)
      await firstView.findByText("Page 1 of 8")
      if (sourcePage !== 1) {
        fireEvent.change(
          firstView.getByRole("spinbutton", { name: "Page number" }),
          { target: { value: String(sourcePage) } }
        )
        fireEvent.click(firstView.getByRole("button", { name: "Go to page" }))
      }
      await firstView.findByRole("button", {
        name: "Row 1, column 1: Pikachu, Base Set",
      })
      const pick = () => {
        fireEvent.click(
          firstView.getByRole("button", {
            name: "Row 1, column 1: Pikachu, Base Set",
          })
        )
        fireEvent.click(firstView.getByRole("button", { name: "Move" }))
      }
      if (pickedBefore) pick()
      const second = renderWithClient(<BinderView collectionId="col-1" />)
      const secondView = within(second.container)
      const change = await secondView.findByRole("button", { name: action })
      await waitFor(() => expect(change.hasAttribute("disabled")).toBe(false))
      fireEvent.click(change)
      await waitFor(() =>
        expect(binder.filled[newPage]?.["1,1"]?.card?.id).toBe("pikachu")
      )
      await waitFor(() => expect(change.hasAttribute("disabled")).toBe(false))
      second.unmount()
      if (!pickedBefore) pick()
      fireEvent.click(
        firstView.getByRole("button", { name: "Row 1, column 2: empty" })
      )
      await firstView.findByText(
        "This review moved or needs recovery. Open it again from the binder."
      )
      expect(
        binder.requests.filter((request) =>
          request.path.endsWith("/binder/slots/move")
        )
      ).toEqual([])
      expect(
        firstView.queryByRole("button", { name: "Cancel move" })
      ).toBeNull()
      await firstView.findByRole("button", { name: "Row 1, column 1: empty" })
      fireEvent.change(
        firstView.getByRole("spinbutton", { name: "Page number" }),
        { target: { value: String(newPage) } }
      )
      fireEvent.click(firstView.getByRole("button", { name: "Go to page" }))
      await firstView.findByRole("button", {
        name: "Row 1, column 1: Pikachu, Base Set",
      })
      pick()
      fireEvent.click(
        firstView.getByRole("button", { name: "Row 1, column 2: empty" })
      )
      await waitFor(() =>
        expect(binder.filled[newPage]?.["1,2"]?.card?.id).toBe("pikachu")
      )
      expect(
        binder.requests.filter((request) =>
          request.path.endsWith("/binder/slots/move")
        )
      ).toHaveLength(1)
    }
  )

  it("uses fresh capacity for the final-Page reservation, not the shown layout", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    const add = await screen.findByRole("button", { name: "Add Page before" })
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    binder.leafCount = 3
    await savePageReview(pendingReview(6))
    fireEvent.click(add)
    await screen.findByRole("button", { name: "Go to Page 7" })
    expect(binder.leafCount).toBe(4)
    expect(
      binder.requests.find((request) => request.method === "POST")?.body
    ).toMatchObject({ expectedLeafCount: 3, reserveLastPage: true })
  })

  it("refuses a capacity race without shifting reviews and refreshes before a new operation", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    const fetch = globalThis.fetch
    let race = true
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (race && init?.method === "POST") {
        binder.leafCount = 3
        race = false
      }
      return fetch(input, init)
    })
    await savePageReview(pendingReview(1))
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText(BANNER)
    fireEvent.click(screen.getByRole("button", { name: "Add Page before" }))
    await screen.findByText("Page 1 of 6")
    const scope = { userId: "user-1", collectionId: "col-1" }
    expect(await loadPageInsertion(scope)).toBeUndefined()
    expect(
      (await listPageReviews(scope.userId, scope.collectionId)).map(
        (review) => review.page
      )
    ).toEqual([1])
    const add = screen.getByRole("button", { name: "Add Page before" })
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    fireEvent.click(add)
    await screen.findByRole("button", { name: "Go to Page 2" })
    const posts = binder.requests.filter((request) => request.method === "POST")
    expect(posts).toHaveLength(2)
    expect(posts[1].body?.operationId).not.toBe(posts[0].body?.operationId)
    expect(posts[1].body?.expectedLeafCount).toBe(3)
  })

  it("clears a preparation failure without POST and retains refusal when local cleanup aborts", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    const add = await screen.findByRole("button", { name: "Add Page before" })
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    const fetch = globalThis.fetch
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (
        (init?.method ?? "GET") === "GET" &&
        String(input).endsWith("/binder/pages/1")
      )
        return Promise.reject(new Error("Preparation read failed"))
      return fetch(input, init)
    })
    const remove = IDBObjectStore.prototype.delete
    const deletion = vi
      .spyOn(IDBObjectStore.prototype, "delete")
      .mockImplementationOnce(function (this: IDBObjectStore, recordKey) {
        const request = remove.call(this, recordKey)
        request.addEventListener("success", () => this.transaction.abort(), {
          once: true,
        })
        return request
      })
    fireEvent.click(add)
    await screen.findByText(/Pending scans are blocked/)
    await waitFor(async () =>
      expect(
        (await loadPageInsertion({ userId: "user-1", collectionId: "col-1" }))
          ?.outcome
      ).toBe("refused")
    )
    deletion.mockRestore()
    expect(
      binder.requests.filter((request) => request.method === "POST")
    ).toEqual([])
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Recover pending scans" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(
      screen.getByRole("button", { name: "Recover pending scans" })
    )
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    expect(
      await loadPageInsertion({ userId: "user-1", collectionId: "col-1" })
    ).toBeUndefined()
  })

  it("keeps a legacy unknown operation without its payload blocked", async () => {
    const binder = fakeBinder({ leafCount: 2 })
    stubBinderApi(binder)
    const claim = {
      userId: "user-1",
      collectionId: "col-1",
      page: 0 as const,
      boundary: 1,
      operationId: "legacy",
      outcome: "unknown" as const,
    }
    await savePageInsertion(claim)
    renderWithClient(<BinderView collectionId="col-1" />)
    fireEvent.click(
      await screen.findByRole("button", { name: "Recover pending scans" })
    )
    await screen.findByText(/older operation has no saved request/)
    expect(await loadPageInsertion(claim)).toEqual(claim)
    expect(
      binder.requests.filter((request) => request.method === "POST")
    ).toEqual([])
  })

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
      secondView.getByRole("button", { name: "Recover pending scans" })
    )
    await secondView.findByText(
      "Another tab is saving this binder. Try again when it finishes."
    )
    expect(
      (await listPageReviews("user-1", "col-1")).map((review) => review.page)
    ).toEqual([1])
    finish?.(
      new Response(JSON.stringify({ detail: "Try again" }), { status: 400 })
    )
    await firstView.findByText(BANNER)
    fireEvent.click(
      secondView.getByRole("button", {
        name: "Recover pending scans",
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
    "keeps scanning available but refuses Leaf changes on storage failure unless insertion blocks everything: %s",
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
      await screen.findByText(
        "Browser storage is unavailable. Restore storage, then retry this Leaf change."
      )
      await waitFor(() => expect(addLeaf.hasAttribute("disabled")).toBe(false))
      fireEvent.click(screen.getByRole("button", { name: "Remove Leaf" }))
      await screen.findByText(
        "Browser storage is unavailable. Restore storage, then retry this Leaf change."
      )
      expect(
        binder.requests.filter((request) => request.method !== "GET")
      ).toEqual([])
      vi.restoreAllMocks()
      await waitFor(() => expect(addLeaf.hasAttribute("disabled")).toBe(false))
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

  it("keeps pending reviews on their Pages when Add Page is refused", async () => {
    const binder = fakeBinder({
      leafCount: 2,
      writeError: { status: 400, detail: "Cannot add this Page." },
    })
    stubBinderApi(binder)
    const error = vi.spyOn(toast, "error")
    await savePageReview(pendingReview(1))
    const original = await listPageReviews("user-1", "col-1")
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText(BANNER)
    fireEvent.click(screen.getByRole("button", { name: "Add Page before" }))
    await waitFor(() => expect(error).toHaveBeenCalled())
    expect(await listPageReviews("user-1", "col-1")).toEqual(original)
    expect(await screen.findByText(BANNER)).toBeTruthy()
    expect(screen.getByRole("button", { name: "Go to Page 1" })).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Go to Page 2" })).toBeNull()
  })

  it.each(["network", "server", "conflict"])(
    "recovers a lost successful response after reload using the same durable payload: %s",
    async (failure) => {
      const binder = fakeBinder({ leafCount: 2 })
      stubBinderApi(binder)
      const fetch = globalThis.fetch
      let first = true
      vi.stubGlobal(
        "fetch",
        async (input: RequestInfo | URL, init?: RequestInit) => {
          if (
            first &&
            init?.method === "POST" &&
            String(input).endsWith("/binder/pages")
          ) {
            first = false
            const claim = await loadPageInsertion({
              userId: "user-1",
              collectionId: "col-1",
            })
            expect(claim?.request).toEqual(JSON.parse(String(init.body)))
            await fetch(input, init)
            if (failure === "network") throw new TypeError("Response lost")
            return new Response(
              JSON.stringify({
                detail: "Response lost",
                code:
                  failure === "conflict"
                    ? "binder_page_insertion_conflict"
                    : undefined,
              }),
              {
                status: failure === "conflict" ? 409 : 503,
              }
            )
          }
          return fetch(input, init)
        }
      )
      await savePageReview(pendingReview(1))
      renderWithClient(<BinderView collectionId="col-1" />)
      await screen.findByText(BANNER)
      fireEvent.click(screen.getByRole("button", { name: "Add Page before" }))
      await screen.findByText(/Pending scans are blocked/)
      await waitFor(() =>
        expect(
          screen
            .getByRole("button", { name: "Recover pending scans" })
            .hasAttribute("disabled")
        ).toBe(false)
      )
      expect((await listPageReviews("user-1", "col-1"))[0].page).toBe(1)
      cleanup()
      renderWithClient(<BinderView collectionId="col-1" />)
      fireEvent.click(
        await screen.findByRole("button", { name: "Recover pending scans" })
      )
      await screen.findByRole("button", { name: "Go to Page 2" })
      const posts = binder.requests.filter(
        (request) => request.method === "POST"
      )
      expect(posts).toHaveLength(2)
      expect(posts[1].body).toEqual(posts[0].body)
      expect(Object.keys(binder.pageInsertions)).toHaveLength(1)
      expect(
        (await listPageReviews("user-1", "col-1")).map((review) => review.page)
      ).toEqual([2])
      expect(
        await loadPageInsertion({ userId: "user-1", collectionId: "col-1" })
      ).toBeUndefined()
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
      new Response(JSON.stringify({ detail: "Try again." }), { status: 400 })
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
      expectedLeafCount: 2,
      operationId: expect.stringMatching(/^[0-9a-f-]{36}$/),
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
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Remove Leaf" })
          .hasAttribute("disabled")
      ).toBe(false)
    )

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
      expect(
        screen
          .getByRole("button", { name: "Remove Leaf" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    expect(await listPageReviews("user-1", "col-1")).toEqual([])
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
