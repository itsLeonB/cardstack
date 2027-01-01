import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { toast } from "sonner"
import { createAuthLostHandler, SESSION_EXPIRED_MESSAGE } from "@/lib/auth-lost"
import userEvent from "@testing-library/user-event"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { rearmAuthLost, setOnAuthLost, setTokenGetter } from "@/lib/http"
import { clerkAuth } from "@/lib/clerk-auth"
import { resetCache } from "@/lib/session"
import { ScanScreen } from "./scan-screen"
import { getListMasterInventoryQueryKey } from "@/generated/endpoints/inventory/inventory"
import type { FrameSource } from "@/lib/frame-source"
import type { CardSummary } from "@/generated/models"
import { IDBFactory, IDBKeyRange } from "fake-indexeddb"
import { loadDraft, saveDraft } from "@/lib/draft-addition"
import type { ResolvedScan } from "@/lib/draft-addition"
import type * as TanStackRouter from "@tanstack/react-router"

// The hint's link only needs its text here; the router is not under test.
// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@tanstack/react-router", async (importOriginal) => {
  const actual = await importOriginal<typeof TanStackRouter>()
  return {
    ...actual,
    Link: ({ children, params: _params, to: _to, ...props }: any) => (
      <a {...props}>{children}</a>
    ),
  }
})

// Only the network is faked (`fetch`). The Collection holds `held`; the bulk
// update applies every item unless `declines` lists it. The draft is seeded
// through local storage, so these tests start at the Review step.
const cardOf = (n: number): CardSummary => ({
  id: `card-${n}`,
  name: `Card ${n}`,
  localId: String(n),
  category: "Pokémon",
  tags: [],
  illustrator: "someone",
  imageUrl: "",
  expansionSet: { id: "set-1", code: "SCE", name: "Starter Set", imageUrl: "" },
  rarity: { id: "r-1", code: "RR", name: "Double Rare" },
})

let held = new Map<string, number>()
let declines = new Map<string, "capacity_exceeded" | "card_not_found">()
// What the next bulk request does: answer normally, a server error, or no answer at all.
let bulkMode: "ok" | "error" | "lost" = "ok"
let bulks: { cardId: string; quantity: number }[][] = []
// A binder Collection's Slots: `cardTotal` of its `layout.capacity` are taken. Null for a plain Collection.
let binder: { cardTotal: number } | null = null
let placements: { cardId: string; quantity: number }[][] = []
// What the next placement does: answer normally, a server error (nothing placed), or commit and lose the answer.
let placementMode: "ok" | "error" | "lost" = "ok"
const layout = { rows: 1, columns: 5, leafCount: 1, capacity: 10 }

interface JsonBody {
  data?: unknown
  meta?: unknown
  title?: string
  detail?: string
}
const json = (body: JsonBody, status = 200) =>
  new Response(JSON.stringify(body), { status })

