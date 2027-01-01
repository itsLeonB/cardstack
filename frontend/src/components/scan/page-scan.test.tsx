import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { rearmAuthLost, setOnAuthLost, setTokenGetter } from "@/lib/http"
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
  createBrowserHistory,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from "@tanstack/react-router"
import { IDBFactory, IDBKeyRange, IDBObjectStore } from "fake-indexeddb"
import { BinderView } from "@/components/collections/binder-view"

import { Blob as NodeBlob } from "node:buffer"
import { ScanPageFlow } from "./page-scan"
import {
  loadPageReview,
  loadPageReviewRevision,
  advancePageReviewRevision,
  cleanupPageReview,
  loadPageReviewWriteGeneration,
  preparePageReviewConfirmation,
  resolvePageReviewConfirmation,
  savePageInsertion,
  recoverPageInsertion,
  renamePageReview,
  savePageReview,
} from "@/lib/page-review-store"
import type { PendingPageReview } from "@/lib/page-review-store"
import type { PageCell } from "@/lib/use-page-scan"
import type { FrameSource } from "@/lib/frame-source"
import { frameLongSide } from "@/lib/page-cut"
import type { Corners, Grid } from "@/lib/page-cut"
import type {
  BinderPage,
  BinderPageReplaceBody,
  BinderSlot,
  EnvelopeBinderPageReplaceResult,
  CardSummary,
  MatchCandidate,
  EnvelopeMatchResult,
  MatchResult,
  ScanFeedbackRowInput,
  CatalogFacets,
  ExpansionSetFacetOption,
} from "@/generated/models"

// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@/lib/session", () => ({
  useSession: () => ({
    user: { id: "user-1", name: null, email: null },
    isAuthenticated: true,
    isLoading: false,
  }),
}))

// The camera supplies a photo, the canvas returns one JPEG per cell, and fetch supplies API replies.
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
const candidate = (n: number): MatchCandidate => ({
  card: cardOf(n),
  score: 0.9,
})

type Reply =
  { confident: boolean; candidates: MatchCandidate[]; empty?: boolean } | "fail"

// Every match waits until the test answers it, oldest first.
let held: ((response: Response) => void)[] = []
let matchCalls = 0
let matchRequests: string[] = []
// Each Replace Page the flow sends, and the grid indexes the server reports as unknown Cards.
let saves: BinderPageReplaceBody[] = []
let resolutionOutcome: "saved" | "not-saved" = "saved"
let recoveryPage: BinderPage
let unknownIndexes: number[] = []
// The Cards the Reprints lookup can offer, and the lookups the flow sends.
let reprintPool: CardSummary[] = []
let reprintCalls: string[] = []
let reprintFailures = 0
let feedbackBodies: { rows: ScanFeedbackRowInput[] }[] = []
let feedbackMode: "ok" | "fail" | "hang" = "ok"
let uploadRequests: number[] = []
let photoPuts: Blob[] = []
let putMode: "ok" | "refused" = "ok"
// The Expansion Sets the Collection holds, which the shortcut fills in.
let collectionSets: ExpansionSetFacetOption[] = []

type Body =
  | { data: MatchResult }
  | EnvelopeBinderPageReplaceResult
  | { data: BinderPage }
  | {
      data: {
        outcome: "saved" | "not-saved"
        result?: EnvelopeBinderPageReplaceResult["data"]
      }
    }
  | { data: { cards: CardSummary[]; hasMore: boolean } }
  | { data: { uploads: { key: string; url: string; expiresAt: string }[] } }
  | { data: CatalogFacets }
  | { title: string }
const json = (body: Body, status = 200) =>
  new Response(JSON.stringify(body), { status })

// The 2 by 2 test Page: grid index 1 is row 1, column 2.
function savedPage(
  body: BinderPageReplaceBody
): EnvelopeBinderPageReplaceResult {
  const slots = (body.slots ?? []).map((slot, index) => {
    const unknown = unknownIndexes.includes(index)
    return {
      row: Math.floor(index / 2) + 1,
      column: (index % 2) + 1,
      state: unknown ? "unidentified" : slot.state,
      ...(unknown && { reason: "unknown_card" }),
    }
  })
  return { data: { slots } }
}

function fakeApi(input: RequestInfo | URL, init?: RequestInit) {
  const url = new URL(String(input))
  if (url.pathname.endsWith("/resolve") && init?.method === "POST")
    return Promise.resolve(
      json({
        data: {
          outcome: resolutionOutcome,
          ...(resolutionOutcome === "saved" && {
            result: savedPage(saves.at(-1) ?? { slots: [] }).data,
          }),
        },
      })
    )
  if (
    url.pathname === "/collections/col-1/binder/pages/1" &&
    init?.method === "GET"
  )
    return Promise.resolve(json({ data: recoveryPage }))
  if (url.pathname === "/scan/match") {
    matchCalls++
    matchRequests.push(url.search)
    return new Promise<Response>((resolve) => held.push(resolve))
  }
  if (
    /^\/collections\/col-1\/binder\/pages\/\d+$/.test(url.pathname) &&
    init?.method === "PUT"
  ) {
    const body: BinderPageReplaceBody = JSON.parse(String(init.body))
    saves.push(body)
    return Promise.resolve(json(savedPage(body)))
  }
  if (url.pathname === "/catalog/facets") {
    return Promise.resolve(
      json({
        data: {
          expansionSets: [
            {
              id: "set-2",
              code: "MA5",
              name: "Mega Evolution",
              imageUrl: "",
              available: true,
            },
          ],
          rarities: [
            { id: "r-1", code: "RR", name: "Double Rare", available: true },
          ],
          categories: [],
          tags: [],
        },
      })
    )
  }
  if (url.pathname === "/collections/col-1/facets") {
    return Promise.resolve(
      json({
        data: {
          expansionSets: collectionSets,
          rarities: [],
          categories: [],
          tags: [],
        },
      })
    )
  }
  if (url.pathname === "/scan/reprints") {
    reprintCalls.push(url.search)
    if (reprintFailures > 0) {
      reprintFailures--
      return Promise.resolve(json({ title: "boom" }, 500))
    }
    // Like the API: the sent ids are left out, then five a page from the offset.
    const sent = new Set(url.searchParams.getAll("cardIds"))
    const offset = Number(url.searchParams.get("offset") ?? 0)
    const pool = reprintPool.filter((card) => !sent.has(card.id))
    return Promise.resolve(
      json({
        data: {
          cards: pool.slice(offset, offset + 5),
          hasMore: offset + 5 < pool.length,
        },
      })
    )
  }
  if (url.pathname === "/scan/photo-uploads") {
    // SAFETY: the only POST to this path is the upload-address request, whose body is { count }.
    const { count } = JSON.parse(String(init?.body)) as { count: number }
    uploadRequests.push(count)
    const n = uploadRequests.length
    return Promise.resolve(
      json({
        data: {
          uploads: Array.from({ length: count }, (_, i) => ({
            key: `profile-1/photo-${n}-${i}`,
            url: `https://photos.test/${n}/${i}`,
            expiresAt: "2026-10-21T00:05:00Z",
          })),
        },
      })
    )
  }
  if (url.pathname === "/scan/feedback") {
    // SAFETY: the only POST to this path is a feedback batch.
    feedbackBodies.push(
      JSON.parse(String(init?.body)) as { rows: ScanFeedbackRowInput[] }
    )
    if (feedbackMode === "hang") return new Promise<Response>(() => {})
    return Promise.resolve(
      feedbackMode === "fail"
        ? json({ title: "boom" }, 500)
        : new Response(null, { status: 204 })
    )
  }
  // The presigned PUT goes to the bucket, not the API.
  if (url.host === "photos.test") {
    // SAFETY: the bucket PUT always carries the photo as a Blob, the body putPhoto sends.
    photoPuts.push(init?.body as Blob)
    return Promise.resolve(
      new Response(null, { status: putMode === "refused" ? 403 : 200 })
    )
  }
  return Promise.resolve(json({ title: "unexpected" }, 500))
}

/** Answers the held match at `index`, for the cases where a match does not answer oldest first. */
function answerAt(index: number, reply: Reply) {
  const [resolve] = held.splice(index, 1)
  resolve(
    reply === "fail"
      ? json({ title: "boom" }, 503)
      : json({ data: { empty: false, ...reply } })
  )
}

/** Answers the oldest held match. */
function answer(reply: Reply) {
  answerAt(0, reply)
}

const emptySlot = (row: number, column: number) =>
  // SAFETY: an empty Slot has no card, and the screen reads `card` only for a Slot in the card state.
  ({ row, column, state: "empty" }) as BinderSlot

const page: BinderPage = {
  version: "logical-page-1-grid-2x2",
  page: 1,
  leaf: 1,
  side: "front",
  layout: { rows: 2, columns: 2, leafCount: 1, capacity: 4 },
  cardTotal: 0,
  unidentifiedCount: 0,
  slots: [emptySlot(1, 1), emptySlot(1, 2), emptySlot(2, 1), emptySlot(2, 2)],
}

const jpeg = () => new Blob(["jpeg"], { type: "image/jpeg" })
function source(overrides: Partial<FrameSource> = {}): FrameSource {
  return {
    camera: "unavailable",
    videoRef: () => {},
    captureCamera: async () => jpeg(),
    fromFile: async () => jpeg(),
    captureFrame: async () => jpeg(),
    frameFromFile: async () => jpeg(),
    ...overrides,
  }
}

type CutPhoto = (frame: Blob, corners: Corners, grid: Grid) => Promise<Blob[]>

// One JPEG per cell, row by row, so each cell's photo is distinct.
const cut = vi.fn<CutPhoto>(async (_frame, _corners, grid) =>
  Array.from(
    { length: grid.rows * grid.columns },
    (_, i) => new Blob([`cell-${i}`], { type: "image/jpeg" })
  )
)

// The flow sits on a route, as it does in the app, so the leave blocker has a router to guard.
function renderFlow(
  frames = source(),
  cutPhoto: CutPhoto = cut,
  onClose = vi.fn(),
  current = page,
  history = createMemoryHistory({ initialEntries: ["/"] }),
  resume?: PendingPageReview,
  writeGeneration?: string
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const root = createRootRoute()
  const flow = createRoute({
    getParentRoute: () => root,
    path: "/",
    component: () => (
      <ScanPageFlow
        collectionId="col-1"
        page={current}
        resume={resume}
        writeGeneration={writeGeneration}
        userId="user-1"
        source={frames}
        cut={cutPhoto}
        onClose={onClose}
      />
    ),
  })
  const elsewhere = createRoute({
    getParentRoute: () => root,
    path: "/elsewhere",
    component: () => <p>Somewhere else</p>,
  })
  const router = createRouter({
    routeTree: root.addChildren([flow, elsewhere]),
    history,
  })
  const view = render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { ...view, router }
}

/** Picks a photo and cuts it, leaving the review with all four cells matching. */
async function scanPhoto(user: ReturnType<typeof userEvent.setup>) {
  await user.upload(
    await screen.findByLabelText("Choose a photo"),
    new File(["photo"], "page.jpg", { type: "image/jpeg" })
  )
  await user.click(await screen.findByRole("button", { name: "Cut and match" }))
}

/** Answers the first three matches in order, then the fourth once the queue starts it. */
async function answerAll(replies: Reply[]) {
  answer(replies[0])
  await waitFor(() => expect(matchCalls).toBe(4))
  replies.slice(1).forEach(answer)
}

const cell = (row: number, column: number) =>
  screen.getByRole("group", { name: `Row ${row}, column ${column}` })

const confirmButton = () => screen.getByRole("button", { name: "Confirm" })

// A cell's pill: its button named by the cell's position, or null while matching.
const pill = (row: number, column: number) =>
  within(cell(row, column)).queryByRole("button", {
    name: new RegExp(`^Row ${row}, column ${column}:`),
  })

const openMenu = async (
  user: ReturnType<typeof userEvent.setup>,
  row: number,
  column: number
) => {
  await user.click(
    await within(cell(row, column)).findByRole("button", {
      name: new RegExp(`^Row ${row}, column ${column}:`),
    })
  )
  return screen.findByRole("menu")
}

