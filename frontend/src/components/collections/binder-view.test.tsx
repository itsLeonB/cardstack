import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { IDBFactory, IDBKeyRange } from "fake-indexeddb"
import { toast } from "sonner"
import { createAuthLostHandler, SESSION_EXPIRED_MESSAGE } from "@/lib/auth-lost"
import { rearmAuthLost, setOnAuthLost, setTokenGetter } from "@/lib/http"
import { SlotPanel } from "./binder-slot-panel"
import { BinderView } from "./binder-view"
import { CreateBinderPanel } from "./create-binder-panel"
import { NETWORK_ERROR } from "@/lib/collections"
import { getGetCollectionQueryKey } from "@/generated/endpoints/collections/collections"
import { catalogCard, fakeBinder, stubBinderApi } from "@/test-binder-api"

// The Page's pending-review banner reads the signed-in user.
// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@/lib/session", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useSession: () => ({
    user: { id: "user-1", name: null, email: null },
    isAuthenticated: true,
    isLoading: false,
  }),
}))

beforeEach(() => {
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
})

afterEach(() => {
  cleanup()
  setTokenGetter(null)
  setOnAuthLost(null)
  rearmAuthLost()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function renderWithClient(ui: React.ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = render(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>
  )
  return { ...view, client: queryClient }
}

function goToPage(page: number) {
  fireEvent.change(screen.getByRole("spinbutton", { name: "Page number" }), {
    target: { value: String(page) },
  })
  fireEvent.click(screen.getByRole("button", { name: "Go to page" }))
}

// The swipe handlers read `touches` and `changedTouches` off the event.
function swipe(
  target: HTMLElement,
  from: { x: number; y: number },
  to: { x: number; y: number }
) {
  const start = new Event("touchstart", { bubbles: true })
  Object.defineProperty(start, "touches", {
    value: [{ clientX: from.x, clientY: from.y }],
  })
  fireEvent(target, start)
  const end = new Event("touchend", { bubbles: true })
  Object.defineProperty(end, "changedTouches", {
    value: [{ clientX: to.x, clientY: to.y }],
  })
  fireEvent(target, end)
}

const pikachu = catalogCard("pikachu", "Pikachu", "025")

describe("BinderView", () => {
  it("shows the Page's Slots by state and the card total against capacity", async () => {
    stubBinderApi(
      fakeBinder({
        filled: {
          1: {
            "1,1": { state: "card", card: pikachu },
            "1,2": { state: "unidentified" },
          },
        },
      })
    )
    renderWithClient(<BinderView collectionId="col-1" />)

    expect(
      await screen.findByRole("button", {
        name: "Row 1, column 1: Pikachu, Base Set",
      })
    ).toBeTruthy()
    expect(screen.getByText("BS · #025")).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Row 1, column 2: Unidentified" })
    ).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Row 2, column 1: empty" })
    ).toBeTruthy()
    expect(screen.getByText("Page 1 of 20")).toBeTruthy()
    expect(
      screen.getByText("Cards and Unidentified: 2 of 80 slots")
    ).toBeTruthy()
    expect(screen.getByText("Unidentified: 1")).toBeTruthy()
  })

  it("swipes, steps and jumps between Pages", async () => {
    const binder = fakeBinder()
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")

    swipe(
      screen.getByRole("region", { name: "Binder page" }),
      { x: 200, y: 100 },
      { x: 100, y: 105 }
    )
    expect(await screen.findByText("Page 2 of 20")).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Next page" }))
    expect(await screen.findByText("Page 3 of 20")).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Previous page" }))
    expect(await screen.findByText("Page 2 of 20")).toBeTruthy()

    goToPage(7)
    expect(await screen.findByText("Page 7 of 20")).toBeTruthy()
    expect(binder.requests.map((r) => r.path)).toContain(
      "/collections/col-1/binder/pages/7"
    )
  })

  it("moves two Pages on two quick Next taps", async () => {
    stubBinderApi(fakeBinder())
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")

    const next = screen.getByRole("button", { name: "Next page" })
    fireEvent.click(next)
    fireEvent.click(next)

    expect(await screen.findByText("Page 3 of 20")).toBeTruthy()
  })

  it("does nothing on Previous at the first Page or Next at the last", async () => {
    const binder = fakeBinder({ leafCount: 1 })
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 2")

    fireEvent.click(screen.getByRole("button", { name: "Previous page" }))
    expect(screen.getByText("Page 1 of 2")).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Next page" }))
    expect(await screen.findByText("Page 2 of 2")).toBeTruthy()

    fireEvent.click(screen.getByRole("button", { name: "Next page" }))
    expect(screen.getByText("Page 2 of 2")).toBeTruthy()
    expect(binder.requests.map((r) => r.path)).not.toContain(
      "/collections/col-1/binder/pages/3"
    )
  })

  it("ignores a short swipe and a mostly vertical one", async () => {
    stubBinderApi(fakeBinder())
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    const pageRegion = screen.getByRole("region", { name: "Binder page" })

    swipe(pageRegion, { x: 200, y: 100 }, { x: 170, y: 100 })
    swipe(pageRegion, { x: 200, y: 100 }, { x: 120, y: 300 })

    expect(screen.getByText("Page 1 of 20")).toBeTruthy()
  })

  it("adds a Leaf before the Leaf being viewed and turns to its front Page", async () => {
    const binder = fakeBinder()
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    goToPage(3)
    await screen.findByText("Page 3 of 20")

    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Add Leaf before" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Add Leaf before" }))

    expect(await screen.findByText("Page 3 of 22")).toBeTruthy()
    expect(binder.requests).toContainEqual(
      expect.objectContaining({
        method: "POST",
        path: "/collections/col-1/binder/leaves",
        body: { leaf: 2, placement: "before" },
      })
    )
  })

  it("adds a Leaf after the Leaf being viewed and turns to its front Page", async () => {
    const binder = fakeBinder()
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    goToPage(3)
    await screen.findByText("Page 3 of 20")

    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Add Leaf after" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Add Leaf after" }))

    expect(await screen.findByText("Page 5 of 22")).toBeTruthy()
    expect(binder.requests).toContainEqual(
      expect.objectContaining({
        method: "POST",
        path: "/collections/col-1/binder/leaves",
        body: { leaf: 2, placement: "after" },
      })
    )
  })

  it("removes the Leaf being viewed and turns to the Leaf that takes its place", async () => {
    const binder = fakeBinder()
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    goToPage(5)
    await screen.findByText("Page 5 of 20")

    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Remove Leaf" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Remove Leaf" }))

    expect(await screen.findByText("Page 5 of 18")).toBeTruthy()
    expect(binder.requests).toContainEqual(
      expect.objectContaining({
        method: "DELETE",
        path: "/collections/col-1/binder/leaves/3",
      })
    )
  })

  it("shows the refusal naming the Page that holds a card", async () => {
    const binder = fakeBinder({
      filled: { 6: { "1,1": { state: "unidentified" } } },
    })
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    goToPage(5)
    await screen.findByText("Page 5 of 20")

    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Remove Leaf" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    fireEvent.click(screen.getByRole("button", { name: "Remove Leaf" }))

    expect((await screen.findByRole("alert")).textContent).toBe(
      "page 6 holds a card; clear it before removing its Leaf"
    )
    await waitFor(() =>
      expect(
        screen
          .getByRole("button", { name: "Remove Leaf" })
          .hasAttribute("disabled")
      ).toBe(false)
    )
    expect(screen.getByText("Page 5 of 20")).toBeTruthy()
    expect(binder.leafCount).toBe(10)
  })

  it.each(["Remove binder", "Clear"])(
    "leaves %s expiry to sign-out",
    async (action) => {
      stubBinderApi(fakeBinder())
      Element.prototype.scrollIntoView = vi.fn()
      const { client } = renderWithClient(
        action === "Clear" ? (
          <SlotPanel
            collectionId="col-1"
            at={{ page: 1, row: 1, column: 1 }}
            slot={{
              row: 1,
              column: 1,
              state: "card",
              card: catalogCard("pikachu", "Pikachu", "025"),
            }}
            onClose={vi.fn()}
            onMove={vi.fn()}
          />
        ) : (
          <BinderView collectionId="col-1" />
        )
      )
      if (action === "Remove binder") await screen.findByText("Page 1 of 20")
      const notice = vi.spyOn(toast, "error")
      let finish!: () => void
      const signOut = new Promise<void>((resolve) => {
        finish = resolve
      })
      setTokenGetter(async ({ skipCache } = {}) => ({
        token: skipCache ? "fresh" : "old",
        sessionId: "one",
      }))
      setOnAuthLost(
        createAuthLostHandler(client, {
          endSession: () => signOut,
          attemptedPath: () => "/collections/col-1",
          redirectToLogin: vi.fn(),
        })
      )

      vi.stubGlobal("fetch", async () =>
        Response.json({ detail: "Refused" }, { status: 401 })
      )
      fireEvent.click(screen.getByRole("button", { name: action }))
      if (action === "Remove binder")
        fireEvent.click(
          screen.getByRole("button", { name: "Confirm remove binder" })
        )
      await waitFor(() => {
        expect(notice).toHaveBeenCalledWith(SESSION_EXPIRED_MESSAGE)
        expect(client.isMutating()).toBe(0)
      })
      expect(notice).toHaveBeenCalledTimes(1)
      if (action === "Clear") {
        await waitFor(() =>
          expect(screen.getByRole("button", { name: action })).toHaveProperty(
            "disabled",
            false
          )
        )
        expect(screen.queryByRole("alert")).toBeNull()
      }
      finish()
    }
  )

  it("reports a network failure on Remove binder as a toast", async () => {
    stubBinderApi(fakeBinder())
    const error = vi.spyOn(toast, "error")
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        throw new TypeError("Failed to fetch")
      })
    )

    fireEvent.click(screen.getByRole("button", { name: "Remove binder" }))
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm remove binder" })
    )

    await vi.waitFor(() => expect(error).toHaveBeenCalledWith(NETWORK_ERROR))
    error.mockRestore()
  })

  it("saves new rows and columns on an empty binder", async () => {
    const binder = fakeBinder()
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")

    fireEvent.click(screen.getByRole("button", { name: "Change layout" }))
    const rows = screen.getByLabelText("Rows per Page")
    const columns = screen.getByLabelText("Columns per Page")
    fireEvent.change(rows, { target: { value: "" } })
    fireEvent.change(columns, { target: { value: "7" } })
    expect(screen.queryByRole("alert")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Save layout" }))
    await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(2))
    expect(rows.getAttribute("aria-invalid")).toBe("true")
    expect(columns.getAttribute("aria-invalid")).toBe("true")
    await waitFor(() => expect(document.activeElement).toBe(rows))
    expect(binder.requests.some((request) => request.method === "PUT")).toBe(
      false
    )
    fireEvent.change(rows, { target: { value: "3" } })
    fireEvent.change(columns, { target: { value: "2" } })
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    fireEvent.click(screen.getByRole("button", { name: "Save layout" }))

    expect(
      await screen.findByRole("button", { name: "Row 3, column 1: empty" })
    ).toBeTruthy()
    expect(binder.requests).toContainEqual(
      expect.objectContaining({
        method: "PUT",
        path: "/collections/col-1/binder/layout",
        body: { rows: 3, columns: 2 },
      })
    )
  })

  it("offers the Layout edit and removal only while every Slot is empty", async () => {
    stubBinderApi(fakeBinder())
    const { unmount } = renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    expect(screen.getByRole("button", { name: "Change layout" })).toBeTruthy()
    expect(screen.getByRole("button", { name: "Remove binder" })).toBeTruthy()
    unmount()

    stubBinderApi(
      fakeBinder({ filled: { 1: { "1,1": { state: "unidentified" } } } })
    )
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")
    expect(screen.queryByRole("button", { name: "Change layout" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Remove binder" })).toBeNull()
  })

  it("removes the binder's Layout after confirming, without refetching its Pages", async () => {
    const binder = fakeBinder()
    stubBinderApi(binder)
    renderWithClient(<BinderView collectionId="col-1" />)
    await screen.findByText("Page 1 of 20")

    fireEvent.click(screen.getByRole("button", { name: "Remove binder" }))
    fireEvent.click(
      screen.getByRole("button", { name: "Confirm remove binder" })
    )
    await vi.waitFor(() =>
      expect(binder.requests).toContainEqual(
        expect.objectContaining({
          method: "DELETE",
          path: "/collections/col-1/binder",
        })
      )
    )
    const pageReads = () =>
      binder.requests.filter((r) => r.path.includes("/binder/pages/")).length
    const readsAfterRemove = pageReads()
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(pageReads()).toBe(readsAfterRemove)
  })
})

describe("CreateBinderPanel", () => {
  it("creates a binder with the chosen preset and the default 10 Leaves", async () => {
    const binder = fakeBinder({ exists: false })
    stubBinderApi(binder)
    renderWithClient(<CreateBinderPanel collectionId="col-1" />)
    fireEvent.click(screen.getByRole("button", { name: "Make this a binder" }))

    const rows = screen.getByLabelText("Rows per Page")
    fireEvent.change(rows, { target: { value: "0" } })
    fireEvent.blur(rows)
    await screen.findByRole("alert")
    const user = userEvent.setup()
    await user.click(screen.getByRole("combobox", { name: "Layout" }))
    await user.click(
      await screen.findByRole("option", { name: "3 × 4 (rows × columns)" })
    )
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    await user.click(screen.getByRole("button", { name: "Create binder" }))

    await vi.waitFor(() =>
      expect(binder.requests).toContainEqual(
        expect.objectContaining({
          method: "POST",
          path: "/collections/col-1/binder",
          body: { rows: 3, columns: 4, leafCount: 10 },
        })
      )
    )
  })

  it("validates Leaves on blur and updates the error during correction", async () => {
    const binder = fakeBinder({ exists: false })
    stubBinderApi(binder)
    renderWithClient(<CreateBinderPanel collectionId="col-1" />)
    fireEvent.click(screen.getByRole("button", { name: "Make this a binder" }))

    const leaves = screen.getByRole("spinbutton", { name: "Leaves" })
    fireEvent.change(leaves, { target: { value: "101" } })
    expect(screen.queryByRole("alert")).toBeNull()
    fireEvent.blur(leaves)
    const error = await screen.findByRole("alert")
    expect(error.textContent).toContain("A binder holds from 1 to 100 Leaves.")
    expect(leaves.getAttribute("aria-invalid")).toBe("true")
    expect(leaves.getAttribute("aria-describedby")).toBe(error.id)
    fireEvent.click(screen.getByRole("button", { name: "Create binder" }))
    await waitFor(() => expect(document.activeElement).toBe(leaves))
    expect(binder.requests).toHaveLength(0)

    fireEvent.change(leaves, { target: { value: "1.5" } })
    expect(screen.getByRole("alert")).toBeTruthy()
    fireEvent.change(leaves, { target: { value: "2" } })
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    fireEvent.click(screen.getByRole("button", { name: "Create binder" }))
    await vi.waitFor(() =>
      expect(binder.requests).toContainEqual(
        expect.objectContaining({
          method: "POST",
          body: { rows: 3, columns: 3, leafCount: 2 },
        })
      )
    )
  })

  it("invalidates the Collection when unmounted during a create", async () => {
    const binder = fakeBinder({ exists: false })
    stubBinderApi(binder)
    const fetchMock = vi.mocked(fetch)
    const originalFetch = fetchMock.getMockImplementation()
    if (!originalFetch) throw new Error("Expected the binder API stub")

    let releaseCreate!: () => void
    let markCreateStarted!: () => void
    const createGate = new Promise<void>((resolve) => {
      releaseCreate = resolve
    })
    const createStarted = new Promise<void>((resolve) => {
      markCreateStarted = resolve
    })

    fetchMock.mockImplementation(async (input, init) => {
      const response = await originalFetch(input, init)
      const url = new URL(String(input))
      if (
        init?.method === "POST" &&
        url.pathname === "/collections/col-1/binder"
      ) {
        markCreateStarted()
        await createGate
      }
      return response
    })

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    queryClient.setQueryData(getGetCollectionQueryKey("col-1"), { id: "col-1" })

    const { unmount } = render(
      <QueryClientProvider client={queryClient}>
        <CreateBinderPanel collectionId="col-1" />
      </QueryClientProvider>
    )
    fireEvent.click(screen.getByRole("button", { name: "Make this a binder" }))
    fireEvent.change(screen.getByRole("combobox", { name: "Layout" }), {
      target: { value: "3x4" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Create binder" }))

    await createStarted
    unmount()
    releaseCreate()

    await vi.waitFor(() =>
      expect(
        queryClient.getQueryState(getGetCollectionQueryKey("col-1"))
          ?.isInvalidated
      ).toBe(true)
    )
  })
})