function fakeApi(input: RequestInfo | URL, init?: RequestInit) {
  const url = new URL(String(input))
  if (url.pathname === "/catalog/cards") {
    const data = url.searchParams
      .getAll("cardId")
      .map((id) => cardOf(Number(id.replace("card-", ""))))
    return Promise.resolve(
      json({ data, meta: { total: data.length, page: 1, limit: 100 } })
    )
  }
  if (url.pathname === "/collections/col-1") {
    return Promise.resolve(
      json({
        data: {
          id: "col-1",
          title: "Binder",
          description: "",
          cardCount: 10,
          maxCardCount: 0,
          binder: binder ? layout : null,
        },
      })
    )
  }
  if (url.pathname === "/collections/col-1/binder/pages/1") {
    return Promise.resolve(
      json({
        data: {
          page: 1,
          leaf: 1,
          side: "front",
          layout,
          cardTotal: binder?.cardTotal ?? 0,
          unidentifiedCount: 0,
          slots: [],
        },
      })
    )
  }
  if (url.pathname === "/collections/col-1/binder/placements") {
    // SAFETY: the only POST this fake receives is the placement's.
    const { items } = JSON.parse(String(init?.body)) as {
      items: { cardId: string; quantity: number }[]
    }
    placements.push(items)
    if (placementMode === "error")
      return Promise.resolve(json({ title: "boom", detail: "Try later." }, 503))
    const results = items.map(({ cardId, quantity }) => {
      const placed = Math.min(quantity, layout.capacity - binder!.cardTotal)
      const declined = quantity - placed
      binder!.cardTotal += placed
      held.set(cardId, (held.get(cardId) ?? 0) + placed)
      return declined > 0
        ? {
            cardId,
            placed,
            declined,
            reason: "not_enough_empty_slots",
            message: "not enough empty Slots",
          }
        : { cardId, placed, declined }
    })
    // The write commits, but the answer never arrives.
    if (placementMode === "lost")
      return Promise.reject(new TypeError("offline"))
    return Promise.resolve(json({ data: results }))
  }
  if (url.pathname === "/collections/col-1/entries") {
    if (init?.method === "PATCH") {
      // SAFETY: the only PATCH body this fake receives is the bulk update's.
      const { items } = JSON.parse(String(init.body)) as {
        items: { cardId: string; quantity: number }[]
      }
      bulks.push(items)
      if (bulkMode === "error")
        return Promise.resolve(
          json({ title: "boom", detail: "Try later." }, 503)
        )
      const results = items.map(({ cardId, quantity }) => {
        const reason = declines.get(cardId)
        if (reason)
          return {
            cardId,
            quantity: held.get(cardId) ?? 0,
            status: "declined",
            reason,
            message: `Declined: ${reason}`,
          }
        held.set(cardId, quantity)
        return { cardId, quantity, status: "applied" }
      })
      // The write commits, but the answer never arrives.
      if (bulkMode === "lost") return Promise.reject(new TypeError("offline"))
      return Promise.resolve(json({ data: results }))
    }
    const ids = url.searchParams.getAll("cardId")
    const data = ids
      .filter((id) => (held.get(id) ?? 0) > 0)
      .map((id) => ({
        card: cardOf(Number(id.replace("card-", ""))),
        quantity: held.get(id),
      }))
    return Promise.resolve(
      json({ data, meta: { total: data.length, page: 1, limit: 100 } })
    )
  }
  return Promise.resolve(json({ title: "unexpected" }, 500))
}

const frames: FrameSource = {
  camera: "unavailable",
  videoRef: () => {},
  captureCamera: async () => new Blob(),
  fromFile: async () => new Blob(),
  captureFrame: async () => new Blob(),
  frameFromFile: async () => new Blob(),
}

const seed = (scans: ResolvedScan[]) => saveDraft("user-1", "col-1", scans)
const scan = (n: number, quantity = 1): ResolvedScan => ({
  cardId: `card-${n}`,
  quantity,
  candidateIds: [],
})

const added = vi.fn()

function renderScreen(
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
) {
  return render(
    <QueryClientProvider client={queryClient}>
      <ScanScreen
        userId="user-1"
        collectionId="col-1"
        source={frames}
        onAdded={added}
      />
    </QueryClientProvider>
  )
}

// Opens the Review step from the sheet, once the seeded Scans have restored.
async function openReview(queryClient?: QueryClient) {
  renderScreen(queryClient)
  await waitFor(() =>
    expect(
      screen
        .getByRole("button", { name: "Review and add" })
        .hasAttribute("disabled")
    ).toBe(false)
  )
  await userEvent.click(screen.getByRole("button", { name: "Review and add" }))
  return screen.findByRole("heading", { name: "Review and add" })
}

// GET requests the fake has answered for a path, so a test can see a refetch.
const readsOf = (path: string) =>
  vi
    .mocked(fetch)
    .mock.calls.filter(
      ([input, init]) =>
        (init?.method ?? "GET") === "GET" && String(input).includes(path)
    ).length