/** Opens a cell's menu and picks the item whose name matches. */
async function pick(
  user: ReturnType<typeof userEvent.setup>,
  row: number,
  column: number,
  name: string | RegExp
) {
  await openMenu(user, row, column)
  await user.click(await screen.findByRole("menuitemradio", { name }))
  await waitFor(() => expect(screen.queryByRole("menu")).toBeNull())
}

// Four cells, each a confident match for its own card.
const fourConfident: Reply[] = [1, 2, 3, 4].map((n) => ({
  confident: true,
  candidates: [candidate(n)],
}))

beforeEach(() => {
  held = []
  matchCalls = 0
  matchRequests = []
  saves = []
  resolutionOutcome = "saved"
  recoveryPage = page
  unknownIndexes = []
  reprintPool = []
  reprintCalls = []
  reprintFailures = 0
  feedbackBodies = []
  feedbackMode = "ok"
  uploadRequests = []
  photoPuts = []
  putMode = "ok"
  collectionSets = []
  cut.mockClear()
  vi.stubGlobal("indexedDB", new IDBFactory())
  localStorage.clear()
  vi.stubGlobal("IDBKeyRange", IDBKeyRange)
  vi.stubGlobal("fetch", vi.fn(fakeApi))
  URL.createObjectURL = vi.fn(() => "blob:photo")
  URL.revokeObjectURL = vi.fn()
})
afterEach(() => {
  cleanup()
  setTokenGetter(null)
  setOnAuthLost(null)
  rearmAuthLost()
  vi.unstubAllGlobals()
})

describe("ScanPageFlow", () => {
  it("cuts the photo into the Page's cells and keeps three matches in flight", async () => {
    const user = userEvent.setup()
    renderFlow()

    await scanPhoto(user)

    await waitFor(() => expect(matchCalls).toBe(3))
    expect(cut.mock.calls[0][2]).toEqual({ rows: 2, columns: 2 })
    expect(cut.mock.calls[0][1][0]).toEqual({ x: 0.15, y: 0.1 })
    answer({ confident: true, candidates: [candidate(1)] })
    await waitFor(() => expect(matchCalls).toBe(4))
  })

  it("nudges a corner from the keyboard before cutting", async () => {
    const user = userEvent.setup()
    renderFlow()
    await user.upload(
      await screen.findByLabelText("Choose a photo"),
      new File(["photo"], "page.jpg", { type: "image/jpeg" })
    )

    const topLeft = await screen.findByRole("button", {
      name: "Top left corner",
    })
    topLeft.focus()
    await user.keyboard("{ArrowLeft}")
    await user.click(screen.getByRole("button", { name: "Cut and match" }))

    await waitFor(() => expect(cut).toHaveBeenCalled())
    expect(cut.mock.calls[0][1][0].x).toBeCloseTo(0.14)
  })

  it("shows each cell's pill: the top candidate, no good candidate, failed, never unsure", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await waitFor(() => expect(matchCalls).toBe(3))
    // While matching the pill has no menu.
    expect(within(cell(1, 1)).getByText("Matching…")).toBeTruthy()
    expect(pill(1, 1)).toBeNull()

    await answerAll([
      { confident: true, candidates: [candidate(1)] },
      { confident: false, candidates: [candidate(2), candidate(3)] },
      { confident: false, candidates: [] },
      "fail",
    ])

    // A confident cell shows its Card's name, then set code and local ID.
    const first = await within(cell(1, 1)).findByRole("button", {
      name: /^Row 1, column 1: Card 1, Starter Set 1/,
    })
    expect(first.textContent).toBe("Card 1SCE · #1")
    // An unsure match starts on its top candidate.
    expect(pill(1, 2)?.textContent).toBe("Card 2SCE · #2")
    expect(await within(cell(2, 1)).findByText("Unidentified")).toBeTruthy()
    expect(pill(2, 2)?.textContent).toBe("Couldn't match")
    expect(
      within(cell(2, 2)).getByRole("button", { name: "Retry" })
    ).toBeTruthy()
    expect(document.body.textContent).not.toMatch(/unsure/i)
  })

  it("opens a menu of the candidates and of Empty and Unidentified, one choice marked", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await answerAll([
      { confident: true, candidates: [candidate(1)] },
      { confident: false, candidates: [candidate(2), candidate(3)] },
      { confident: false, candidates: [] },
      "fail",
    ])

    const items = async (row: number, column: number) => {
      const menu = await openMenu(user, row, column)
      const rows = within(menu)
        .getAllByRole("menuitemradio")
        .map((item) => [item.textContent, item.getAttribute("aria-checked")])
      await user.keyboard("{Escape}")
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull())
      return rows
    }
    // A confident cell's menu holds its one candidate, Empty and Unidentified.
    expect(await items(1, 1)).toEqual([
      ["Card 1SCE · #1", "true"],
      ["Empty", "false"],
      ["Unidentified", "false"],
    ])
    expect(await items(1, 2)).toEqual([
      ["Card 2SCE · #2", "true"],
      ["Card 3SCE · #3", "false"],
      ["Empty", "false"],
      ["Unidentified", "false"],
    ])
    // With no candidate, or a failed match, the cell is Unidentified.
    expect(await items(2, 1)).toEqual([
      ["Empty", "false"],
      ["Unidentified", "true"],
    ])
    expect(await items(2, 2)).toEqual([
      ["Empty", "false"],
      ["Unidentified", "true"],
    ])
  })

  it("is a single choice: Empty and Unidentified keep the candidates, a candidate clears them", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await answerAll([
      { confident: false, candidates: [candidate(1), candidate(2)] },
      ...fourConfident.slice(1),
    ])
    const chosen = () => pill(1, 1)?.textContent

    await pick(user, 1, 1, /^Card 2/)
    expect(chosen()).toBe("Card 2SCE · #2")
    await pick(user, 1, 1, "Empty")
    expect(chosen()).toBe("Empty")
    await pick(user, 1, 1, "Unidentified")
    expect(chosen()).toBe("Unidentified")
    // The candidates stay, so picking one restores it and clears the mark.
    await pick(user, 1, 1, /^Card 2/)
    expect(chosen()).toBe("Card 2SCE · #2")
    // Picking the top candidate returns to the matcher's answer.
    await pick(user, 1, 1, /^Card 1/)
    expect(chosen()).toBe("Card 1SCE · #1")
  })

  it("retries a failed cell, which goes back to the queue", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await waitFor(() => expect(matchCalls).toBe(3))
    await answerAll([
      { confident: true, candidates: [candidate(1)] },
      "fail",
      { confident: true, candidates: [candidate(2)] },
      { confident: true, candidates: [candidate(3)] },
    ])

    await user.click(
      await within(cell(1, 2)).findByRole("button", { name: "Retry" })
    )
    await waitFor(() => expect(matchCalls).toBe(5))
    answer({ confident: true, candidates: [candidate(4)] })

    expect(await within(cell(1, 2)).findByText("Card 4")).toBeTruthy()
  })

  it("keeps the photo and says so when the cut fails", async () => {
    const user = userEvent.setup()
    const failing = vi.fn<CutPhoto>(async () => {
      throw new Error("cut failed")
    })
    renderFlow(source(), failing)
    await scanPhoto(user)

    expect(
      await screen.findByText(
        "Could not cut this photo. Move the corners and try again."
      )
    ).toBeTruthy()
    expect(
      screen
        .getByRole("button", { name: "Cut and match" })
        .hasAttribute("disabled")
    ).toBe(false)
  })

  it("keeps Confirm disabled while a cell is still matching", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)

    expect(confirmButton().hasAttribute("disabled")).toBe(true)
    await answerAll(fourConfident)
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
  })

  it("saves each cell as the scan found it, with the menu's choices overriding it", async () => {
    const user = userEvent.setup()
    const onClose = vi.fn()
    renderFlow(source(), cut, onClose)
    await scanPhoto(user)
    await answerAll([
      { confident: true, candidates: [candidate(1)] },
      "fail",
      { confident: false, candidates: [] },
      { confident: false, candidates: [candidate(2), candidate(3)] },
    ])

    await pick(user, 1, 1, "Empty")
    await pick(user, 2, 2, /^Card 3/)
    await user.click(confirmButton())

    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(saves).toEqual([
      {
        expectedVersion: "logical-page-1-grid-2x2",
        operationId: expect.stringMatching(
          /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
        ),
        slots: [
          { state: "empty" },
          { state: "unidentified" },
          { state: "unidentified" },
          { state: "card", cardId: "card-3" },
        ],
      },
    ])
  })

  it("highlights a cell whose state would change the Slot the Page holds", async () => {
    const user = userEvent.setup()
    const holding: BinderPage = {
      ...page,
      cardTotal: 1,
      slots: [
        { row: 1, column: 1, state: "card", card: cardOf(1) },
        emptySlot(1, 2),
        emptySlot(2, 1),
        emptySlot(2, 2),
      ],
    }
    renderFlow(source(), cut, vi.fn(), holding)
    await scanPhoto(user)
    await answerAll([
      { confident: true, candidates: [candidate(1)] },
      "fail",
      { confident: true, candidates: [candidate(3)] },
      { confident: true, candidates: [candidate(4)] },
    ])

    const image = (row: number, column: number) =>
      within(cell(row, column)).getByRole("img")
    await waitFor(() =>
      expect(pill(1, 2)?.getAttribute("aria-label")).toBe(
        "Row 1, column 2: Couldn't match, Unidentified. Changes this Slot"
      )
    )
    expect(image(1, 2).getAttribute("data-changed")).toBe("true")
    expect(pill(1, 1)?.getAttribute("aria-label")).toBe(
      "Row 1, column 1: Card 1, Starter Set 1"
    )
    expect(image(1, 1).getAttribute("data-changed")).toBeNull()
    expect(document.body.textContent).not.toContain("Changes this Slot")
  })

  it("defaults a cell the matcher found empty to Empty, with its menu listing the marks and no candidates", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await answerAll([
      { confident: false, candidates: [], empty: true },
      ...fourConfident.slice(1),
    ])

    expect(await within(cell(1, 1)).findByText("Empty")).toBeTruthy()
    expect(pill(1, 1)?.getAttribute("aria-label")).toBe(
      "Row 1, column 1: Empty"
    )
    const menu = await openMenu(user, 1, 1)
    const rows = within(menu)
      .getAllByRole("menuitemradio")
      .map((item) => [item.textContent, item.getAttribute("aria-checked")])
    expect(rows).toEqual([
      ["Empty", "true"],
      ["Unidentified", "false"],
    ])
    expect(within(menu).queryByText("Candidates")).toBeNull()
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull())

    await user.click(confirmButton())
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].slots?.[0]).toEqual({ state: "empty" })
    await waitFor(async () =>
      expect(
        await loadPageReview({
          userId: "user-1",
          collectionId: "col-1",
          page: 1,
        })
      ).toBeUndefined()
    )
  })

  it("changes an Empty default to Unidentified and back to Empty", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await answerAll([
      { confident: false, candidates: [], empty: true },
      ...fourConfident.slice(1),
    ])
    await waitFor(() => expect(pill(1, 1)?.textContent).toBe("Empty"))

    await pick(user, 1, 1, "Unidentified")
    expect(pill(1, 1)?.textContent).toBe("Unidentified")
    await pick(user, 1, 1, "Empty")
    expect(pill(1, 1)?.textContent).toBe("Empty")
  })

  it("rings an Empty cell over a Slot that holds a Card as a change", async () => {
    const user = userEvent.setup()
    const holding: BinderPage = {
      ...page,
      cardTotal: 1,
      slots: [
        { row: 1, column: 1, state: "card", card: cardOf(1) },
        emptySlot(1, 2),
        emptySlot(2, 1),
        emptySlot(2, 2),
      ],
    }
    renderFlow(source(), cut, vi.fn(), holding)
    await scanPhoto(user)
    await answerAll([
      { confident: false, candidates: [], empty: true },
      ...fourConfident.slice(1),
    ])

    await waitFor(() =>
      expect(pill(1, 1)?.getAttribute("aria-label")).toBe(
        "Row 1, column 1: Empty. Changes this Slot"
      )
    )
    expect(
      within(cell(1, 1)).getByRole("img").getAttribute("data-changed")
    ).toBe("true")
  })

  it("names a Slot the server stored as Unidentified for an unknown Card, then returns", async () => {
    const user = userEvent.setup()
    const onClose = vi.fn()
    unknownIndexes = [1]
    renderFlow(source(), cut, onClose)
    await scanPhoto(user)
    await answerAll(fourConfident)

    await user.click(confirmButton())

    expect(await screen.findByText("Row 1, column 2")).toBeTruthy()
    expect(onClose).not.toHaveBeenCalled()
    await user.click(screen.getByRole("button", { name: "Done" }))
    expect(onClose).toHaveBeenCalled()
  })

  it("keeps Confirm disabled while another cell is still matching, then saves the mark", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await waitFor(() => expect(matchCalls).toBe(3))

    // Cell 1 is answered and marked Empty while the others are still loading.
    answerAt(0, fourConfident[0])
    await waitFor(() => expect(matchCalls).toBe(4))
    await pick(user, 1, 1, "Empty")
    await user.tab()
    screen.getByText("Matching the cells…")
    expect(screen.queryByText(/Review every cell/)).toBeNull()
    expect(confirmButton().hasAttribute("disabled")).toBe(true)

    answerAt(0, fourConfident[1])
    answerAt(0, fourConfident[2])
    answerAt(0, fourConfident[3])
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
    await user.click(confirmButton())
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].slots).toEqual([
      { state: "empty" },
      { state: "card", cardId: "card-2" },
      { state: "card", cardId: "card-3" },
      { state: "card", cardId: "card-4" },
    ])
    await waitFor(async () =>
      expect(
        await loadPageReview({
          userId: "user-1",
          collectionId: "col-1",
          page: 1,
        })
      ).toBeUndefined()
    )
  })

  it("refuses an incomplete Page Review and confirms after cutting the full grid", async () => {
    const user = userEvent.setup()
    cut.mockResolvedValueOnce([new Blob(["cell"], { type: "image/jpeg" })])
    renderFlow()
    await scanPhoto(user)
    await waitFor(() => expect(matchCalls).toBe(1))
    answer({ candidates: [candidate(1)], confident: true })
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
    await user.click(confirmButton())
    expect(
      await screen.findByText(
        "Review every cell in this Page. Adjust the corners and cut the photo again."
      )
    ).toBeTruthy()
    expect(saves).toEqual([])
    await user.click(screen.getByRole("button", { name: "Adjust corners" }))
    await user.click(screen.getByRole("button", { name: "Cut and match" }))
    await waitFor(() => expect(matchCalls).toBe(4))
    answer(fourConfident[0])
    await waitFor(() => expect(matchCalls).toBe(5))
    fourConfident.slice(1).forEach(answer)
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
    await user.click(confirmButton())
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].slots).toHaveLength(4)
  })

  it.each(["blur", "submit"])(
    "validates crossed corners on %s and clears the error during correction",
    async (trigger) => {
      const user = userEvent.setup()
      renderFlow()
      await user.upload(
        await screen.findByLabelText("Choose a photo"),
        new File(["photo"], "page.jpg", { type: "image/jpeg" })
      )
      const topLeft = await screen.findByRole("button", {
        name: "Top left corner",
      })

      // Each Shift arrow moves a corner 0.05; sixteen carry it past the top right corner.
      topLeft.focus()
      for (let i = 0; i < 16; i++)
        await user.keyboard("{Shift>}{ArrowRight}{/Shift}")
      expect(
        screen.queryByText(/Move the corners so they make a four-sided shape/)
      ).toBeNull()
      const submit = screen.getByRole("button", { name: "Cut and match" })
      expect(submit.hasAttribute("disabled")).toBe(false)
      if (trigger === "blur") await user.tab()
      else await user.click(submit)
      const error = await screen.findByText(
        /Move the corners so they make a four-sided shape/
      )
      expect(topLeft.getAttribute("aria-invalid")).toBe("true")
      expect(topLeft.getAttribute("aria-describedby")).toBe(
        error.closest("[role=alert]")?.id
      )
      expect(cut).not.toHaveBeenCalled()
      if (trigger === "submit") expect(document.activeElement).toBe(topLeft)
      topLeft.focus()

      for (let i = 0; i < 16; i++)
        await user.keyboard("{Shift>}{ArrowLeft}{/Shift}")
      await waitFor(() =>
        expect(
          screen
            .getByRole("button", { name: "Cut and match" })
            .hasAttribute("disabled")
        ).toBe(false)
      )
      await waitFor(() =>
        expect(
          screen.queryByText(/Move the corners so they make a four-sided shape/)
        ).toBeNull()
      )
      expect(topLeft.getAttribute("aria-invalid")).toBe("false")
      await user.click(screen.getByRole("button", { name: "Cut and match" }))
      expect(cut).toHaveBeenCalledTimes(1)
    }
  )

  it("ignores matches from a cut that was replaced", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await waitFor(() => expect(matchCalls).toBe(3))

    await user.click(screen.getByRole("button", { name: "Adjust corners" }))
    await user.click(
      await screen.findByRole("button", { name: "Cut and match" })
    )
    await waitFor(() => expect(matchCalls).toBe(6))

    // The first cut's three matches answer now, with a Card the new review must not show.
    answer({ confident: true, candidates: [candidate(9)] })
    answer({ confident: true, candidates: [candidate(9)] })
    answer({ confident: true, candidates: [candidate(9)] })
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(screen.queryByText("Card 9")).toBeNull()
    expect(within(cell(1, 1)).getByText("Matching…")).toBeTruthy()

    answer(fourConfident[0])
    await waitFor(() => expect(matchCalls).toBe(7))
    fourConfident.slice(1).forEach(answer)
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].slots?.map((slot) => slot.cardId)).toEqual([
      "card-1",
      "card-2",
      "card-3",
      "card-4",
    ])
    await waitFor(async () =>
      expect(
        await loadPageReview({
          userId: "user-1",
          collectionId: "col-1",
          page: 1,
        })
      ).toBeUndefined()
    )
  })

  it("drops a match that returns after leaving, and starts no queued cell", async () => {
    const user = userEvent.setup()
    const view = renderFlow()
    await scanPhoto(user)
    await waitFor(() => expect(matchCalls).toBe(3))

    view.unmount()
    answer(fourConfident[0])
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(matchCalls).toBe(3)
  })

  it("asks before a route change while the review has edits", async () => {
    // Without IndexedDB the review is memory-only, so the leave guard is on.
    vi.stubGlobal("indexedDB", undefined)
    const user = userEvent.setup()
    const { router } = renderFlow()
    await scanPhoto(user)
    await answerAll(fourConfident)
    await pick(user, 1, 1, "Empty")

    void router.history.push("/elsewhere")
    expect(await screen.findByText("Leave this review?")).toBeTruthy()
    expect(screen.queryByText("Somewhere else")).toBeNull()

    await user.click(screen.getByRole("button", { name: "Keep editing" }))
    await waitFor(() =>
      expect(screen.queryByText("Leave this review?")).toBeNull()
    )
    expect(screen.getByRole("heading", { name: "Scan Page 1" })).toBeTruthy()

    void router.history.push("/elsewhere")
    await user.click(await screen.findByRole("button", { name: "Leave" }))
    expect(await screen.findByText("Somewhere else")).toBeTruthy()
  })

  it("warns before the tab closes only while the review has edits", async () => {
    // Without IndexedDB the review is memory-only, so the leave guard is on.
    vi.stubGlobal("indexedDB", undefined)
    const user = userEvent.setup()
    // The browser history is the one that listens for the tab closing.
    renderFlow(source(), cut, vi.fn(), page, createBrowserHistory())
    await scanPhoto(user)
    await answerAll(fourConfident)

    const idle = new Event("beforeunload", { cancelable: true })
    window.dispatchEvent(idle)
    expect(idle.defaultPrevented).toBe(false)

    await pick(user, 1, 1, "Empty")
    const edited = new Event("beforeunload", { cancelable: true })
    window.dispatchEvent(edited)
    expect(edited.defaultPrevented).toBe(true)
  })

  it("asks before leaving a review that has edits", async () => {
    // Without IndexedDB the review is memory-only, so the leave guard is on.
    vi.stubGlobal("indexedDB", undefined)
    const user = userEvent.setup()
    const onClose = vi.fn()
    renderFlow(source(), cut, onClose)
    await scanPhoto(user)
    await answerAll(fourConfident)
    await pick(user, 1, 1, "Empty")

    await user.click(screen.getByRole("button", { name: "Back to binder" }))
    expect(await screen.findByText("Leave this review?")).toBeTruthy()
    expect(onClose).not.toHaveBeenCalled()

    await user.click(screen.getByRole("button", { name: "Keep editing" }))
    await waitFor(() =>
      expect(screen.queryByText("Leave this review?")).toBeNull()
    )
    await user.click(screen.getByRole("button", { name: "Back to binder" }))
    await user.click(await screen.findByRole("button", { name: "Leave" }))
    expect(onClose).toHaveBeenCalled()
  })

  it.each(["missing", "open fails"])(
    "submits a memory-only review without randomUUID when IndexedDB is %s",
    async (storage) => {
      vi.stubGlobal("crypto", {
        getRandomValues: crypto.getRandomValues.bind(crypto),
        randomUUID: undefined,
      })
      Object.defineProperty(navigator, "locks", {
        configurable: true,
        value: undefined,
      })
      if (storage === "missing") vi.stubGlobal("indexedDB", undefined)
      else
        vi.spyOn(indexedDB, "open").mockImplementation(() => {
          throw new Error("Storage unavailable")
        })
      const user = userEvent.setup()
      renderFlow()
      await scanPhoto(user)

      expect(
        await screen.findByText(/This review is not being saved/)
      ).toBeTruthy()
      await answerAll(fourConfident)
      await user.click(confirmButton())
      await waitFor(() => expect(saves).toHaveLength(1))
      expect(saves[0].operationId).toMatch(
        /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
      )
    }
  )
})

describe("ScanPageFlow, photo-use notice", () => {
  const notice = "Photos of corrected scans may be used to improve matching."

  it("is absent on the photo and corner steps, before any Correction can be made", async () => {
    const user = userEvent.setup()
    renderFlow()
    expect(screen.queryByText(notice)).toBeNull()

    await user.upload(
      await screen.findByLabelText("Choose a photo"),
      new File(["photo"], "page.jpg", { type: "image/jpeg" })
    )
    await screen.findByRole("button", { name: "Cut and match" })
    expect(screen.queryByText(notice)).toBeNull()
  })

  it("shows on the Page Review, where a cell can end in a Correction", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await answerAll(fourConfident)

    expect(screen.getByText(notice)).toBeTruthy()
  })
})

describe("ScanPageFlow, pending Page Review", () => {
  const key = { userId: "user-1", collectionId: "col-1", page: 1 }
  const reviewOf = (cells: PageCell[]): PendingPageReview => ({
    ...key,
    pageVersion: page.version,
    grid: { rows: 2, columns: 2 },
    cells,
  })
  const matched = (n: number): PageCell => ({
    photo: jpeg(),
    match: { status: "matched", confident: true, candidates: [cardOf(n)] },
    cardId: `card-${n}`,
  })
  const fourMatched = reviewOf([1, 2, 3, 4].map(matched))

  // Opens the flow on a saved review, as the binder does when the user resumes it.
  const resumeFlow = (saved: PendingPageReview, onClose = vi.fn()) =>
    renderFlow(
      source(),
      cut,
      onClose,
      { ...page, page: saved.page },
      createMemoryHistory({ initialEntries: ["/"] }),
      saved
    )

  it("rejects a new scan opened from a Page rendered before a Leaf change", async () => {
    await advancePageReviewRevision(key)
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await answerAll(fourConfident)
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
    await user.click(confirmButton())
    await waitFor(() => expect(confirmButton().closest("[inert]")).toBeNull())

    expect((await screen.findByRole("alert")).textContent).toMatch(
      /moved|recovery/
    )
    expect(saves).toHaveLength(0)
    expect(await loadPageReview(key)).toBeUndefined()
  })

  it("starts a new scan with the rendered Page generation after confirmed cleanup", async () => {
    const saved = {
      ...fourMatched,
      reviewId: "previous-save",
      confirmation: "confirmed" as const,
    }
    await savePageReview(saved)
    await cleanupPageReview(saved)
    const generation = await loadPageReviewWriteGeneration(key)
    expect(generation).toBeDefined()
    const user = userEvent.setup()
    const onClose = vi.fn()
    renderFlow(
      source(),
      cut,
      onClose,
      page,
      createMemoryHistory({ initialEntries: ["/"] }),
      undefined,
      generation
    )
    await scanPhoto(user)
    await answerAll(fourConfident)
    await waitFor(async () =>
      expect((await loadPageReview(key))?.writeGeneration).toBe(generation)
    )
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
    await user.click(confirmButton())
    await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
    expect(saves).toHaveLength(1)
    expect(await loadPageReview(key)).toBeUndefined()
  })

  it("preserves a replacement review when an old cleanup screen retries", async () => {
    const saved = { ...fourMatched, confirmation: "confirmed" as const }
    await savePageReview(saved)
    const user = userEvent.setup()
    const onClose = vi.fn()
    resumeFlow(saved, onClose)
    await screen.findByRole("button", { name: "Retry cleanup" })

    // Another tab completes cleanup and then scans this Page again.
    await cleanupPageReview(saved)
    const revision = await loadPageReviewRevision(key)
    const replacement = {
      ...fourMatched,
      reviewId: "replacement-after-cleanup",
      revision,
      writeGeneration: await loadPageReviewWriteGeneration(key, revision),
    }
    await savePageReview(replacement)
    const before = await loadPageReview(key)
    await user.click(screen.getByRole("button", { name: "Retry cleanup" }))

    await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
    expect(await loadPageReview(key)).toEqual(before)
    expect(saves).toHaveLength(0)
  })

  it("saves the review after the cut, after each match, pick and mark", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells).toHaveLength(4)
    )

    await answerAll(fourConfident)
    await waitFor(async () =>
      expect(
        (await loadPageReview(key))?.cells.every(
          (c) => c.match.status === "matched"
        )
      ).toBe(true)
    )

    await pick(user, 1, 1, "Empty")
    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells[0].mark).toBe("empty")
    )
  })

  it("resumes a saved review, re-running only the cells that had not finished", async () => {
    const saved = reviewOf([
      matched(1),
      { photo: jpeg(), match: { status: "queued" } },
      { photo: jpeg(), match: { status: "loading" } },
      { photo: jpeg(), match: { status: "failed" } },
    ])
    resumeFlow(saved)

    await waitFor(() => expect(matchCalls).toBe(2))
    expect(pill(1, 1)?.textContent).toContain("Card 1")
    expect(
      within(cell(2, 2)).getByRole("button", { name: "Retry" })
    ).toBeTruthy()
    answer(fourConfident[1])
    answer(fourConfident[2])

    await waitFor(() => expect(pill(1, 2)?.textContent).toContain("Card 2"))
    expect(pill(2, 1)?.textContent).toContain("Card 3")
    expect(matchCalls).toBe(2)
  })

  it("keeps an Empty default, and a changed mark, through leaving and resuming", async () => {
    const user = userEvent.setup()
    const view = renderFlow()
    await scanPhoto(user)
    await answerAll([
      { confident: false, candidates: [], empty: true },
      ...fourConfident.slice(1),
    ])
    await pick(user, 1, 2, "Unidentified")
    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells[1].mark).toBe("unidentified")
    )
    view.unmount()

    resumeFlow((await loadPageReview(key))!)
    await screen.findByRole("group", { name: "Row 1, column 1" })
    expect(pill(1, 1)?.textContent).toBe("Empty")
    expect(pill(1, 2)?.textContent).toBe("Unidentified")
    expect(matchCalls).toBe(4)
  })

  it("offers Scan again in place of Adjust corners, which starts from the photo step", async () => {
    const user = userEvent.setup()
    resumeFlow(fourMatched)

    expect(screen.queryByRole("button", { name: "Adjust corners" })).toBeNull()
    await user.click(await screen.findByRole("button", { name: "Scan again" }))

    expect(await screen.findByLabelText("Choose a photo")).toBeTruthy()
    expect(matchCalls).toBe(0)
  })

  it("keeps the review through unmounting and remounting the screen", async () => {
    const user = userEvent.setup()
    const view = renderFlow()
    await scanPhoto(user)
    await answerAll(fourConfident)
    await pick(user, 1, 1, "Empty")
    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells[0].mark).toBe("empty")
    )
    view.unmount()

    resumeFlow((await loadPageReview(key))!)
    expect(await screen.findByText("Check each cell.")).toBeTruthy()
    expect(matchCalls).toBe(4)
    expect(confirmButton().hasAttribute("disabled")).toBe(false)
  })

  it("leaves at once with edits in a saved review, with no dialog", async () => {
    const user = userEvent.setup()
    const { router } = resumeFlow(fourMatched)
    await screen.findByRole("group", { name: "Row 1, column 1" })
    await pick(user, 1, 1, "Empty")
    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells[0].mark).toBe("empty")
    )

    void router.history.push("/elsewhere")
    expect(await screen.findByText("Somewhere else")).toBeTruthy()
    expect(screen.queryByText("Leave this review?")).toBeNull()
  })

  it("holds ownership through Confirm's HTTP request so another view cannot insert", async () => {
    const user = userEvent.setup()
    await savePageReview(fourMatched)
    resumeFlow((await loadPageReview(key))!)
    await screen.findByText("Check each cell.")
    let finish: ((response: Response) => void) | undefined
    let submitted: BinderPageReplaceBody | undefined
    let posts = 0
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (String(input).endsWith("/binder/pages/1")) {
          if (init?.method === "PUT") {
            submitted = JSON.parse(String(init.body))
            return new Promise<Response>((resolve) => {
              finish = resolve
            })
          }
          return Promise.resolve(
            new Response(JSON.stringify({ data: page }), { status: 200 })
          )
        }
        if (
          String(input).endsWith("/binder/pages") &&
          init?.method === "POST"
        ) {
          posts++
          return Promise.resolve(
            new Response(JSON.stringify({ detail: "Try again" }), {
              status: 503,
            })
          )
        }
        return fakeApi(input, init)
      })
    )
    await user.click(confirmButton())
    await waitFor(() => expect(finish).toBeTypeOf("function"))
    const protectedReview = (await loadPageReview(key))!
    expect(protectedReview.confirmation).toBe("saving")
    expect(protectedReview.confirmationAttemptId).toBe(submitted?.operationId)
    expect(protectedReview.confirmationAttemptId).toBeTypeOf("string")
    expect(protectedReview.cells.map((item) => item.cardId)).toEqual([
      "card-1",
      "card-2",
      "card-3",
      "card-4",
    ])
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const binder = render(
      <QueryClientProvider client={client}>
        <BinderView collectionId="col-1" />
      </QueryClientProvider>
    )
    const binderView = within(binder.container)
    const add = await binderView.findByRole("button", {
      name: "Add Page before",
    })
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    await user.click(add)
    await waitFor(() => expect(add.hasAttribute("disabled")).toBe(false))
    expect(posts).toBe(0)
    finish?.(json({ title: "Try again" }, 400))
    await screen.findByText("Could not save this Page.")
    await user.click(add)
    await waitFor(() => expect(posts).toBe(1))
  })

  it("does not bypass a saved review's revision when storage fails after another tab recovers", async () => {
    const user = userEvent.setup()
    await savePageReview(fourMatched)
    resumeFlow((await loadPageReview(key))!)
    await screen.findByText("Check each cell.")
    const insertion = {
      ...key,
      page: 0 as const,
      boundary: 1,
      operationId: "other-tab",
      outcome: "unknown" as const,
    }
    await savePageInsertion(insertion)
    await recoverPageInsertion(insertion, "added")
    vi.spyOn(indexedDB, "open").mockImplementation(() => {
      throw new Error("Storage unavailable")
    })
    await pick(user, 1, 1, "Empty")
    await screen.findByText(/This review is not being saved/)
    await user.click(confirmButton())
    expect(
      await screen.findByText(
        "This review moved or needs recovery. Open it again from the binder."
      )
    ).toBeTruthy()
    expect(saves).toEqual([])
  })

  it("rejects stale autosave and Confirm after recovery, then confirms the reopened review on its new Page", async () => {
    const user = userEvent.setup()
    await savePageReview(fourMatched)
    const onClose = vi.fn()
    const view = renderFlow(
      source(),
      cut,
      onClose,
      page,
      createBrowserHistory(),
      (await loadPageReview(key))!
    )
    await screen.findByText("Check each cell.")
    const insertion = {
      ...key,
      page: 0 as const,
      boundary: 1,
      operationId: "shift",
      outcome: "unknown" as const,
    }
    await savePageInsertion(insertion)
    await recoverPageInsertion(insertion, "added")
    const shifted = await loadPageReview({ ...key, page: 2 })
    await pick(user, 1, 1, "Empty")
    await user.click(confirmButton())
    expect(
      await screen.findByText(
        "This review moved or needs recovery. Open it again from the binder."
      )
    ).toBeTruthy()
    expect(saves).toEqual([])
    expect(await loadPageReview(key)).toBeUndefined()
    expect(await loadPageReview({ ...key, page: 2 })).toEqual(shifted)
    expect(screen.queryByText(/This review is not being saved/)).toBeNull()
    const unload = new Event("beforeunload", { cancelable: true })
    window.dispatchEvent(unload)
    expect(unload.defaultPrevented).toBe(true)
    await user.click(screen.getByRole("button", { name: "Back to binder" }))
    await screen.findByText("Leave this review?")
    expect(onClose).not.toHaveBeenCalled()
    await user.click(screen.getByRole("button", { name: "Keep editing" }))
    void view.router.history.push("/elsewhere")
    await screen.findByText("Leave this review?")
    expect(screen.queryByText("Somewhere else")).toBeNull()
    await user.click(screen.getByRole("button", { name: "Keep editing" }))
    view.unmount()
    const reopenedClose = vi.fn()
    resumeFlow(shifted!, reopenedClose)
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(reopenedClose).toHaveBeenCalled())
    expect(saves).toHaveLength(1)
    expect(
      vi
        .mocked(fetch)
        .mock.calls.some(
          ([url, init]) =>
            String(url).endsWith("/binder/pages/2") && init?.method === "PUT"
        )
    ).toBe(true)
  })

  it.each(["available", "open fails"])(
    "blocks Confirm for known recovery when storage is %s",
    async (storage) => {
      const user = userEvent.setup()
      await savePageReview(fourMatched)
      resumeFlow(fourMatched)
      await screen.findByText("Check each cell.")
      await savePageInsertion({
        ...key,
        page: 0,
        boundary: 1,
        operationId: "pending",
        outcome: "added",
      })
      if (storage === "open fails")
        vi.spyOn(indexedDB, "open").mockImplementation(() => {
          throw new Error("Storage unavailable")
        })
      await user.click(confirmButton())
      expect(
        await screen.findByText(
          "This review moved or needs recovery. Open it again from the binder."
        )
      ).toBeTruthy()
      expect(saves).toEqual([])
      vi.restoreAllMocks()
      expect((await loadPageReview(key))?.cells).toHaveLength(4)
    }
  )

  it.each([
    ["available", "network"],
    ["aborted", "network"],
    ["available", "500"],
    ["available", "503"],
    ["available", "empty200"],
    ["available", "malformed200"],
    ["available", "unexpected2xx"],
    ["available", "conflict409"],
  ] as const)(
    "recovers an uncertain PUT after reload without repeating it: cleanup %s, response %s",
    async (storage, failure) => {
      const user = userEvent.setup()
      await savePageReview(fourMatched)
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
          if (init?.method === "PUT") {
            const body: BinderPageReplaceBody = JSON.parse(String(init.body))
            saves.push(body)
            if (failure === "500" || failure === "503")
              return Promise.resolve(
                json({ title: "Gateway error" }, Number(failure))
              )
            if (failure === "empty200")
              return Promise.resolve(new Response(null, { status: 200 }))
            if (failure === "malformed200")
              return Promise.resolve(
                new Response(JSON.stringify({ data: {} }), { status: 200 })
              )
            if (failure === "unexpected2xx")
              return Promise.resolve(json(savedPage(body), 202))
            if (failure === "conflict409")
              return Promise.resolve(json({ title: "Operation conflict" }, 409))
            return Promise.reject(new TypeError("Connection lost"))
          }
          return fakeApi(input, init)
        })
      )
      const view = resumeFlow(fourMatched)
      await user.click(await screen.findByRole("button", { name: "Confirm" }))
      await screen.findByRole("alert")
      const uncertain = (await loadPageReview(key))!
      expect(uncertain.confirmation).toBe("saving")
      // Later Slot edits do not change this attempt's committed receipt.
      recoveryPage = {
        ...page,
        slots: [
          emptySlot(1, 1),
          emptySlot(1, 2),
          emptySlot(2, 1),
          emptySlot(2, 2),
        ],
      }
      view.unmount()

      const onClose = vi.fn()
      const reopened = resumeFlow(uncertain, onClose)
      expect(
        await screen.findByText(/The server may have saved this Page/)
      ).toBeTruthy()
      const inspect = screen.getByRole("link", {
        name: "Inspect saved binder (new tab)",
      })
      expect(inspect.getAttribute("href")).toBe("/collections/col-1")
      expect(inspect.getAttribute("target")).toBe("_blank")
      expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull()
      const remove = IDBObjectStore.prototype.delete
      const deletion = vi
        .spyOn(IDBObjectStore.prototype, "delete")
        .mockImplementation(function (this: IDBObjectStore, recordKey) {
          const request = remove.call(this, recordKey)
          if (storage === "aborted")
            request.addEventListener(
              "success",
              () => this.transaction.abort(),
              { once: true }
            )
          return request
        })
      await user.click(
        screen.getByRole("button", { name: "Check save result" })
      )
      await waitFor(() =>
        expect(
          vi
            .mocked(fetch)
            .mock.calls.some(
              ([input, init]) =>
                String(input).endsWith(
                  `/binder/pages/1/confirmations/${uncertain.confirmationAttemptId}/resolve`
                ) && init?.method === "POST"
            )
        ).toBe(true)
      )
      if (storage === "aborted") {
        await screen.findByText(
          /Page saved, but its local review still needs cleanup/
        )
        expect(onClose).not.toHaveBeenCalled()
        expect((await loadPageReview(key))?.confirmation).toBe("confirmed")
        expect(saves).toHaveLength(1)
        deletion.mockRestore()
        reopened.unmount()
        resumeFlow((await loadPageReview(key))!, onClose)
        await user.click(
          await screen.findByRole("button", { name: "Retry cleanup" })
        )
      }
      deletion.mockRestore()
      await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
      expect(await loadPageReview(key)).toBeUndefined()
      expect(saves).toHaveLength(1)
    }
  )

  it("edits only after the server fences the failed attempt and the Layout matches", async () => {
    const saved = { ...fourMatched, reviewId: "uncertain-review" }
    await savePageReview(saved)
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "PUT") {
          const body: BinderPageReplaceBody = JSON.parse(String(init.body))
          saves.push(body)
          return Promise.resolve(json({ title: "Gateway error" }, 503))
        }
        return fakeApi(input, init)
      })
    )
    const user = userEvent.setup()
    resumeFlow(saved)
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await screen.findByRole("alert")
    const uncertain = (await loadPageReview(key))!
    expect(uncertain.confirmation).toBe("saving")
    expect(uncertain.confirmationAttemptId).toBe(saves[0].operationId)
    expect(screen.queryByRole("button", { name: /I verified/ })).toBeNull()
    expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull()
    resolutionOutcome = "not-saved"
    vi.stubGlobal("fetch", vi.fn(fakeApi))
    await user.click(
      await screen.findByRole("button", { name: "Check save result" })
    )
    await screen.findByRole("button", { name: "Confirm" })
    expect((await loadPageReview(key))?.confirmation).toBeUndefined()
    expect(saves).toHaveLength(1)
    // A later remote move must not change the server binding of this retry.
    recoveryPage = { ...page, version: "remote-move-after-recovery" }
    await pick(user, 1, 1, "Empty")
    await user.click(confirmButton())
    await waitFor(() => expect(saves).toHaveLength(2))
    expect(saves[1].slots?.[0].state).toBe("empty")
    expect(saves[1].operationId).not.toBe(saves[0].operationId)
    expect(saves[1].expectedVersion).toBe("logical-page-1-grid-2x2")
    await waitFor(async () => expect(await loadPageReview(key)).toBeUndefined())
  })

  it.each(["grid", "version", "legacy", "server-unbound", "missing"])(
    "protects a failed attempt on %s mismatch until the user retires it for a rescan",
    async (mismatch) => {
      const saved = {
        ...fourMatched,
        reviewId: "needs-rescan",
        ...(mismatch === "legacy" && { pageVersion: undefined }),
        confirmationAttemptId: "10000000-0000-4000-8000-000000000001",
        confirmation: "saving" as const,
      }
      await savePageReview(saved)
      const protectedSnapshot = await loadPageReview(key)
      resolutionOutcome = "not-saved"
      recoveryPage =
        mismatch === "grid"
          ? { ...page, layout: { ...page.layout, rows: 1, columns: 4 } }
          : {
              ...page,
              version:
                mismatch === "version"
                  ? "different-page-same-grid"
                  : page.version,
            }
      if (mismatch === "server-unbound")
        vi.stubGlobal(
          "fetch",
          vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
            init?.method === "GET" && String(input).endsWith("/binder/pages/1")
              ? Promise.resolve(
                  new Response(
                    JSON.stringify({
                      data: { ...recoveryPage, version: undefined },
                    }),
                    { status: 200 }
                  )
                )
              : fakeApi(input, init)
          )
        )
      if (mismatch === "missing")
        vi.stubGlobal(
          "fetch",
          vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
            init?.method === "GET" && String(input).endsWith("/binder/pages/1")
              ? Promise.resolve(json({ title: "Page not found" }, 404))
              : fakeApi(input, init)
          )
        )
      const user = userEvent.setup()
      const onClose = vi.fn()
      resumeFlow(saved, onClose)
      await user.click(
        await screen.findByRole("button", { name: "Check save result" })
      )
      const retire = await screen.findByRole("button", {
        name: "Discard review and rescan",
      })
      expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull()
      expect(await loadPageReview(key)).toEqual(protectedSnapshot)
      const readsBeforeRetire = vi
        .mocked(fetch)
        .mock.calls.filter(([, init]) => init?.method === "GET").length
      await user.click(retire)
      await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
      expect(
        vi.mocked(fetch).mock.calls.filter(([, init]) => init?.method === "GET")
      ).toHaveLength(readsBeforeRetire)
      expect(await loadPageReview(key)).toBeUndefined()
      await expect(
        savePageReview({ ...saved, confirmation: undefined })
      ).rejects.toThrow(/moved|recovery/)
      expect(saves).toHaveLength(0)
    }
  )

  it.each(["Confirm", "Check save result", "Layout"])(
    "leaves expiry to auth and keeps the right review after %s",
    async (stage) => {
      const saved =
        stage === "Confirm"
          ? fourMatched
          : {
              ...fourMatched,
              reviewId: "uncertain-review",
              confirmationAttemptId: "10000000-0000-4000-8000-000000000001",
              confirmation: "saving" as const,
            }
      await savePageReview(saved)
      const expired = vi.fn()
      setTokenGetter(async ({ skipCache } = {}) => ({
        token: skipCache ? "fresh" : "old",
        sessionId: "one",
      }))
      setOnAuthLost(expired)
      resolutionOutcome = "not-saved"
      vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
        const refuse =
          stage === "Confirm"
            ? init?.method === "PUT"
            : String(input).endsWith(
                stage === "Layout" ? "/binder/pages/1" : "/resolve"
              )
        return refuse
          ? Promise.resolve(
              Response.json({ detail: "Expired" }, { status: 401 })
            )
          : fakeApi(input, init)
      })
      const user = userEvent.setup()
      resumeFlow(saved)
      const name = stage === "Confirm" ? "Confirm" : "Check save result"
      await user.click(await screen.findByRole("button", { name }))
      await waitFor(() => expect(expired).toHaveBeenCalledTimes(1))
      await waitFor(() =>
        expect(screen.getByRole("button", { name })).toHaveProperty(
          "disabled",
          false
        )
      )
      expect(screen.queryByRole("alert")).toBeNull()
      const review = await loadPageReview(key)
      expect(review).toBeDefined()
      expect(review?.confirmation).toBe(
        stage === "Confirm" ? undefined : "saving"
      )
    }
  )

  it.each(["network", "auth", "unknown", "layout"])(
    "keeps the exact uncertain snapshot protected when resolution fails: %s",
    async (failure) => {
      const saved = {
        ...fourMatched,
        reviewId: "uncertain-review",
        confirmationAttemptId: "10000000-0000-4000-8000-000000000001",
        confirmation: "saving" as const,
      }
      await savePageReview(saved)
      const protectedSnapshot = await loadPageReview(key)
      resolutionOutcome = "not-saved"
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
          if (String(input).endsWith("/resolve")) {
            if (failure === "network")
              return Promise.reject(new TypeError("Connection lost"))
            if (failure === "auth")
              return Promise.resolve(json({ title: "Unauthorized" }, 401))
            if (failure === "unknown")
              return Promise.resolve(
                new Response(JSON.stringify({ data: { outcome: "unknown" } }), {
                  status: 200,
                })
              )
          }
          if (
            failure === "layout" &&
            init?.method === "GET" &&
            String(input).endsWith("/binder/pages/1")
          )
            return Promise.resolve(json({ title: "Unauthorized" }, 401))
          return fakeApi(input, init)
        })
      )
      const user = userEvent.setup()
      resumeFlow(saved)
      await user.click(
        await screen.findByRole("button", { name: "Check save result" })
      )
      expect((await screen.findByRole("alert")).textContent).toMatch(
        /This review stays protected/
      )
      expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull()
      expect(await loadPageReview(key)).toEqual(protectedSnapshot)
      expect(saves).toHaveLength(0)
    }
  )

  it("cannot let an old recovery screen change the next uncertain Confirm", async () => {
    const saved = {
      ...fourMatched,
      reviewId: "first-review",
      confirmationAttemptId: "10000000-0000-4000-8000-000000000001",
      confirmation: "saving" as const,
    }
    await savePageReview(saved)
    const user = userEvent.setup()
    const old = resumeFlow(saved)
    const oldScreen = within(old.container)
    const staleAction = await oldScreen.findByRole("button", {
      name: "Check save result",
    })
    const active = resumeFlow(saved)
    const activeScreen = within(active.container)
    resolutionOutcome = "not-saved"
    await user.click(
      await activeScreen.findByRole("button", { name: "Check save result" })
    )
    const confirm = await activeScreen.findByRole("button", { name: "Confirm" })
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "PUT") {
          const body: BinderPageReplaceBody = JSON.parse(String(init.body))
          saves.push(body)
          return Promise.reject(new TypeError("Connection lost"))
        }
        return fakeApi(input, init)
      })
    )
    await user.click(confirm)
    await activeScreen.findByRole("alert")
    const newer = (await loadPageReview(key))!
    expect(newer.confirmation).toBe("saving")
    expect(newer.confirmationAttemptId).not.toBe(saved.confirmationAttemptId)
    resolutionOutcome = "saved"
    await user.click(staleAction)
    expect((await oldScreen.findByRole("alert")).textContent).toMatch(
      /moved|recovery/
    )
    expect(await loadPageReview(key)).toEqual(newer)
    expect(saves).toHaveLength(1)
  })

  it.each(["legacy", "version", "grid"])(
    "requires a rescan of an editing review with %s mismatch",
    async (mismatch) => {
      const saved = {
        ...fourMatched,
        reviewId: "bound-editing-review",
        ...(mismatch === "legacy" && { pageVersion: undefined }),
        ...(mismatch === "version" && {
          pageVersion: "different-logical-page",
        }),
        ...(mismatch === "grid" && { grid: { rows: 1, columns: 4 } }),
      }
      await savePageReview(saved)
      const before = await loadPageReview(key)
      const user = userEvent.setup()
      const onClose = vi.fn()
      resumeFlow(saved, onClose)
      const retire = await screen.findByRole("button", {
        name: "Discard review and rescan",
      })
      expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull()
      expect(await loadPageReview(key)).toEqual(before)
      await user.click(retire)
      await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
      expect(await loadPageReview(key)).toBeUndefined()
      expect(saves).toHaveLength(0)
    }
  )

  it("shows the receipt's unknown Card warning, not later Page contents, after one uncertain PUT", async () => {
    const user = userEvent.setup()
    await savePageReview(fourMatched)
    unknownIndexes = [1]
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "PUT") {
          const body: BinderPageReplaceBody = JSON.parse(String(init.body))
          saves.push(body)
          return Promise.reject(new TypeError("Receipt lost"))
        }
        return fakeApi(input, init)
      })
    )
    const view = resumeFlow(fourMatched)
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await screen.findByRole("alert")
    const uncertain = (await loadPageReview(key))!
    view.unmount()
    // Current Page contents no longer have the Slot in the receipt.
    recoveryPage = {
      ...page,
      slots: [
        emptySlot(1, 1),
        emptySlot(1, 2),
        emptySlot(2, 1),
        emptySlot(2, 2),
      ],
    }
    const onClose = vi.fn()
    renderFlow(
      source(),
      cut,
      onClose,
      recoveryPage,
      createMemoryHistory({ initialEntries: ["/"] }),
      uncertain
    )
    await user.click(
      await screen.findByRole("button", { name: "Check save result" })
    )
    await screen.findByText(/Saved. The app did not recognise/)
    expect(screen.getByText("Row 1, column 2")).toBeTruthy()
    expect(onClose).not.toHaveBeenCalled()
    expect(await loadPageReview(key)).toBeUndefined()
    expect(saves).toHaveLength(1)
    await user.click(screen.getByRole("button", { name: "Done" }))
    expect(onClose).toHaveBeenCalledOnce()
  })

  it("keeps a legacy saving review blocked without a receipt", async () => {
    const saved = { ...fourMatched, confirmation: "saving" as const }
    await savePageReview(saved)
    const protectedSnapshot = await loadPageReview(key)
    resumeFlow(saved)
    await screen.findByText(/This older review has no save receipt/)
    expect(
      screen.queryByRole("button", {
        name: /Check save result|Confirm|I verified/,
      })
    ).toBeNull()
    expect(await loadPageReview(key)).toEqual(protectedSnapshot)
  })

  it.each(["saved", "not-saved"] as const)(
    "preserves a replacement review when an old screen checks %s",
    async (outcome) => {
      const saved = {
        ...fourMatched,
        reviewId: "old-attempt",
        confirmationAttemptId: "10000000-0000-4000-8000-000000000001",
        confirmation: "saving" as const,
      }
      await savePageReview(saved)
      const user = userEvent.setup()
      const onClose = vi.fn()
      resumeFlow(saved, onClose)
      resolutionOutcome = outcome
      const action = await screen.findByRole("button", {
        name: "Check save result",
      })
      const editing = await resolvePageReviewConfirmation(saved, "not-saved")
      await preparePageReviewConfirmation(
        editing,
        "10000000-0000-4000-8000-000000000002"
      )
      const replacement = await loadPageReview(key)
      await user.click(action)
      expect((await screen.findByRole("alert")).textContent).toMatch(
        /moved|recovery/
      )
      expect(await loadPageReview(key)).toEqual(replacement)
      expect(onClose).not.toHaveBeenCalled()
      expect(saves).toHaveLength(0)
    }
  )

  it.each([undefined, "saving"] as const)(
    "blocks durable Confirm and resolution without Web Locks (%s)",
    async (confirmation) => {
      const saved = {
        ...fourMatched,
        confirmation,
        confirmationAttemptId: confirmation
          ? "10000000-0000-4000-8000-000000000001"
          : undefined,
      }
      await savePageReview(saved)
      Object.defineProperty(navigator, "locks", {
        configurable: true,
        value: undefined,
      })
      const user = userEvent.setup()
      resumeFlow(saved)
      await user.click(
        await screen.findByRole("button", {
          name: confirmation ? "Check save result" : "Confirm",
        })
      )
      expect((await screen.findByRole("alert")).textContent).toContain("HTTPS")
      expect((await loadPageReview(key))?.confirmation).toBe(confirmation)
      expect(saves).toHaveLength(0)
    }
  )

  it("keeps a confirmed draft cleanup-only across reload and never repeats its PUT", async () => {
    const user = userEvent.setup()
    await savePageReview(fourMatched)
    const onClose = vi.fn()
    const view = resumeFlow(fourMatched, onClose)
    await screen.findByText("Check each cell.")
    const remove = IDBObjectStore.prototype.delete
    const deletion = vi
      .spyOn(IDBObjectStore.prototype, "delete")
      .mockImplementation(function (this: IDBObjectStore, recordKey) {
        const request = remove.call(this, recordKey)
        request.addEventListener("success", () => this.transaction.abort(), {
          once: true,
        })
        return request
      })
    await user.click(confirmButton())
    await screen.findByText(
      /Page saved, but its local review still needs cleanup/
    )
    expect(onClose).not.toHaveBeenCalled()
    expect((await loadPageReview(key))?.confirmation).toBe("confirmed")
    expect(saves).toHaveLength(1)
    view.unmount()
    resumeFlow((await loadPageReview(key))!, onClose)
    expect(screen.queryByRole("button", { name: "Confirm" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Scan again" })).toBeNull()
    deletion.mockRestore()
    await user.click(
      await screen.findByRole("button", { name: "Retry cleanup" })
    )
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(saves).toHaveLength(1)
    expect(await loadPageReview(key)).toBeUndefined()
    await expect(savePageReview(fourMatched)).rejects.toThrow(
      "This review moved or needs recovery"
    )
    expect(await loadPageReview(key)).toBeUndefined()
  })

  it("allows editing after a validation refusal and clears the review on a later success", async () => {
    const user = userEvent.setup()
    await savePageReview(fourMatched)
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
        init?.method === "PUT"
          ? Promise.resolve(json({ title: "Invalid Page" }, 400))
          : fakeApi(input, init)
      )
    )
    const failed = resumeFlow(fourMatched)
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    expect(await screen.findByRole("alert")).toBeTruthy()
    expect(await loadPageReview(key)).toBeDefined()
    failed.unmount()

    vi.stubGlobal("fetch", vi.fn(fakeApi))
    const onClose = vi.fn()
    resumeFlow(fourMatched, onClose)
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(await loadPageReview(key)).toBeUndefined()
  })
})