const reviewRow = async (name: string) => {
  const row = (await screen.findByText(name)).closest("li")
  if (!row) throw new Error(`no row for ${name}`)
  return row
}

beforeEach(() => {
  held = new Map()
  declines = new Map()
  bulkMode = "ok"
  bulks = []
  binder = null
  placements = []
  placementMode = "ok"
  added.mockClear()
  vi.stubGlobal("fetch", vi.fn(fakeApi))
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
  URL.createObjectURL = vi.fn(() => "blob:photo")
  URL.revokeObjectURL = vi.fn()
})
afterEach(() => {
  cleanup()
  clerkAuth.publish(null)
  setOnAuthLost(null)
  setTokenGetter(null)
  rearmAuthLost()
  localStorage.clear()
  vi.unstubAllGlobals()
})

describe("the review rows", () => {
  it("keeps errors with their photographed Scan when another Scan is removed", async () => {
    await seed([scan(1), scan(2, 0)])
    renderScreen()
    await screen.findByRole("button", { name: "Raise quantity of Card 1" })
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    await screen.findByRole("button", { name: "Raise quantity of Card 2" })
    await userEvent.click(screen.getByRole("button", { name: "Remove Card 1" }))
    const raise = await screen.findByRole("button", {
      name: "Raise quantity of Card 2",
    })
    const row = within(raise.closest("li")!)
    expect((await row.findByRole("alert")).textContent).toContain(
      "Enter a whole quantity"
    )
    await userEvent.click(raise)
    await waitFor(() => expect(row.queryByRole("alert")).toBeNull())
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: "Add to Collection" })
    )
    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks).toEqual([[{ cardId: "card-2", quantity: 1 }]])
  })

  it("checks an untouched collapsed Scan on review and lets the user correct it", async () => {
    await seed([scan(1), scan(2, 0)])
    renderScreen()
    await screen.findByRole("button", { name: "Raise quantity of Card 1" })
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    expect(screen.queryByRole("heading", { name: "Review and add" })).toBeNull()
    const raise = await screen.findByRole("button", {
      name: "Raise quantity of Card 2",
    })
    const row = within(raise.closest("li")!)
    expect((await row.findByRole("alert")).textContent).toContain(
      "Enter a whole quantity"
    )
    expect(document.activeElement?.getAttribute("aria-invalid")).toBe("true")
    await userEvent.click(raise)
    await waitFor(() => expect(row.queryByRole("alert")).toBeNull())
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: "Add to Collection" })
    )
    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks).toEqual([
      [
        { cardId: "card-1", quantity: 1 },
        { cardId: "card-2", quantity: 1 },
      ],
    ])
  })

  it("shows a quantity error on blur, clears it during correction, and submits the corrected copies", async () => {
    await seed([scan(1, 2147483647)])
    renderScreen()
    const raise = await screen.findByRole("button", {
      name: "Raise quantity of Card 1",
    })
    const row = within(raise.closest("li")!)
    await userEvent.click(raise)
    expect(row.queryByRole("alert")).toBeNull()
    await userEvent.tab()
    const error = await row.findByRole("alert")
    expect(error.textContent).toContain(
      "Enter a whole quantity from 1 to 2,147,483,647."
    )
    const lower = screen.getByRole("button", {
      name: "Lower quantity of Card 1",
    })
    expect(lower.getAttribute("aria-invalid")).toBe("true")
    expect(lower.getAttribute("aria-describedby")).toBe(error.id)
    await userEvent.click(lower)
    await waitFor(() => expect(row.queryByRole("alert")).toBeNull())
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: "Add to Collection" })
    )
    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks).toEqual([[{ cardId: "card-1", quantity: 2147483647 }]])
  })

  it("shows one row per Card, with its Scans' quantities added together", async () => {
    await seed([scan(1), scan(1), scan(2, 3)])
    held.set("card-1", 4)
    await openReview()

    const row = await reviewRow("Card 1")
    expect(within(row).getByText("+2")).toBeTruthy()
    expect(await within(row).findByText("Holds 4")).toBeTruthy()
    expect(screen.getAllByRole("listitem")).toHaveLength(2)
  })

  it("does not let the quantities or the rows change here", async () => {
    await seed([scan(1)])
    await openReview()

    expect(screen.queryByRole("button", { name: /Raise quantity/ })).toBeNull()
    expect(screen.queryByRole("button", { name: /Remove/ })).toBeNull()
  })
})