describe("ScanPageFlow, Page photo in a pending review", () => {
  const key = { userId: "user-1", collectionId: "col-1", page: 1 }
  const grid = { rows: 2, columns: 2 }
  const corners: Corners = [
    { x: 0.15, y: 0.1 },
    { x: 0.85, y: 0.1 },
    { x: 0.85, y: 0.9 },
    { x: 0.15, y: 0.9 },
  ]
  // The frame source hands back the downscaled photo; the raw file it came from is larger.
  // SAFETY: Node's Blob reads the same as the DOM Blob a cell's photo is typed as, and is what IndexedDB clones here (see page-review-store.test.ts).
  const photoOf = (text: string) => new NodeBlob([text]) as Blob
  const rawFile = () =>
    new File(["raw camera file, much larger than the photo"], "page.jpg", {
      type: "image/jpeg",
    })
  const photoText = async (review: PendingPageReview | undefined) =>
    review?.photo?.text()
  const matched = (n: number): PageCell => ({
    photo: jpeg(),
    match: { status: "matched", confident: true, candidates: [cardOf(n)] },
    cardId: `card-${n}`,
  })
  const savedWithPhoto = (text: string): PendingPageReview => ({
    userId: "user-1",
    collectionId: "col-1",
    page: 1,
    pageVersion: page.version,
    grid,
    cells: [1, 2, 3, 4].map(matched),
    photo: photoOf(text),
    corners,
  })
  const resumeWith = (
    saved: PendingPageReview | undefined,
    onClose = vi.fn()
  ) =>
    renderFlow(
      source(),
      cut,
      onClose,
      page,
      createMemoryHistory({ initialEntries: ["/"] }),
      saved
    )

  it("saves the downscaled Page photo, the grid and the corners with the cells", async () => {
    const user = userEvent.setup()
    const frameFromFile = vi.fn<FrameSource["frameFromFile"]>(async () =>
      photoOf("downscaled")
    )
    const file = rawFile()
    renderFlow(source({ frameFromFile }))
    await user.upload(await screen.findByLabelText("Choose a photo"), file)
    await user.click(
      await screen.findByRole("button", { name: "Cut and match" })
    )

    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells).toHaveLength(4)
    )
    const saved = await loadPageReview(key)
    expect(frameFromFile.mock.calls[0][0]).toBe(file)
    expect(frameFromFile.mock.calls[0][1]).toBe(frameLongSide(grid))
    expect(await photoText(saved)).toBe("downscaled")
    expect(saved?.grid).toEqual(grid)
    expect(saved?.corners).toEqual(cut.mock.calls[0][1])
  })

  it("keeps the photo, grid and corners through leaving and resuming", async () => {
    const user = userEvent.setup()
    const view = renderFlow(
      source({ frameFromFile: async () => photoOf("downscaled") })
    )
    await user.upload(await screen.findByLabelText("Choose a photo"), rawFile())
    const topLeft = await screen.findByRole("button", {
      name: "Top left corner",
    })
    topLeft.focus()
    await user.keyboard("{ArrowLeft}")
    await user.click(screen.getByRole("button", { name: "Cut and match" }))
    await answerAll(fourConfident)
    await waitFor(async () =>
      expect(
        (await loadPageReview(key))?.cells.every(
          (c) => c.match.status === "matched"
        )
      ).toBe(true)
    )
    const cornersCut = cut.mock.calls[0][1]
    view.unmount()

    resumeWith(await loadPageReview(key))
    expect(await screen.findByText("Check each cell.")).toBeTruthy()
    await pick(user, 1, 1, "Empty")
    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells[0].mark).toBe("empty")
    )

    const saved = await loadPageReview(key)
    expect(await photoText(saved)).toBe("downscaled")
    expect(saved?.grid).toEqual(grid)
    expect(saved?.corners).toEqual(cornersCut)
    expect(saved?.corners?.[0].x).toBeCloseTo(0.14)
  })

  it("resumes a bound review with no photo and no error", async () => {
    await savePageReview({
      userId: "user-1",
      collectionId: "col-1",
      page: 1,
      pageVersion: page.version,
      grid,
      cells: [1, 2, 3, 4].map(matched),
    })
    resumeWith(await loadPageReview(key))

    expect(await screen.findByText("Check each cell.")).toBeTruthy()
    expect(screen.queryByRole("alert")).toBeNull()
    expect(screen.getByRole("button", { name: "Scan again" })).toBeTruthy()
  })

  it("replaces the saved photo when Scan again cuts a new one", async () => {
    const user = userEvent.setup()
    await savePageReview(savedWithPhoto("old"))
    renderFlow(
      source({ frameFromFile: async () => photoOf("new") }),
      cut,
      vi.fn(),
      page,
      createMemoryHistory({ initialEntries: ["/"] }),
      await loadPageReview(key)
    )

    await user.click(await screen.findByRole("button", { name: "Scan again" }))
    await user.upload(await screen.findByLabelText("Choose a photo"), rawFile())
    await user.click(
      await screen.findByRole("button", { name: "Cut and match" })
    )

    await waitFor(async () =>
      expect(await photoText(await loadPageReview(key))).toBe("new")
    )
  })

  it("keeps the photo when Scan again is started but no new photo is cut", async () => {
    const user = userEvent.setup()
    await savePageReview(savedWithPhoto("old"))
    resumeWith(await loadPageReview(key))

    await user.click(await screen.findByRole("button", { name: "Scan again" }))
    await user.upload(await screen.findByLabelText("Choose a photo"), rawFile())
    await screen.findByRole("button", { name: "Cut and match" })
    await user.click(screen.getByRole("button", { name: "Back to binder" }))

    expect(await photoText(await loadPageReview(key))).toBe("old")
  })

  it("removes the photo with the record when Confirm succeeds", async () => {
    const user = userEvent.setup()
    await savePageReview(savedWithPhoto("photo"))
    const onClose = vi.fn()
    resumeWith(await loadPageReview(key), onClose)

    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(await loadPageReview(key)).toBeUndefined()
  })

  it("keeps the photo when the review is moved to another Page", async () => {
    const user = userEvent.setup()
    await savePageReview(savedWithPhoto("moved"))
    await renamePageReview(key, 3)
    const moved = { ...key, page: 3 }
    renderFlow(
      source(),
      cut,
      vi.fn(),
      { ...page, page: 3 },
      createMemoryHistory({ initialEntries: ["/"] }),
      await loadPageReview(moved)
    )

    await screen.findByText("Check each cell.")
    await pick(user, 1, 1, "Empty")
    await waitFor(async () =>
      expect((await loadPageReview(moved))?.cells[0].mark).toBe("empty")
    )
    expect(await photoText(await loadPageReview(moved))).toBe("moved")
    expect(await loadPageReview(key)).toBeUndefined()
  })

  it("works from memory with its photo when IndexedDB is missing, and nothing throws", async () => {
    vi.stubGlobal("indexedDB", undefined)
    const user = userEvent.setup()
    const onClose = vi.fn()
    renderFlow(
      source({ frameFromFile: async () => photoOf("memory") }),
      cut,
      onClose
    )
    await user.upload(await screen.findByLabelText("Choose a photo"), rawFile())
    await user.click(
      await screen.findByRole("button", { name: "Cut and match" })
    )
    expect(
      await screen.findByText(/This review is not being saved/)
    ).toBeTruthy()

    await answerAll(fourConfident)
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
    await user.click(confirmButton())
    await waitFor(() => expect(onClose).toHaveBeenCalled())
  })
})