describe("a decline reason that is out of date", () => {
  it("goes once the declined Card's Scan is edited", async () => {
    await seed([scan(1), scan(2)])
    declines.set("card-2", "capacity_exceeded")
    await openReview()
    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )
    expect(
      await screen.findByText("Not added: Declined: capacity_exceeded")
    ).toBeTruthy()

    await userEvent.click(
      screen.getByRole("button", { name: "Back to scanning" })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: /^Draft \(/ })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: "Raise quantity of Card 2" })
    )
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )

    const row = await reviewRow("Card 2")
    expect(within(row).getByText("+2")).toBeTruthy()
    expect(screen.queryByText(/Not added/)).toBeNull()
  })
})

describe("adding to the Collection", () => {
  it("rejects an out-of-range absolute target without a write and preserves a correction path", async () => {
    held.set("card-1", 1)
    await seed([scan(1, 2147483647)])
    await openReview()
    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )
    expect((await screen.findByRole("alert")).textContent).toContain(
      "Lower the quantity"
    )
    expect(bulks).toEqual([])
    expect(await loadDraft("user-1", "col-1")).toEqual([scan(1, 2147483647)])
    await userEvent.click(
      screen.getByRole("button", { name: "Back to scanning" })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: "Lower quantity of Card 1" })
    )
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: "Add to Collection" })
    )
    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks).toEqual([[{ cardId: "card-1", quantity: 2147483647 }]])
  })

  it("sends absolute targets, held plus added, and returns to the Collection when all is applied", async () => {
    await seed([scan(1), scan(1), scan(2, 3)])
    held.set("card-1", 4)
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks[0]).toEqual(
      expect.arrayContaining([
        { cardId: "card-1", quantity: 6 },
        { cardId: "card-2", quantity: 3 },
      ])
    )
    expect(await loadDraft("user-1", "col-1")).toEqual([])
  })

  it("keeps a declined Card's Scans with the reason, and stays on the Review step", async () => {
    await seed([scan(1), scan(2)])
    declines.set("card-2", "capacity_exceeded")
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    const declined = await reviewRow("Card 2")
    expect(
      await within(declined).findByText(
        "Not added: Declined: capacity_exceeded"
      )
    ).toBeTruthy()
    expect(screen.queryByText("Card 1")).toBeNull()
    expect(added).not.toHaveBeenCalled()
    expect(await loadDraft("user-1", "col-1")).toEqual([scan(2)])
  })

  it.each(["success after switch", "rejection after logout"])(
    "ignores a stale quantity read: %s",
    async (outcome) => {
      const publish = (id: string) =>
        clerkAuth.publish({
          session: { id, getToken: async () => id },
          addListener: () => () => {},
          signOut: async () => {},
        })
      publish("one")
      setTokenGetter(clerkAuth.getToken, clerkAuth.currentSessionId)
      await seed([scan(1, 2)])
      held.set("card-1", 4)
      const client = new QueryClient()
      await openReview(client)
      await screen.findByText("Holds 4")
      let resolve!: (response: Response) => void
      let reject!: (error: Error) => void
      vi.mocked(fetch).mockImplementationOnce(
        () =>
          new Promise<Response>((accept, fail) => {
            resolve = accept
            reject = fail
          })
      )
      await userEvent.click(
        screen.getByRole("button", { name: "Add to Collection" })
      )
      await waitFor(() => expect(readsOf("/entries?")).toBe(2))
      if (outcome === "success after switch") publish("two")
      else clerkAuth.publish(null)
      resetCache(client)
      if (outcome === "success after switch")
        resolve(json({ data: [{ card: cardOf(1), quantity: 4 }] }))
      else reject(new TypeError("offline"))

      await waitFor(() => expect(screen.queryByText("Adding…")).toBeNull())
      expect(bulks).toEqual([])
      expect(screen.queryByRole("alert")).toBeNull()
      expect(
        screen.getByRole("button", { name: "Add to Collection" })
      ).toHaveProperty("disabled", false)
      expect(await loadDraft("user-1", "col-1")).toEqual([scan(1, 2)])
    }
  )

  it("leaves expiry during the fresh quantity read to sign-out", async () => {
    await seed([scan(1, 2)])
    held.set("card-1", 4)
    const client = new QueryClient()
    await openReview(client)
    await screen.findByText("Holds 4")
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
        attemptedPath: () => "/collections/col-1/scan",
        redirectToLogin: vi.fn(),
      })
    )
    vi.mocked(fetch).mockImplementation((input, init) =>
      String(input).includes("/entries?") && init?.method === "GET"
        ? Promise.resolve(json({ detail: "Expired" }, 401))
        : fakeApi(input, init)
    )
    try {
      await userEvent.click(
        screen.getByRole("button", { name: "Add to Collection" })
      )
      await waitFor(() =>
        expect(notice).toHaveBeenCalledWith(SESSION_EXPIRED_MESSAGE)
      )
      expect(
        await screen.findByRole("button", { name: "Add to Collection" })
      ).toHaveProperty("disabled", false)
      expect(notice).toHaveBeenCalledOnce()
      expect(screen.queryByRole("alert")).toBeNull()
      expect(bulks).toEqual([])
      expect(await loadDraft("user-1", "col-1")).toEqual([scan(1, 2)])
    } finally {
      finish()
      notice.mockRestore()
    }
  })

  it.each([401, 503, "offline"] as const)(
    "reports a fresh quantity read failure locally without a session (%s)",
    async (failure) => {
      await seed([scan(1)])
      held.set("card-1", 4)
      await openReview()
      await screen.findByText("Holds 4")
      if (failure === "offline")
        vi.mocked(fetch).mockRejectedValueOnce(new TypeError("offline"))
      else vi.mocked(fetch).mockResolvedValueOnce(json({}, failure))

      await userEvent.click(
        screen.getByRole("button", { name: "Add to Collection" })
      )
      expect((await screen.findByRole("alert")).textContent).toContain(
        failure === "offline"
          ? "Could not reach the server"
          : "Could not read the Collection's quantities"
      )
      expect(bulks).toEqual([])
    }
  )

  it("keeps the draft and says so when the request fails", async () => {
    await seed([scan(1)])
    bulkMode = "error"
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    expect(await screen.findByRole("alert")).toBeTruthy()
    expect(screen.getByText(/Your draft is unchanged/)).toBeTruthy()
    expect(added).not.toHaveBeenCalled()
    expect(await loadDraft("user-1", "col-1")).toEqual([scan(1)])
  })

  it("does not add twice when the answer to a commit is lost", async () => {
    await seed([scan(1, 2)])
    bulkMode = "lost"
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )
    await screen.findByRole("alert")
    bulkMode = "ok"
    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks[0]).toEqual([{ cardId: "card-1", quantity: 2 }])
    expect(bulks[1]).toEqual([{ cardId: "card-1", quantity: 2 }])
    expect(held.get("card-1")).toBe(2)
  })
})