describe("ScanPageFlow, other prints", () => {
  const key = { userId: "user-1", collectionId: "col-1", page: 1 }
  // A Reprint's name runs into its set code ("Card 11SCE"), so a digit after the name means another Card.
  const printed = (name: string) => new RegExp(`^${name}(?![0-9])`)

  const openOtherPrints = async (
    user: ReturnType<typeof userEvent.setup>,
    row: number,
    column: number
  ) => {
    await openMenu(user, row, column)
    await userEvent.click(
      await screen.findByRole("menuitem", { name: "Other prints" })
    )
  }

  /** Opens a cell's Other prints and picks the Reprint whose name matches. */
  async function pickReprint(
    user: ReturnType<typeof userEvent.setup>,
    row: number,
    column: number,
    name: string
  ) {
    await openOtherPrints(user, row, column)
    await userEvent.click(
      await screen.findByRole("menuitem", { name: printed(name) })
    )
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull())
  }

  const matchedAll = async (user: ReturnType<typeof userEvent.setup>) => {
    renderFlow()
    await scanPhoto(user)
    await answerAll(fourConfident)
  }

  it("offers Other prints on a confident cell, fetching only once it is opened", async () => {
    const user = userEvent.setup()
    reprintPool = [cardOf(11)]
    await matchedAll(user)

    await openMenu(user, 1, 1)
    expect(reprintCalls).toEqual([])
    await userEvent.click(
      await screen.findByRole("menuitem", { name: "Other prints" })
    )

    expect(
      await screen.findByRole("menuitem", { name: printed("Card 11") })
    ).toBeTruthy()
    expect(reprintCalls).toEqual(["?cardIds=card-1&offset=0"])
  })

  it("offers Other prints on a cell that is not confident, sending its candidates in matcher order", async () => {
    const user = userEvent.setup()
    reprintPool = [cardOf(11)]
    renderFlow()
    await scanPhoto(user)
    await answerAll([
      { confident: false, candidates: [candidate(1), candidate(2)] },
      ...fourConfident.slice(1),
    ])

    await openOtherPrints(user, 1, 1)

    expect(
      await screen.findByRole("menuitem", { name: printed("Card 11") })
    ).toBeTruthy()
    expect(reprintCalls).toEqual(["?cardIds=card-1&cardIds=card-2&offset=0"])
  })

  it("lists the Reprints five at a time and drops Load more once none remain", async () => {
    const user = userEvent.setup()
    reprintPool = [11, 12, 13, 14, 15, 16, 17].map(cardOf)
    await matchedAll(user)
    await openOtherPrints(user, 1, 1)

    expect(
      await screen.findByRole("menuitem", { name: printed("Card 15") })
    ).toBeTruthy()
    expect(
      screen.queryByRole("menuitem", { name: printed("Card 16") })
    ).toBeNull()
    await userEvent.click(
      await screen.findByRole("menuitem", { name: "Load more" })
    )

    expect(
      await screen.findByRole("menuitem", { name: printed("Card 17") })
    ).toBeTruthy()
    expect(reprintCalls.at(-1)).toContain("offset=5")
    expect(screen.queryByRole("menuitem", { name: "Load more" })).toBeNull()
  })

  it("says there are no other prints when none are found", async () => {
    const user = userEvent.setup()
    await matchedAll(user)
    await openOtherPrints(user, 1, 1)

    expect(await screen.findByText("No other prints")).toBeTruthy()
    expect(screen.queryByRole("menuitem", { name: "Load more" })).toBeNull()
  })

  it("shows a retry when the list fails, and leaves the cell as it was", async () => {
    const user = userEvent.setup()
    reprintPool = [cardOf(11)]
    reprintFailures = 1
    await matchedAll(user)
    await openOtherPrints(user, 1, 1)

    expect(await screen.findByRole("alert")).toBeTruthy()
    await userEvent.click(
      await screen.findByRole("menuitem", { name: "Retry" })
    )
    expect(
      await screen.findByRole("menuitem", { name: printed("Card 11") })
    ).toBeTruthy()
    expect(pill(1, 1)?.textContent).toBe("Card 1SCE · #1")
  })

  it("is absent on a cell the matcher found empty and on a cell with no candidates", async () => {
    const user = userEvent.setup()
    renderFlow()
    await scanPhoto(user)
    await answerAll([
      { confident: false, candidates: [], empty: true },
      { confident: false, candidates: [] },
      "fail",
      fourConfident[3],
    ])

    for (const [row, column] of [
      [1, 1],
      [1, 2],
      [2, 1],
    ]) {
      await openMenu(user, row, column)
      expect(
        screen.queryByRole("menuitem", { name: "Other prints" })
      ).toBeNull()
      await user.keyboard("{Escape}")
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull())
    }
  })

  it("makes a picked Reprint the cell's choice, on its pill and in the difference ring, and saves it", async () => {
    const user = userEvent.setup()
    reprintPool = [cardOf(11)]
    await matchedAll(user)

    await pickReprint(user, 1, 1, "Card 11")

    expect(pill(1, 1)?.textContent).toBe("Card 11SCE · #11")
    expect(
      within(cell(1, 1)).getByRole("img").getAttribute("data-changed")
    ).toBe("true")
    await user.click(confirmButton())
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].slots?.[0]).toEqual({ state: "card", cardId: "card-11" })
    await waitFor(async () =>
      expect(
        await loadPageReview({
          userId: "user-1",
          collectionId: "col-1",
          page: 1,
        })
      ).toBeUndefined()
    )
  })

  it("lets a picked Reprint be changed again from the candidates", async () => {
    const user = userEvent.setup()
    reprintPool = [cardOf(11)]
    await matchedAll(user)
    await pickReprint(user, 1, 1, "Card 11")

    await pick(user, 1, 1, printed("Card 1"))

    expect(pill(1, 1)?.textContent).toBe("Card 1SCE · #1")
  })

  it("clears the Reprint source when a candidate, Empty or Unidentified is picked after it", async () => {
    const user = userEvent.setup()
    reprintPool = [cardOf(11)]
    await matchedAll(user)
    const saved = () => loadPageReview(key).then((review) => review?.cells[0])

    await pickReprint(user, 1, 1, "Card 11")
    await waitFor(async () => expect((await saved())?.reprintPosition).toBe(0))
    await pick(user, 1, 1, "Empty")
    await waitFor(async () => {
      const stored = await saved()
      expect(stored?.mark).toBe("empty")
      expect(stored?.reprintPosition).toBeUndefined()
      expect(stored?.reprintCard).toBeUndefined()
    })

    await pickReprint(user, 1, 1, "Card 11")
    await waitFor(async () => expect((await saved())?.reprintPosition).toBe(0))
    await pick(user, 1, 1, printed("Card 1"))
    await waitFor(async () => {
      const stored = await saved()
      expect(stored?.cardId).toBe("card-1")
      expect(stored?.reprintPosition).toBeUndefined()
      expect(stored?.reprintCard).toBeUndefined()
    })
  })

  it("keeps a picked Reprint, its position and its Card through leaving and resuming", async () => {
    const user = userEvent.setup()
    reprintPool = [11, 12, 13, 14, 15, 16, 17].map(cardOf)
    await matchedAll(user)
    await openOtherPrints(user, 1, 1)
    await userEvent.click(
      await screen.findByRole("menuitem", { name: "Load more" })
    )
    await userEvent.click(
      await screen.findByRole("menuitem", { name: printed("Card 16") })
    )
    await waitFor(async () =>
      expect((await loadPageReview(key))?.cells[0].reprintPosition).toBe(5)
    )
    cleanup()

    const saved = await loadPageReview(key)
    renderFlow(
      source(),
      cut,
      vi.fn(),
      page,
      createMemoryHistory({ initialEntries: ["/"] }),
      saved
    )

    await waitFor(() =>
      expect(pill(1, 1)?.textContent).toBe("Card 16SCE · #16")
    )
  })
})