describe("marked Scans", () => {
  it("requires a missing choice on submit and clears the error when the Scan is marked", async () => {
    await seed([{ quantity: 1, candidateIds: [] }])
    renderScreen()
    await screen.findByRole("button", { name: "Change card for scan" })
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    const choice = screen.getByRole("button", { name: "Change card for scan" })
    const row = within(choice.closest("li")!)
    const error = await row.findByRole("alert")
    expect(error.textContent).toContain(
      "Choose a card or use a mark from the card menu."
    )
    expect(choice.getAttribute("aria-describedby")).toBe(error.id)
    await userEvent.click(choice)
    await userEvent.click(
      await screen.findByRole("menuitemcheckbox", {
        name: "No card in the photo",
      })
    )
    await waitFor(() => expect(row.queryByRole("alert")).toBeNull())
    await userEvent.click(
      screen.getByRole("button", { name: "Review and add" })
    )
    await userEvent.click(
      await screen.findByRole("button", { name: "Add to Collection" })
    )
    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks).toEqual([])
    expect(await loadDraft("user-1", "col-1")).toEqual([])
  })

  it("sets marked Scans aside: they add nothing, and the summary says how many", async () => {
    await seed([
      scan(1),
      { cardId: "card-2", quantity: 3, candidateIds: [], mark: "unidentified" },
      { quantity: 1, candidateIds: [], mark: "empty" },
    ])
    await openReview()

    expect(screen.getByText(/2 Scans are set aside/)).toBeTruthy()
    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks).toEqual([[{ cardId: "card-1", quantity: 1 }]])
    expect(await loadDraft("user-1", "col-1")).toEqual([])
  })

  it("confirms a draft of only marked Scans without writing any quantity", async () => {
    await seed([{ quantity: 1, candidateIds: [], mark: "empty" }])
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(bulks).toEqual([])
    expect(placements).toEqual([])
    expect(await loadDraft("user-1", "col-1")).toEqual([])
  })

  it("clears a draft of only marked Scans from the expanded sheet", async () => {
    await seed([{ quantity: 1, candidateIds: [], mark: "empty" }])
    renderScreen()
    await userEvent.click(
      await screen.findByRole("button", { name: /^Draft \(/ })
    )

    await userEvent.click(screen.getByRole("button", { name: "Discard draft" }))

    await waitFor(() =>
      expect(screen.getByText("Scanned cards will appear here.")).toBeTruthy()
    )
    expect(await loadDraft("user-1", "col-1")).toEqual([])
  })

  it("keeps the marked Scans when the commit fails", async () => {
    await seed([scan(1), { quantity: 1, candidateIds: [], mark: "empty" }])
    await openReview()
    bulkMode = "error"

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    await screen.findByRole("alert")
    expect(added).not.toHaveBeenCalled()
    const saved = await loadDraft("user-1", "col-1")
    expect(saved.map((s) => s.mark)).toEqual([undefined, "empty"])
  })

  it("shows a marked Scan's mark after a reload", async () => {
    await seed([
      { cardId: "card-2", quantity: 1, candidateIds: [], mark: "unidentified" },
    ])
    renderScreen()
    await userEvent.click(
      await screen.findByRole("button", { name: /^Draft \(/ })
    )

    const row = await reviewRow("Card 2")
    expect(
      within(row).getByText("Marked: a card, but none of these")
    ).toBeTruthy()
  })
})