describe("recording Page Review feedback", () => {
  const key = { userId: "user-1", collectionId: "col-1", page: 1 }
  const grid: Grid = { rows: 2, columns: 2 }
  const corners: Corners = [
    { x: 0.15, y: 0.1 },
    { x: 0.85, y: 0.1 },
    { x: 0.85, y: 0.9 },
    { x: 0.15, y: 0.9 },
  ]
  // SAFETY: Node's Blob reads the same as the DOM Blob a cell's photo is typed as, and is what IndexedDB clones here (see page-review-store.test.ts).
  const photoOf = (text: string) => new NodeBlob([text]) as Blob
  const detected = (ids: number[], empty = false): EnvelopeMatchResult => ({
    data: { confident: true, empty, candidates: ids.map(candidate) },
  })
  const matchedCell = (
    ids: number[],
    extra: Partial<PageCell> = {}
  ): PageCell => ({
    photo: jpeg(),
    match: {
      status: "matched",
      confident: true,
      candidates: ids.map(cardOf),
    },
    cardId: ids.length > 0 ? `card-${ids[0]}` : undefined,
    detection: detected(ids),
    ...extra,
  })
  const savedReview = (cells: PageCell[]): PendingPageReview => ({
    ...key,
    pageVersion: page.version,
    grid,
    cells,
    photo: photoOf("page photo"),
    corners,
  })
  const resumeWith = (
    saved: PendingPageReview | undefined,
    onClose = vi.fn()
  ) =>
    renderFlow(
      source(),
      cut,
      onClose,
      page,
      createMemoryHistory({ initialEntries: ["/"] }),
      saved
    )
  async function confirmResumed(saved: PendingPageReview) {
    const user = userEvent.setup()
    const onClose = vi.fn()
    resumeWith(saved, onClose)
    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
  }

  it("records each cell's kind, and a Correction with the Page photo's key", async () => {
    await confirmResumed(
      savedReview([
        matchedCell([1, 2]),
        matchedCell([1, 2], { cardId: "card-2" }),
        {
          photo: jpeg(),
          match: {
            status: "matched",
            confident: false,
            candidates: [],
            empty: true,
          },
          detection: detected([], true),
        },
        matchedCell([1], { mark: "unidentified" }),
      ])
    )

    await waitFor(() => expect(feedbackBodies).toHaveLength(1))
    expect(feedbackBodies[0].rows).toEqual([
      {
        source: "binder_page",
        collectionId: "col-1",
        page: 1,
        slotRow: 1,
        slotColumn: 1,
        detection: detected([1, 2]),
        gridRows: 2,
        gridColumns: 2,
        corners,
        kind: "confirmed",
        cardId: "card-1",
        rank: 1,
        rankSource: "top",
      },
      {
        source: "binder_page",
        collectionId: "col-1",
        page: 1,
        slotRow: 1,
        slotColumn: 2,
        detection: detected([1, 2]),
        gridRows: 2,
        gridColumns: 2,
        corners,
        kind: "switched",
        cardId: "card-2",
        rank: 2,
        rankSource: "top",
        imageKey: "profile-1/photo-1-0",
      },
      {
        source: "binder_page",
        collectionId: "col-1",
        page: 1,
        slotRow: 2,
        slotColumn: 1,
        detection: detected([], true),
        gridRows: 2,
        gridColumns: 2,
        corners,
        kind: "confirmed",
      },
      {
        source: "binder_page",
        collectionId: "col-1",
        page: 1,
        slotRow: 2,
        slotColumn: 2,
        detection: detected([1]),
        gridRows: 2,
        gridColumns: 2,
        corners,
        kind: "unidentified",
        imageKey: "profile-1/photo-1-0",
      },
    ])
    expect(uploadRequests).toEqual([1])
    expect(photoPuts).toHaveLength(1)
  })

  it("uploads nothing for a Page with no Corrections", async () => {
    await confirmResumed(
      savedReview([
        matchedCell([1]),
        matchedCell([2]),
        matchedCell([3]),
        matchedCell([4]),
      ])
    )

    await waitFor(() => expect(feedbackBodies).toHaveLength(1))
    expect(feedbackBodies[0].rows).toHaveLength(4)
    expect(
      feedbackBodies[0].rows.every((row) => row.kind === "confirmed")
    ).toBe(true)
    expect(feedbackBodies[0].rows.some((row) => "imageKey" in row)).toBe(false)
    expect(uploadRequests).toEqual([])
    expect(photoPuts).toEqual([])
  })

  it("records a resumed review's Corrections with the photo, grid and corners it was saved with", async () => {
    await confirmResumed(
      savedReview([
        matchedCell([1, 2]),
        matchedCell([1, 2], { cardId: "card-2" }),
        matchedCell([1, 2], { mark: "empty" }),
        matchedCell([1, 2], {
          cardId: "card-9",
          reprintCard: cardOf(9),
          reprintPosition: 3,
        }),
      ])
    )

    await waitFor(() => expect(feedbackBodies).toHaveLength(1))
    const rows = feedbackBodies[0].rows
    expect(
      rows.map((row) => [
        row.slotRow,
        row.slotColumn,
        row.kind,
        row.cardId,
        row.rank,
        row.rankSource,
      ])
    ).toEqual([
      [1, 1, "confirmed", "card-1", 1, "top"],
      [1, 2, "switched", "card-2", 2, "top"],
      [2, 1, "empty", undefined, undefined, undefined],
      [2, 2, "reprint", "card-9", 4, "reprint"],
    ])
    expect(rows[0]).not.toHaveProperty("imageKey")
    expect(rows.slice(1).map((row) => row.imageKey)).toEqual([
      "profile-1/photo-1-0",
      "profile-1/photo-1-0",
      "profile-1/photo-1-0",
    ])
    expect(uploadRequests).toEqual([1])
    // SAFETY: photoPuts holds the bodies fakeApi was sent for the PUT, each a Blob.
    expect(await (photoPuts[0] as Blob).text()).toBe("page photo")
    expect(await loadPageReview(key)).toBeUndefined()
  })

  it("records nothing for a failed cell left Unidentified", async () => {
    await confirmResumed(
      savedReview([
        matchedCell([1]),
        { photo: jpeg(), match: { status: "failed" } },
        matchedCell([2]),
        matchedCell([3]),
      ])
    )

    await waitFor(() => expect(feedbackBodies).toHaveLength(1))
    expect(
      feedbackBodies[0].rows.map((row) => [row.slotRow, row.slotColumn])
    ).toEqual([
      [1, 1],
      [2, 1],
      [2, 2],
    ])
  })

  it("judges a Card picked after a failed cell's Retry against its new Detection", async () => {
    const user = userEvent.setup()
    await savePageReview(
      savedReview([
        matchedCell([1]),
        matchedCell([2]),
        matchedCell([3]),
        { photo: jpeg(), match: { status: "failed" } },
      ])
    )
    const onClose = vi.fn()
    resumeWith(await loadPageReview(key), onClose)

    await screen.findByRole("group", { name: "Row 2, column 2" })
    await user.click(within(cell(2, 2)).getByRole("button", { name: "Retry" }))
    await waitFor(() => expect(matchCalls).toBe(1))
    answer({ confident: true, candidates: [candidate(5)] })
    await waitFor(() => expect(pill(2, 2)?.textContent).toContain("Card 5"))
    await waitFor(() =>
      expect(confirmButton().hasAttribute("disabled")).toBe(false)
    )
    await user.click(confirmButton())

    await waitFor(() => expect(feedbackBodies).toHaveLength(1))
    expect(feedbackBodies[0].rows).toHaveLength(4)
    expect(feedbackBodies[0].rows[3]).toEqual({
      source: "binder_page",
      collectionId: "col-1",
      page: 1,
      slotRow: 2,
      slotColumn: 2,
      detection: detected([5]),
      gridRows: 2,
      gridColumns: 2,
      corners,
      kind: "confirmed",
      cardId: "card-5",
      rank: 1,
      rankSource: "top",
    })
    await waitFor(() => expect(onClose).toHaveBeenCalled())
  })

  it("records nothing for a bound review without its photo and corners", async () => {
    await confirmResumed({
      ...key,
      pageVersion: page.version,
      grid,
      cells: [
        matchedCell([1]),
        matchedCell([2]),
        matchedCell([3]),
        matchedCell([4]),
      ],
    })

    expect(await loadPageReview(key)).toBeUndefined()
    expect(feedbackBodies).toEqual([])
    expect(uploadRequests).toEqual([])
  })

  it("records nothing when Confirm fails, and keeps the review", async () => {
    const user = userEvent.setup()
    await savePageReview(
      savedReview([
        matchedCell([1]),
        matchedCell([2]),
        matchedCell([3]),
        matchedCell([4]),
      ])
    )
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
        init?.method === "PUT"
          ? Promise.resolve(json({ title: "boom" }, 500))
          : fakeApi(input, init)
      )
    )
    resumeWith(await loadPageReview(key))

    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    expect(await screen.findByRole("alert")).toBeTruthy()
    expect(feedbackBodies).toEqual([])
    expect(uploadRequests).toEqual([])
    expect(await loadPageReview(key)).toBeDefined()
  })

  it("clears the review and closes when the feedback call fails", async () => {
    feedbackMode = "fail"
    const onClose = vi.fn()
    const user = userEvent.setup()
    await savePageReview(
      savedReview([
        matchedCell([1]),
        matchedCell([2]),
        matchedCell([3]),
        matchedCell([4]),
      ])
    )
    resumeWith(await loadPageReview(key), onClose)

    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(await loadPageReview(key)).toBeUndefined()
    expect(feedbackBodies).toHaveLength(1)
  })

  it("closes without waiting for a feedback call that never returns", async () => {
    feedbackMode = "hang"
    const user = userEvent.setup()
    const onClose = vi.fn()
    await savePageReview(
      savedReview([
        matchedCell([1]),
        matchedCell([2]),
        matchedCell([3]),
        matchedCell([4]),
      ])
    )
    resumeWith(await loadPageReview(key), onClose)

    await user.click(await screen.findByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(await loadPageReview(key)).toBeUndefined()
  })

  it("records a Correction without its key when the photo upload is refused", async () => {
    putMode = "refused"
    await confirmResumed(
      savedReview([
        matchedCell([1], { mark: "empty" }),
        matchedCell([2]),
        matchedCell([3]),
        matchedCell([4]),
      ])
    )

    await waitFor(() => expect(feedbackBodies).toHaveLength(1))
    expect(feedbackBodies[0].rows[0]).toMatchObject({
      kind: "empty",
      slotRow: 1,
      slotColumn: 1,
    })
    expect(feedbackBodies[0].rows[0]).not.toHaveProperty("imageKey")
  })
})
describe("the Scan Filter on a Page", () => {
  async function chooseFilter(
    user: ReturnType<typeof userEvent.setup>,
    label: string
  ) {
    await user.click(
      await screen.findByRole("button", { name: /Limit search/ })
    )
    await user.click(await screen.findByRole("button", { name: label }))
    await user.click(screen.getByRole("button", { name: "Done" }))
  }

  it("fills the Expansion Sets with the sets the Collection holds", async () => {
    const user = userEvent.setup()
    collectionSets = [
      {
        id: "set-2",
        code: "MA5",
        name: "Mega Evolution",
        imageUrl: "",
        available: true,
      },
    ]
    renderFlow()
    await user.click(
      await screen.findByRole("button", { name: /Limit search/ })
    )
    await user.click(
      await screen.findByRole("button", { name: "Sets in this Collection" })
    )

    expect(
      screen
        .getByRole("button", { name: "Mega Evolution (MA5)" })
        .getAttribute("aria-pressed")
    ).toBe("true")

    await user.click(screen.getByRole("button", { name: "Done" }))
    expect(
      screen.getByRole("button", { name: /Limit search/ }).textContent
    ).toContain("MA5")
  })

  it("offers no Collection shortcut while the Collection holds no Cards", async () => {
    const user = userEvent.setup()
    renderFlow()
    await user.click(
      await screen.findByRole("button", { name: /Limit search/ })
    )

    expect(
      await screen.findByRole("button", { name: "Mega Evolution (MA5)" })
    ).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Sets in this Collection" })
    ).toBeNull()
  })

  it("limits the cells' matches and their Other prints to the filter", async () => {
    const user = userEvent.setup()
    reprintPool = [cardOf(11)]
    renderFlow()
    await chooseFilter(user, "Mega Evolution (MA5)")
    await scanPhoto(user)

    await waitFor(() => expect(matchCalls).toBe(3))
    expect(matchRequests[0]).toContain("expansionSetId=set-2")

    await answerAll(fourConfident)
    await openMenu(user, 1, 1)
    await user.click(
      await screen.findByRole("menuitem", { name: "Other prints" })
    )

    expect(
      await screen.findByRole("menuitem", { name: /Card 11/ })
    ).toBeTruthy()
    expect(reprintCalls[0]).toContain("expansionSetId=set-2")
  })

  it("marks a filtered cell that finds nothing Unidentified and says what it searched", async () => {
    const user = userEvent.setup()
    renderFlow()
    await chooseFilter(user, "Mega Evolution (MA5)")
    await scanPhoto(user)

    await answerAll(
      [1, 2, 3, 4].map(() => ({ confident: false, candidates: [] }))
    )

    expect(await within(cell(1, 1)).findByText("Unidentified")).toBeTruthy()
    expect(within(cell(1, 1)).getByText("Searched MA5 only")).toBeTruthy()
  })
})