describe("adding to a binder", () => {
  beforeEach(() => {
    binder = { cardTotal: 0 }
  })

  it("keeps refused copies without reporting or refreshing on handled expiry", async () => {
    await seed([scan(1, 2)])
    await openReview()
    await screen.findByText("Empty Slots: 10 of 10")
    const expired = vi.fn()
    setTokenGetter(async ({ skipCache } = {}) => ({
      token: skipCache ? "fresh" : "old",
      sessionId: "one",
    }))
    setOnAuthLost(expired)
    vi.mocked(fetch).mockImplementation((input, init) =>
      String(input).endsWith("/placements")
        ? Promise.resolve(json({ detail: "Expired" }, 401))
        : fakeApi(input, init)
    )
    const reads = readsOf("/binder/pages/1")
    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )
    await waitFor(() => expect(expired).toHaveBeenCalledOnce())
    await screen.findByRole("button", { name: "Add to Collection" })
    expect(screen.queryByRole("alert")).toBeNull()
    expect(readsOf("/binder/pages/1")).toBe(reads)
    expect(await loadDraft("user-1", "col-1")).toEqual([scan(1, 2)])
  })

  it("places each copy in an empty Slot, one line per Card, and returns to the Collection", async () => {
    await seed([scan(1), scan(1), scan(2, 3)])
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    expect(placements).toEqual([
      [
        { cardId: "card-1", quantity: 2 },
        { cardId: "card-2", quantity: 3 },
      ],
    ])
    expect(bulks).toEqual([])
    expect(await loadDraft("user-1", "col-1")).toEqual([])
  })

  it("keeps the copies that found no empty Slot, with the reason, and removes the placed ones", async () => {
    binder = { cardTotal: 8 }
    await seed([scan(1), scan(2, 2)])
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    const declined = await reviewRow("Card 2")
    expect(
      await within(declined).findByText("Not added: not enough empty Slots")
    ).toBeTruthy()
    expect(within(declined).getByText("+1")).toBeTruthy()
    expect(within(declined).getByText("binder view")).toBeTruthy()
    expect(screen.queryByText("Card 1")).toBeNull()
    expect(added).not.toHaveBeenCalled()
    expect(await loadDraft("user-1", "col-1")).toEqual([scan(2, 1)])
  })

  it("shows the binder's empty Slots instead of the Collection's limit", async () => {
    binder = { cardTotal: 8 }
    await seed([scan(1)])
    await openReview()

    expect(await screen.findByText("Empty Slots: 2 of 10")).toBeTruthy()
    expect(screen.queryByText(/Collection total/)).toBeNull()
  })

  it("refetches the binder Page and the entries, and invalidates Master Inventory, after a placement", async () => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const inventory = getListMasterInventoryQueryKey()
    queryClient.setQueryData(inventory, { status: 200, data: { data: [] } })
    await seed([scan(1)])
    await openReview(queryClient)
    const before = {
      page: readsOf("/binder/pages/1"),
      entries: readsOf("/collections/col-1/entries"),
    }

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    await waitFor(() => expect(added).toHaveBeenCalledOnce())
    await waitFor(() =>
      expect(readsOf("/binder/pages/1")).toBeGreaterThan(before.page)
    )
    expect(readsOf("/collections/col-1/entries")).toBeGreaterThan(
      before.entries
    )
    expect(queryClient.getQueryState(inventory)?.isInvalidated).toBe(true)
  })

  it("says the add could not be confirmed when the answer is lost, keeps the draft, and shows the Slots the binder now has", async () => {
    await seed([scan(1, 2)])
    placementMode = "lost"
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    expect(await screen.findByRole("alert")).toBeTruthy()
    expect(screen.getByText(/could not be confirmed/)).toBeTruthy()
    expect(
      screen.getByText(/Check the binder before adding again/)
    ).toBeTruthy()
    expect(await screen.findByText("Empty Slots: 8 of 10")).toBeTruthy()
    expect(added).not.toHaveBeenCalled()
    expect(await loadDraft("user-1", "col-1")).toEqual([scan(1, 2)])
  })

  it("says nothing was added when the server refuses the placement", async () => {
    await seed([scan(1, 2)])
    placementMode = "error"
    await openReview()

    await userEvent.click(
      screen.getByRole("button", { name: "Add to Collection" })
    )

    expect(await screen.findByRole("alert")).toBeTruthy()
    expect(screen.getByText(/Your draft is unchanged/)).toBeTruthy()
    expect(screen.queryByText(/could not be confirmed/)).toBeNull()
    expect(await screen.findByText("Empty Slots: 10 of 10")).toBeTruthy()
    expect(added).not.toHaveBeenCalled()
    expect(await loadDraft("user-1", "col-1")).toEqual([scan(1, 2)])
  })
})
