import { afterEach, describe, expect, it, vi } from "vitest"
import { toast } from "sonner"
import { createAuthLostHandler, SESSION_EXPIRED_MESSAGE } from "@/lib/auth-lost"
import { rearmAuthLost, setOnAuthLost, setTokenGetter } from "@/lib/http"
import userEvent from "@testing-library/user-event"
import { NETWORK_ERROR } from "@/lib/collections"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRouteWithContext,
  createRoute,
  createRouter,
} from "@tanstack/react-router"
import { useUser } from "@clerk/react"
import { NotFound } from "@/components/layout/not-found"
import type { TradeView } from "@/generated/models"
import { catalogCard } from "@/test-binder-api"
import type { ClerkState } from "@/test-clerk"
import { clerkUserResult } from "@/test-clerk"
import type { ClerkLike } from "@/lib/clerk-auth"
import { clerkAuth } from "@/lib/clerk-auth"
import { Route } from "./$slug"
import { Route as PickerRoute } from "../trades_.$slug.add-item"
import { Route as TradesRoute } from "../_authenticated/trades"
import { stubGridLayout } from "@/test-grid-layout"

// The Trade page with only the network and Clerk faked: the generated client,
// the query cache, the router and the session handling are the app's own.

// oxlint-disable-next-line anti-slop/no-module-mocking
vi.mock("@clerk/react", () =>
  import("@/test-clerk").then((m) => m.clerkModule())
)

const mockUseUser = vi.mocked(useUser)

const TRADE_PATH = "/trades/trade-1"
const PAGE = "/trades/trade-1"

const pikachu = catalogCard("pikachu", "Pikachu", "025")

function tradeItem(
  id: string,
  quantity: number,
  {
    available = quantity,
    short = false,
  }: { available?: number; short?: boolean } = {}
) {
  return { id, card: pikachu, quantity, available, short }
}

function tradeView(overrides: Partial<TradeView> = {}) {
  return {
    slug: "trade-1",
    status: "open",
    revision: "2026-01-01T00:00:00Z",
    ownerName: "Ash Ketchum",
    ownerItems: [],
    otherItems: [],
    isOwner: false,
    isParticipant: false,
    accepted: false,
    otherAccepted: false,
    waitingOnMe: false,
    waitingOnOther: false,
    ...overrides,
  }
}

interface ApiReply {
  status: number
  body: object
}

// Answers the Trade's GET and join POST; every request URL is kept.
function stubTradeApi({
  get = { status: 200, body: { data: tradeView() } },
  join = { status: 409, body: { code: "trade_seat_taken" } },
  getAfterJoin,
  accept = { status: 200, body: { data: tradeView() } },
  getAfterAccept = [],
  staleAccept,
  getAfterStale,
  collectionReplies = [
    { status: 200, body: { data: [{ id: "collection-1", title: "Binder" }] } },
  ],
  entryReplies = [
    {
      status: 200,
      body: {
        data: [{ card: pikachu, quantity: 2 }],
        meta: { total: 1, page: 1, limit: 100 },
      },
    },
  ],
}: {
  get?: ApiReply
  join?: ApiReply
  getAfterJoin?: ApiReply
  accept?: ApiReply
  getAfterAccept?: ApiReply[]
  staleAccept?: ApiReply
  getAfterStale?: ApiReply
  collectionReplies?: ApiReply[]
  entryReplies?: ApiReply[]
} = {}) {
  const requests: string[] = []
  let collectionRequest = 0
  let entryRequest = 0
  const fetchMock = vi.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input))
      requests.push(
        `${init?.method ?? "GET"} ${url.pathname}${init?.method === "POST" && (url.pathname === `${TRADE_PATH}/items` || url.pathname === `${TRADE_PATH}/accept`) ? ` ${String(init.body)}` : ""}`
      )
      const reply = (r: ApiReply) =>
        new Response(JSON.stringify(r.body), {
          status: r.status,
          headers: { "content-type": "application/json" },
        })
      const accepts = requests.filter((r) =>
        r.startsWith(`POST ${TRADE_PATH}/accept`)
      ).length
      if (url.pathname === TRADE_PATH) {
        const afterAccept =
          accepts === 1 && staleAccept
            ? (getAfterStale ?? get)
            : accepts > 0
              ? (getAfterAccept[
                  Math.min(accepts - 1, getAfterAccept.length - 1)
                ] ?? get)
              : getAfterJoin &&
                  requests.some((r) => r.startsWith(`POST ${TRADE_PATH}/join`))
                ? getAfterJoin
                : get
        return reply(afterAccept)
      }
      if (url.pathname === `${TRADE_PATH}/join`) return reply(join)
      if (url.pathname === `${TRADE_PATH}/accept` && init?.method === "POST")
        return reply(accepts === 1 && staleAccept ? staleAccept : accept)
      if (url.pathname === "/catalog/series")
        return reply({
          status: 200,
          body: { data: { series: [], ungroupedExpansionSets: [] } },
        })
      if (url.pathname === "/catalog/facets")
        return reply({
          status: 200,
          body: {
            data: { categories: [], expansionSets: [], rarities: [], tags: [] },
          },
        })
      if (url.pathname === "/catalog/cards")
        return reply({
          status: 200,
          body: { data: [pikachu], meta: { total: 1, page: 1, limit: 24 } },
        })
      if (url.pathname === "/collections")
        return reply(
          collectionReplies[
            Math.min(collectionRequest++, collectionReplies.length - 1)
          ]
        )
      if (url.pathname === "/collections/collection-1/entries")
        return reply(
          entryReplies[Math.min(entryRequest++, entryReplies.length - 1)]
        )
      if (url.pathname === `${TRADE_PATH}/items` && init?.method === "POST")
        return reply({ status: 200, body: { data: tradeView() } })
      if (
        url.pathname.startsWith(`${TRADE_PATH}/items/`) &&
        init?.method === "DELETE"
      )
        return reply({ status: 200, body: { data: tradeView() } })
      return reply({
        status: 500,
        body: { detail: `unexpected ${url.pathname}` },
      })
    }
  )
  vi.stubGlobal("fetch", fetchMock)
  return { requests, fetchMock }
}

function clerkState(state: ClerkState) {
  mockUseUser.mockReturnValue(clerkUserResult(state))
}

afterEach(() => {
  cleanup()
  setTokenGetter(null)
  setOnAuthLost(null)
  rearmAuthLost()
  vi.useRealTimers()
  clerkAuth.onSessionChange(null)
  clerkAuth.publish(null)
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

// The route's own options, untyped: this memory router provides no `auth`
// context, which the route's typed context (the app's root) expects.
function pick(options: {
  loader?: unknown
  head?: unknown
  component?: unknown
}): any {
  const { loader, head, component } = options
  return { loader, head, component }
}

function deferredResponse() {
  let resolve!: (response: Response) => void
  let reject!: (error: Error) => void
  const promise = new Promise<Response>((done, fail) => {
    resolve = done
    reject = fail
  })
  return { promise, resolve, reject }
}

async function renderTradePage(path = PAGE) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRouteWithContext<{ queryClient: QueryClient }>()({
    component: Outlet,
    notFoundComponent: NotFound,
  })
  const trade = createRoute({
    getParentRoute: () => root,
    path: "/trades/$slug",
    ...pick(Route.options),
  })
  const picker = createRoute({
    getParentRoute: () => root,
    path: "/trades/$slug/add-item",
    ...pick(PickerRoute.options),
    validateSearch: PickerRoute.options.validateSearch,
  })
  const list = createRoute({
    getParentRoute: () => root,
    path: "/trades",
    ...pick(TradesRoute.options),
  })
  const router = createRouter({
    routeTree: root.addChildren([list, trade, picker]),
    history: createMemoryHistory({ initialEntries: [path] }),
    context: { queryClient },
  })
  clerkAuth.onSessionChange(() => {
    queryClient.removeQueries()
    void router.invalidate()
  })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { router, queryClient }
}

describe("Trade page", () => {
  it.each(["Join this Trade", "Accept the Trade"])(
    "leaves expiry to sign-out without refreshing after %s",
    async (name) => {
      clerkState("signed-in")
      const rejected = { status: 401, body: { detail: "Action refused" } }
      const { requests } = stubTradeApi({
        get: {
          status: 200,
          body: {
            data:
              name === "Join this Trade"
                ? tradeView()
                : tradeView({
                    status: "negotiating",
                    isParticipant: true,
                    isOwner: true,
                    otherName: "Misty",
                  }),
          },
        },
        join: rejected,
        accept: rejected,
      })
      const { queryClient } = await renderTradePage()
      const button = await screen.findByRole("button", { name })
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
        createAuthLostHandler(queryClient, {
          endSession: () => signOut,
          attemptedPath: () => PAGE,
          redirectToLogin: vi.fn(),
        })
      )
      fireEvent.click(button)
      await waitFor(() => {
        expect(notice).toHaveBeenCalledWith(SESSION_EXPIRED_MESSAGE)
        expect(queryClient.isMutating()).toBe(0)
      })
      expect(notice).toHaveBeenCalledTimes(1)
      expect(requests.filter((r) => r === "GET " + TRADE_PATH)).toHaveLength(1)
      finish()
    }
  )

  it("retries a failed Trade read without leaving the detail page", async () => {
    clerkState("signed-in")
    const get = { status: 500, body: { data: tradeView() } }
    stubTradeApi({ get })
    await renderTradePage()
    const alert = await screen.findByRole("alert")
    expect(alert.textContent).toContain("Could not load this Trade")
    expect(alert.querySelector('svg[aria-hidden="true"]')).not.toBeNull()
    get.status = 200
    fireEvent.click(screen.getByRole("button", { name: "Retry" }))
    expect(
      await screen.findByRole("button", { name: "Join this Trade" })
    ).toBeTruthy()
  })

  it("keeps the offer quantity through a Collections retry", async () => {
    clerkState("signed-in")
    stubGridLayout()
    stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
          }),
        },
      },
      collectionReplies: [
        { status: 500, body: {} },
        {
          status: 200,
          body: { data: [{ id: "collection-1", title: "Binder" }] },
        },
      ],
    })
    await renderTradePage(PAGE + "/add-item")
    const alert = await screen.findByRole("alert")
    expect(alert.textContent).toContain("Could not load your Collections")
    expect(alert.querySelector('svg[aria-hidden="true"]')).not.toBeNull()
    fireEvent.change(screen.getByLabelText("Quantity"), {
      target: { value: "4" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Retry Collections" }))
    await userEvent.setup().click(screen.getByLabelText("Source Collection"))
    await screen.findByRole("option", { name: "Binder" })
    expect(screen.getByLabelText<HTMLInputElement>("Quantity").value).toBe("4")
  })
  it("does not restore an old poll after sessions change from A to B to A", async () => {
    clerkState("signed-in")
    const clerk = fakeClerk("sess_1")
    clerkAuth.publish(clerk)
    const poll = deferredResponse()
    const secondSession = deferredResponse()
    let gets = 0
    const response = (ownerName: string, otherName: string) =>
      new Response(
        JSON.stringify({
          data: tradeView({
            ownerName,
            otherName,
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
          }),
        }),
        {
          headers: { "content-type": "application/json" },
        }
      )
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = new URL(String(input)).pathname
        if (path !== TRADE_PATH)
          return new Response(JSON.stringify({ data: [] }), {
            headers: { "content-type": "application/json" },
          })
        gets += 1
        if (gets === 1) return response("Initial owner", "Initial partner")
        if (gets === 2) return poll.promise
        if (gets === 3) return secondSession.promise
        return response("Current owner", "Current partner")
      })
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    const { router } = await renderTradePage()
    expect(
      await screen.findByRole("heading", { name: "Initial partner", level: 1 })
    ).toBeTruthy()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })
    await waitFor(() => expect(gets).toBe(2))
    vi.useRealTimers()
    act(() => clerk.emit("sess_2"))
    expect(
      screen.queryByRole("heading", { name: "Initial partner", level: 1 })
    ).toBeNull()
    await waitFor(() => expect(gets).toBe(3))
    act(() => clerk.emit("sess_1"))
    expect(
      await screen.findByRole("heading", { name: "Current partner", level: 1 })
    ).toBeTruthy()
    await act(async () => {
      poll.resolve(response("Stale poll owner", "Stale poll partner"))
      secondSession.resolve(
        response("Stale session owner", "Stale session partner")
      )
    })
    expect(
      screen.getByRole("heading", { name: "Current partner", level: 1 })
    ).toBeTruthy()
    expect(
      screen.queryByRole("heading", { name: "Stale poll partner", level: 1 })
    ).toBeNull()
    expect(
      screen.queryByRole("heading", { name: "Stale session partner", level: 1 })
    ).toBeNull()
    const match = router.state.matches.find((m) =>
      m.routeId.endsWith("/trades/$slug")
    )
    expect(
      match?.meta?.some(
        (entry) =>
          entry &&
          "title" in entry &&
          entry.title === "Current partner · Cardstack"
      )
    ).toBe(true)
  }, 15000)

  it.each(["sess_3", "sess_1", null])(
    "hides old data across stalled reads and repeated changes to %s",
    async (lastSession) => {
      clerkState("signed-in")
      const clerk = fakeClerk("sess_1")
      clerkAuth.publish(clerk)
      const stalled = deferredResponse()
      const latest = deferredResponse()
      let gets = 0
      vi.stubGlobal(
        "fetch",
        vi.fn(async () => {
          gets += 1
          if (gets > 1) return gets === 2 ? stalled.promise : latest.promise
          return new Response(
            JSON.stringify({
              data: tradeView({
                ownerItems: [tradeItem("item-1", 2)],
              }),
            }),
            {
              headers: { "content-type": "application/json" },
            }
          )
        })
      )
      await renderTradePage()
      expect(await screen.findByText("Ash Ketchum")).toBeTruthy()
      expect(screen.getByText(/Pikachu × 2/)).toBeTruthy()
      expect(
        screen.getByRole("button", { name: "Join this Trade" })
      ).toBeTruthy()

      act(() => clerk.emit("sess_2"))

      expect(screen.queryByText("Ash Ketchum")).toBeNull()
      expect(screen.queryByText(/Pikachu × 2/)).toBeNull()
      expect(
        screen.queryByRole("button", { name: "Join this Trade" })
      ).toBeNull()
      expect(screen.getByRole("status").textContent).toContain("Loading")
      await waitFor(() => expect(gets).toBe(2))
      act(() => {
        if (lastSession === null) clerkState("guest")
        clerk.emit(lastSession)
      })
      expect(screen.queryByText("Ash Ketchum")).toBeNull()
      await waitFor(() => expect(gets).toBe(3))
      await act(async () => {
        stalled.resolve(
          new Response(
            JSON.stringify({ data: tradeView({ ownerName: "Stale offer" }) })
          )
        )
      })
      expect(screen.queryByText("Stale offer")).toBeNull()
      expect(screen.queryByText("Ash Ketchum")).toBeNull()
      expect(
        screen.queryByRole("button", { name: "Join this Trade" })
      ).toBeNull()
      await act(async () => {
        latest.resolve(
          new Response(JSON.stringify({ code: "trade_not_found" }), {
            status: 404,
          })
        )
      })
      expect(
        await screen.findByRole("heading", { name: "Trade not found" })
      ).toBeTruthy()
    }
  )

  it("resets the full-seat message when navigating to another Trade", async () => {
    clerkState("signed-in")
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = new URL(String(input)).pathname
        return new Response(
          JSON.stringify(
            path.endsWith("/join")
              ? { code: "trade_seat_taken" }
              : { data: tradeView({ slug: path.split("/").at(-1) }) }
          ),
          { status: path.endsWith("/join") ? 409 : 200 }
        )
      })
    )
    const { router } = await renderTradePage()
    fireEvent.click(
      await screen.findByRole("button", { name: "Join this Trade" })
    )
    expect(await screen.findByText("This Trade is already full.")).toBeTruthy()

    await act(async () => {
      await router.navigate({
        to: "/trades/$slug",
        params: { slug: "trade-2" },
      })
    })

    expect(
      await screen.findByRole("button", { name: "Join this Trade" })
    ).toBeTruthy()
    expect(screen.queryByText("This Trade is already full.")).toBeNull()
  })

  it("keeps the offer and says the Trade is full when the seat is taken", async () => {
    clerkState("signed-in")
    const { requests } = stubTradeApi({
      getAfterJoin: { status: 404, body: { code: "trade_not_found" } },
    })
    await renderTradePage()

    fireEvent.click(
      await screen.findByRole("button", { name: "Join this Trade" })
    )

    expect(await screen.findByText("This Trade is already full.")).toBeTruthy()
    await waitFor(() =>
      expect(requests.filter((r) => r === `GET ${TRADE_PATH}`)).toHaveLength(2)
    )
    // A non-participant keeps the offer after the authoritative read returns 404.
    expect(screen.getByText("Ash Ketchum")).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Join this Trade" })).toBeNull()
    expect(
      screen.queryByRole("heading", { name: "Trade not found" })
    ).toBeNull()
  })

  it("shows the joined Trade when this participant already took the seat", async () => {
    clerkState("signed-in")
    stubTradeApi({
      getAfterJoin: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            otherName: "Misty",
            isParticipant: true,
          }),
        },
      },
    })
    await renderTradePage()

    fireEvent.click(
      await screen.findByRole("button", { name: "Join this Trade" })
    )

    expect(await screen.findByText("Negotiating")).toBeTruthy()
    expect(screen.getByRole("heading", { name: "You", level: 2 })).toBeTruthy()
    expect(screen.queryByText("This Trade is already full.")).toBeNull()
    expect(screen.queryByRole("button", { name: "Join this Trade" })).toBeNull()
  })

  it.each([
    { stage: "join", failure: "HTTP", message: "Join failed." },
    { stage: "join", failure: "network", message: NETWORK_ERROR },
    { stage: "read", failure: "HTTP", message: "Read failed." },
    { stage: "read", failure: "network", message: NETWORK_ERROR },
  ])(
    "reports a $stage $failure failure without losing the offer",
    async ({ stage, failure, message }) => {
      clerkState("signed-in")
      const errorToast = vi.spyOn(toast, "error")
      stubTradeApi()
      await renderTradePage()
      const join = await screen.findByRole("button", {
        name: "Join this Trade",
      })
      const network = vi.mocked(fetch)
      if (stage === "read")
        network.mockResolvedValueOnce(
          new Response(JSON.stringify({ code: "trade_seat_taken" }), {
            status: 409,
          })
        )
      if (failure === "network")
        network.mockRejectedValueOnce(new TypeError("offline"))
      else
        network.mockResolvedValueOnce(
          new Response(JSON.stringify({ detail: message }), { status: 500 })
        )

      fireEvent.click(join)

      await waitFor(() => expect(errorToast).toHaveBeenCalledWith(message))
      expect(screen.getByText("Ash Ketchum")).toBeTruthy()
      if (stage === "read")
        expect(screen.getByText("This Trade is already full.")).toBeTruthy()
      else
        expect(
          screen.getByRole("button", { name: "Join this Trade" })
        ).toBeTruthy()
      expect(
        screen.queryByRole("heading", { name: "Trade not found" })
      ).toBeNull()
    }
  )

  it.each([200, 404, 500, "network"] as const)(
    "ignores a late conflict read returning %s after the session changes away and back",
    async (status) => {
      clerkState("signed-in")
      const clerk = fakeClerk("sess_1")
      clerkAuth.publish(clerk)
      const errorToast = vi.spyOn(toast, "error")
      stubTradeApi()
      await renderTradePage()
      const join = await screen.findByRole("button", {
        name: "Join this Trade",
      })
      let resolve!: (response: Response) => void
      let reject!: (error: Error) => void
      const stalled = new Promise<Response>((done, fail) => {
        resolve = done
        reject = fail
      })
      vi.mocked(fetch)
        .mockResolvedValueOnce(
          new Response(JSON.stringify({ code: "trade_seat_taken" }), {
            status: 409,
          })
        )
        .mockReturnValueOnce(stalled)
      fireEvent.click(join)
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3))

      act(() => {
        clerk.emit("sess_2")
        clerk.emit("sess_1")
      })
      expect(
        await screen.findByRole("button", { name: "Join this Trade" })
      ).toBeTruthy()
      const readsBeforeReply = vi.mocked(fetch).mock.calls.length
      await act(async () => {
        if (status === "network") reject(new TypeError("offline"))
        else
          resolve(
            new Response(
              JSON.stringify(
                status === 200
                  ? {
                      data: tradeView({
                        status: "negotiating",
                        isParticipant: true,
                      }),
                    }
                  : { detail: "Old session failure." }
              ),
              { status }
            )
          )
      })

      expect(screen.getByText("Ash Ketchum")).toBeTruthy()
      expect(
        screen.getByRole("button", { name: "Join this Trade" })
      ).toBeTruthy()
      expect(screen.queryByText("Negotiating")).toBeNull()
      expect(screen.queryByText("This Trade is already full.")).toBeNull()
      expect(errorToast).not.toHaveBeenCalled()
      expect(fetch).toHaveBeenCalledTimes(readsBeforeReply)
    }
  )

  it("keeps a removed item gone when an earlier poll returns", async () => {
    clerkState("signed-in")
    const poll = deferredResponse()
    const before = tradeView({
      status: "negotiating",
      isParticipant: true,
      isOwner: true,
      ownerItems: [tradeItem("item-1", 2)],
    })
    const after = { ...before, ownerItems: [] }
    const reply = (data: ReturnType<typeof tradeView>) =>
      new Response(JSON.stringify({ data }), {
        headers: { "content-type": "application/json" },
      })
    let reads = 0
    let removed = false
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "DELETE") {
          removed = true
          return reply(after)
        }
        reads++
        if (reads === 2) return poll.promise
        return reply(removed ? after : before)
      })
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    await renderTradePage()
    const remove = await screen.findByRole("button", {
      name: /Remove Pikachu from/,
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })
    await waitFor(() => expect(reads).toBe(2))
    vi.useRealTimers()
    fireEvent.click(remove)
    await waitFor(() => expect(screen.queryByText("Pikachu × 2")).toBeNull())
    await act(async () => {
      poll.resolve(reply(before))
    })
    expect(screen.queryByText("Pikachu × 2")).toBeNull()
  })

  it("validates all offer choices on submit and clears shown errors during correction", async () => {
    clerkState("signed-in")
    stubGridLayout()
    const { requests } = stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
          }),
        },
      },
    })
    const { router } = await renderTradePage(PAGE + "/add-item?name=Pikachu")
    const user = userEvent.setup()
    const quantity = await screen.findByLabelText("Quantity")
    expect(screen.queryByRole("alert")).toBeNull()
    await user.clear(quantity)
    await user.type(quantity, "0")
    expect(screen.queryByRole("alert")).toBeNull()
    await user.tab()
    expect(
      await screen.findByText("Enter a whole quantity from 1 to 2,147,483,647.")
    ).toBeTruthy()
    expect(quantity.getAttribute("aria-invalid")).toBe("true")
    expect(
      document.getElementById(quantity.getAttribute("aria-describedby")!)
        ?.textContent
    ).toContain("Enter a whole quantity")

    await user.click(screen.getByRole("button", { name: "Add Card" }))
    expect(
      await screen.findByText("Choose a Card from the search results.")
    ).toBeTruthy()
    expect(screen.getByText("Choose a source Collection.")).toBeTruthy()
    expect(document.activeElement).toBe(
      screen.getByRole("group", { name: "Card" })
    )
    expect(requests.some((r) => r.startsWith("POST"))).toBe(false)

    await user.click(screen.getByRole("button", { name: /Offer Pikachu/ }))
    expect(
      screen.queryByText("Choose a Card from the search results.")
    ).toBeNull()
    await user.click(screen.getByLabelText("Source Collection"))
    await user.click(await screen.findByRole("option", { name: "Binder" }))
    expect(screen.queryByText("Choose a source Collection.")).toBeNull()
    await user.click(screen.getByRole("button", { name: "Add Card" }))
    expect(document.activeElement).toBe(quantity)
    await user.clear(quantity)
    await user.type(quantity, "2")
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    expect(quantity.getAttribute("aria-invalid")).toBe("false")
    expect(router.state.location.search).toEqual({ name: "Pikachu" })
    await user.click(screen.getByRole("button", { name: "Add Card" }))
    await waitFor(() =>
      expect(requests).toContain(
        'POST /trades/trade-1/items {"cardId":"pikachu","quantity":2,"sourceCollectionId":"collection-1"}'
      )
    )
    await waitFor(() => expect(router.state.location.pathname).toBe(PAGE))
  })

  it.each(["", "1.5", "2147483648"])(
    "rejects offer quantity %s on blur and permits correction to the maximum",
    async (invalid) => {
      clerkState("signed-in")
      stubGridLayout()
      stubTradeApi({
        get: {
          status: 200,
          body: {
            data: tradeView({ status: "negotiating", isParticipant: true }),
          },
        },
      })
      await renderTradePage(PAGE + "/add-item")
      const user = userEvent.setup()
      const quantity = await screen.findByLabelText("Quantity")
      await user.clear(quantity)
      if (invalid) await user.type(quantity, invalid)
      expect(screen.queryByRole("alert")).toBeNull()
      await user.tab()
      expect(await screen.findByRole("alert")).toHaveProperty(
        "textContent",
        "Enter a whole quantity from 1 to 2,147,483,647."
      )
      await user.clear(quantity)
      await user.type(quantity, "2147483647")
      await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
    }
  )

  it.each([409, "network"] as const)(
    "retains the selected print and source after offer failure %s and resubmits corrections",
    async (failure) => {
      clerkState("signed-in")
      stubGridLayout()
      const { requests, fetchMock } = stubTradeApi({
        get: {
          status: 200,
          body: {
            data: tradeView({ status: "negotiating", isParticipant: true }),
          },
        },
      })
      await renderTradePage(PAGE + "/add-item")
      const user = userEvent.setup()
      await user.click(await screen.findByLabelText("Source Collection"))
      await user.keyboard("{Escape}")
      await user.click(screen.getByLabelText("Quantity"))
      expect(
        await screen.findByText("Choose a source Collection.")
      ).toBeTruthy()
      await user.click(screen.getByLabelText("Source Collection"))
      await user.click(await screen.findByRole("option", { name: "Binder" }))
      await waitFor(() => expect(screen.queryByRole("alert")).toBeNull())
      await user.click(
        await screen.findByRole("button", { name: /Offer Pikachu/ })
      )
      const quantity = screen.getByLabelText("Quantity")
      await user.clear(quantity)
      await user.type(quantity, "3")
      if (failure === "network")
        fetchMock.mockRejectedValueOnce(new Error("offline"))
      else
        fetchMock.mockResolvedValueOnce(
          new Response(
            JSON.stringify({
              code: "trade_foreign_collection",
              detail: "Choose one of your Collections.",
            }),
            { status: 409 }
          )
        )
      await user.click(screen.getByRole("button", { name: "Add Card" }))
      expect((await screen.findByRole("alert")).textContent).toContain(
        failure === "network"
          ? NETWORK_ERROR
          : "Choose one of your Collections."
      )
      expect(screen.getByText("Chosen Card: Pikachu")).toBeTruthy()
      expect(screen.getByLabelText("Source Collection").textContent).toContain(
        "Binder"
      )
      expect(quantity).toHaveProperty("value", "3")
      await user.clear(quantity)
      await user.type(quantity, "4")
      await user.click(screen.getByRole("button", { name: "Add Card" }))
      await waitFor(() =>
        expect(requests).toContain(
          'POST /trades/trade-1/items {"cardId":"pikachu","quantity":4,"sourceCollectionId":"collection-1"}'
        )
      )
      expect(await screen.findByText("Negotiating")).toBeTruthy()
    }
  )

  it.each([200, 409, "network"] as const)(
    "ignores a delayed add result %s after switching sessions away and back",
    async (status) => {
      clerkState("signed-in")
      const clerk = fakeClerk("sess_1")
      clerkAuth.publish(clerk)
      stubGridLayout()
      const addition = deferredResponse()
      const current = tradeView({
        status: "negotiating",
        isParticipant: true,
        isOwner: true,
      })
      let posts = 0
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          const path = new URL(String(input)).pathname
          if (path === `${TRADE_PATH}/items` && init?.method === "POST") {
            posts++
            return addition.promise
          }
          const body =
            path === "/collections"
              ? { data: [{ id: "collection-1", title: "Binder" }] }
              : path === "/catalog/series"
                ? { data: { series: [], ungroupedExpansionSets: [] } }
                : path === "/catalog/facets"
                  ? {
                      data: {
                        categories: [],
                        expansionSets: [],
                        rarities: [],
                        tags: [],
                      },
                    }
                  : path === "/catalog/cards"
                    ? {
                        data: [pikachu],
                        meta: { total: 1, page: 1, limit: 24 },
                      }
                    : { data: current }
          return new Response(JSON.stringify(body), {
            headers: { "content-type": "application/json" },
          })
        })
      )
      const { router } = await renderTradePage(`${PAGE}/add-item`)
      fireEvent.click(
        await screen.findByRole("button", { name: /Offer Pikachu/ })
      )
      const user = userEvent.setup()
      await user.click(await screen.findByLabelText("Source Collection"))
      await user.click(await screen.findByRole("option", { name: "Binder" }))
      expect(screen.getByText("Chosen Card: Pikachu")).toBeTruthy()
      fireEvent.click(screen.getByRole("button", { name: "Add Card" }))
      expect(screen.queryByRole("alert")?.textContent).toBeUndefined()
      await waitFor(() => expect(posts).toBe(1))
      act(() => clerk.emit("sess_2"))
      act(() => clerk.emit("sess_1"))
      await act(async () => {
        if (status === "network") addition.reject(new Error("offline"))
        else
          addition.resolve(
            new Response(
              JSON.stringify(
                status === 200
                  ? {
                      data: {
                        ...current,
                        ownerItems: [tradeItem("item-1", 1)],
                      },
                    }
                  : { detail: "Trade locked" }
              ),
              { status, headers: { "content-type": "application/json" } }
            )
          )
      })
      expect(router.state.location.pathname).toBe(`${PAGE}/add-item`)
      expect(screen.queryByRole("alert")).toBeNull()
      expect(screen.getByRole("heading", { name: "Add a Card" })).toBeTruthy()
    }
  )

  it("ignores a delayed removal after switching sessions away and back", async () => {
    clerkState("signed-in")
    const clerk = fakeClerk("sess_1")
    clerkAuth.publish(clerk)
    const removal = deferredResponse()
    const current = tradeView({
      status: "negotiating",
      isParticipant: true,
      isOwner: true,
      ownerItems: [tradeItem("item-1", 2)],
    })
    let reads = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "DELETE") return removal.promise
        reads++
        return new Response(JSON.stringify({ data: current }), {
          headers: { "content-type": "application/json" },
        })
      })
    )
    await renderTradePage()
    fireEvent.click(
      await screen.findByRole("button", { name: /Remove Pikachu from/ })
    )
    act(() => clerk.emit("sess_2"))
    await screen.findByText("Pikachu × 2")
    act(() => clerk.emit("sess_1"))
    await screen.findByText("Pikachu × 2")
    const readsBeforeReply = reads
    await act(async () => {
      removal.resolve(
        new Response(JSON.stringify({ data: { ...current, ownerItems: [] } }), {
          headers: { "content-type": "application/json" },
        })
      )
    })
    expect(screen.getByText("Pikachu × 2")).toBeTruthy()
    expect(reads).toBe(readsBeforeReply)
  })

  it("removes the participant's own Trade Item while negotiating", async () => {
    clerkState("signed-in")
    const { requests } = stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
            ownerItems: [tradeItem("item-1", 2)],
          }),
        },
      },
    })
    await renderTradePage()

    fireEvent.click(
      await screen.findByRole("button", { name: /Remove Pikachu from/ })
    )

    await waitFor(() =>
      expect(requests).toContain(`DELETE ${TRADE_PATH}/items/item-1`)
    )
  })

  it("names the item without a source Collection when it was deleted", async () => {
    clerkState("signed-in")
    stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
            ownerItems: [
              tradeItem("item-1", 2),
              { ...tradeItem("item-2", 1), collection: "Binder" },
            ],
          }),
        },
      },
    })
    await renderTradePage()

    expect(await screen.findByText("Pikachu × 2")).toBeTruthy()
    expect(screen.getByText("From a deleted Collection")).toBeTruthy()
    expect(screen.getByText("Pikachu × 1")).toBeTruthy()
    expect(screen.getByText("From Binder")).toBeTruthy()
    expect(screen.getAllByText("Base Set · Rare")).toHaveLength(2)
    expect(
      screen.getByRole("button", {
        name: "Remove Pikachu from a deleted Collection, item 1",
      })
    ).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Remove Pikachu from Binder, item 2" })
    ).toBeTruthy()
  })

  it("accepts the deal for the caller's side and locks when the other side already accepted", async () => {
    clerkState("signed-in")
    const locked = tradeView({
      status: "locked",
      isParticipant: true,
      isOwner: true,
      otherName: "Misty",
      accepted: true,
      otherAccepted: true,
    })
    const { requests } = stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
            otherName: "Misty",
            otherAccepted: true,
          }),
        },
      },
      accept: { status: 200, body: { data: locked } },
      getAfterAccept: [{ status: 200, body: { data: locked } }],
    })
    const { queryClient } = await renderTradePage()
    const { getListTradesQueryKey } =
      await import("@/generated/endpoints/trades/trades")
    const listKey = getListTradesQueryKey()
    queryClient.setQueryData(listKey, { data: [] })

    fireEvent.click(
      await screen.findByRole("button", { name: "Accept the Trade" })
    )

    await waitFor(() =>
      expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(true)
    )
    await waitFor(() =>
      expect(
        requests.some((r) => r.startsWith(`POST ${TRADE_PATH}/accept`))
      ).toBe(true)
    )
    expect(await screen.findByText("Locked")).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Accept the Trade" })
    ).toBeNull()
  })

  it("keeps the accepted Trade when an older detail read finishes late", async () => {
    clerkState("signed-in")
    const before = tradeView({
      status: "negotiating",
      isParticipant: true,
      isOwner: true,
    })
    const after = {
      ...before,
      status: "locked",
      accepted: true,
      otherAccepted: true,
    }
    stubTradeApi({
      get: { status: 200, body: { data: before } },
      accept: { status: 200, body: { data: after } },
      getAfterAccept: [{ status: 200, body: { data: after } }],
    })
    const { queryClient } = await renderTradePage()
    const button = await screen.findByRole("button", {
      name: "Accept the Trade",
    })
    const pending = deferredResponse()
    vi.mocked(fetch).mockReturnValueOnce(pending.promise)
    const { getGetTradeQueryOptions } =
      await import("@/generated/endpoints/trades/trades")
    const oldRead = queryClient
      .fetchQuery({ ...getGetTradeQueryOptions("trade-1"), staleTime: 0 })
      .catch(() => undefined)
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    fireEvent.click(button)
    expect(await screen.findByText("Locked")).toBeTruthy()
    await act(async () => {
      pending.resolve(
        new Response(JSON.stringify({ data: before }), { status: 200 })
      )
      await oldRead
    })
    expect(screen.getByText("Locked")).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Accept the Trade" })
    ).toBeNull()
  })

  it("shows the current Trade status when returning to the visited list", async () => {
    clerkState("signed-in")
    const negotiating = tradeView({
      status: "negotiating",
      isParticipant: true,
      isOwner: true,
      otherName: "Misty",
    })
    const locked = {
      ...negotiating,
      status: "locked",
      accepted: true,
      otherAccepted: true,
    }
    const { fetchMock } = stubTradeApi({
      get: { status: 200, body: { data: negotiating } },
      accept: { status: 200, body: { data: locked } },
      getAfterAccept: [{ status: 200, body: { data: locked } }],
    })
    let accepted = false
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const path = new URL(String(input)).pathname
        if (path === `${TRADE_PATH}/accept`) accepted = true
        if (path === "/trades")
          return Promise.resolve(
            new Response(
              JSON.stringify({
                data: [
                  {
                    id: "trade-1",
                    slug: "trade-1",
                    otherName: "Misty",
                    status: accepted ? "locked" : "negotiating",
                    createdAt: "2026-01-01T00:00:00Z",
                  },
                ],
              }),
              { status: 200, headers: { "content-type": "application/json" } }
            )
          )
        return fetchMock(input, init)
      })
    )
    const { router } = await renderTradePage("/trades")
    const link = await screen.findByRole("link", { name: "With Misty" })
    expect(screen.getByText(/Negotiating/)).toBeTruthy()
    fireEvent.click(link)
    fireEvent.click(
      await screen.findByRole("button", { name: "Accept the Trade" })
    )
    await screen.findByText("Locked")
    act(() => router.history.back())
    expect(await screen.findByRole("link", { name: "With Misty" })).toBeTruthy()
    await waitFor(() => expect(screen.getByText(/Locked/)).toBeTruthy())
  })

  it.each(
    [
      { action: "Join this Trade", view: tradeView() },
      {
        action: "Confirm handover",
        view: tradeView({
          status: "locked",
          isParticipant: true,
          isOwner: true,
        }),
      },
      {
        action: "Accept the Trade",
        view: tradeView({
          status: "negotiating",
          isParticipant: true,
          isOwner: true,
        }),
      },
    ].flatMap((test) => [200, 409].map((status) => ({ ...test, status })))
  )(
    "ignores delayed $action reply $status after sessions change away and back",
    async ({ action, view, status }) => {
      clerkState("signed-in")
      const clerk = fakeClerk("sess_1")
      clerkAuth.publish(clerk)
      const errorToast = vi.spyOn(toast, "error")
      stubTradeApi({ get: { status: 200, body: { data: view } } })
      const { queryClient } = await renderTradePage()
      const button = await screen.findByRole("button", { name: action })
      const pending = deferredResponse()
      vi.mocked(fetch).mockReturnValueOnce(pending.promise)
      fireEvent.click(button)
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
      act(() => {
        clerk.emit("sess_2")
        clerk.emit("sess_1")
      })
      await screen.findByRole("button", { name: action })
      const { getListTradesQueryKey } =
        await import("@/generated/endpoints/trades/trades")
      const listKey = getListTradesQueryKey()
      queryClient.setQueryData(listKey, { data: [] })
      const calls = vi.mocked(fetch).mock.calls.length
      await act(async () => {
        pending.resolve(
          new Response(
            JSON.stringify(
              status === 200
                ? { data: view }
                : {
                    detail: "Old session error",
                    code: "trade_seat_taken",
                  }
            ),
            { status }
          )
        )
      })
      expect(errorToast).not.toHaveBeenCalled()
      expect(fetch).toHaveBeenCalledTimes(calls)
      expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(false)
      expect(screen.queryByText("Old session error")).toBeNull()
      expect(screen.queryByText("This Trade is already full.")).toBeNull()
      expect(screen.getByRole("button", { name: action })).toBeTruthy()
    }
  )

  it.each([409, "network"] as const)(
    "keeps confirmation failure %s inline once and permits retry",
    async (failure) => {
      clerkState("signed-in")
      const errorToast = vi.spyOn(toast, "error")
      let current = tradeView({
        status: "locked",
        isParticipant: true,
        isOwner: true,
      })
      let confirmations = 0
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          if (
            new URL(String(input)).pathname.endsWith("/confirm") &&
            init?.method === "POST"
          ) {
            confirmations++
            if (confirmations === 1) {
              if (failure === "network") throw new Error("offline")
              return new Response(
                JSON.stringify({
                  code: "trade_insufficient_cards",
                  detail: "Not enough Cards for this handover.",
                }),
                { status: 409 }
              )
            }
            current = {
              ...current,
              status: "executed",
              confirmed: true,
              otherConfirmed: true,
            }
          }
          return new Response(JSON.stringify({ data: current }))
        })
      )
      await renderTradePage()
      fireEvent.click(
        await screen.findByRole("button", { name: "Confirm handover" })
      )
      const message =
        failure === "network"
          ? NETWORK_ERROR
          : "Not enough Cards for this handover."
      expect((await screen.findByRole("alert")).textContent).toContain(message)
      expect(screen.getAllByText(message)).toHaveLength(1)
      expect(errorToast).not.toHaveBeenCalled()
      fireEvent.click(screen.getByRole("button", { name: "Confirm handover" }))
      expect(await screen.findByText("The exchange is complete.")).toBeTruthy()
      expect(screen.queryByRole("alert")).toBeNull()
      expect(confirmations).toBe(2)
      expect(errorToast).not.toHaveBeenCalled()
    }
  )

  it("sends the displayed offer revision when accepting", async () => {
    clerkState("signed-in")
    const { fetchMock } = stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            revision: "2026-02-02T10:00:00Z",
          }),
        },
      },
    })
    await renderTradePage()

    fireEvent.click(
      await screen.findByRole("button", { name: "Accept the Trade" })
    )

    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(
          ([input, init]) =>
            String(input).endsWith("/accept") &&
            JSON.parse(String(init?.body)).revision === "2026-02-02T10:00:00Z"
        )
      ).toBe(true)
    )
  })

  it("refreshes a stale accept without accepting the changed offer", async () => {
    clerkState("signed-in")
    const errorToast = vi.spyOn(toast, "error")
    const changed = tradeView({
      status: "negotiating",
      isParticipant: true,
      isOwner: true,
      revision: "2026-03-03T00:00:00Z",
      ownerItems: [tradeItem("item-9", 5)],
    })
    const locked = tradeView({
      ...changed,
      status: "locked",
      accepted: true,
      otherAccepted: true,
    })
    const { requests } = stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
          }),
        },
      },
      staleAccept: {
        status: 409,
        body: {
          code: "trade_stale_revision",
          detail:
            "the trade changed since you read it; read it again and accept the deal as it now stands",
        },
      },
      getAfterStale: { status: 200, body: { data: changed } },
      accept: { status: 200, body: { data: locked } },
      getAfterAccept: [{ status: 200, body: { data: locked } }],
    })
    await renderTradePage()

    fireEvent.click(
      await screen.findByRole("button", { name: "Accept the Trade" })
    )

    // The refused accept resyncs the view: the changed offer shows, the
    // accept control stays, and nothing is silently accepted.
    expect(await screen.findByText("Pikachu × 5")).toBeTruthy()
    expect(
      screen.getByRole("button", { name: "Accept the Trade" })
    ).toBeTruthy()
    expect(errorToast).toHaveBeenCalledWith(
      "the trade changed since you read it; read it again and accept the deal as it now stands"
    )
    expect(requests).toContain(
      `POST ${TRADE_PATH}/accept {"revision":"2026-01-01T00:00:00Z"}`
    )

    // Accepting again sends the revision of the view now displayed.
    fireEvent.click(screen.getByRole("button", { name: "Accept the Trade" }))
    await waitFor(() =>
      expect(requests).toContain(
        `POST ${TRADE_PATH}/accept {"revision":"2026-03-03T00:00:00Z"}`
      )
    )
    expect(await screen.findByText("Locked")).toBeTruthy()
  })

  it("refreshes the open Trade when the other participant accepts and locks", async () => {
    clerkState("signed-in")
    let gets = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = new URL(String(input)).pathname
        // The editable side's Collection and entry reads need real
        // envelopes; only the Trade GET changes state.
        if (path === "/collections")
          return new Response(
            JSON.stringify({
              data: [{ id: "collection-1", title: "Binder" }],
            }),
            { headers: { "content-type": "application/json" } }
          )
        if (path === "/collections/collection-1/entries")
          return new Response(
            JSON.stringify({
              data: [{ card: pikachu, quantity: 1 }],
              meta: { total: 1, page: 1, limit: 100 },
            }),
            { headers: { "content-type": "application/json" } }
          )
        gets += 1
        const data =
          path === TRADE_PATH && gets > 1
            ? tradeView({
                status: "locked",
                isParticipant: true,
                isOwner: true,
                otherName: "Misty",
                accepted: true,
                otherAccepted: true,
                revision: "2026-04-05T00:00:00Z",
              })
            : tradeView({
                status: "negotiating",
                isParticipant: true,
                isOwner: true,
                otherName: "Misty",
                revision: "2026-04-04T00:00:00Z",
              })
        return new Response(JSON.stringify({ data }), {
          headers: { "content-type": "application/json" },
        })
      })
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    await renderTradePage()
    expect(await screen.findByText("Negotiating")).toBeTruthy()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })

    expect(await screen.findByText("Locked")).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Accept the Trade" })
    ).toBeNull()
    expect(screen.getAllByText("Accepted the deal.")).toHaveLength(2)
  })

  it("shows the not-found view when a poll returns 404 for a cancelled Trade", async () => {
    clerkState("signed-in")
    let gets = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = new URL(String(input)).pathname
        if (path === "/collections")
          return new Response(
            JSON.stringify({
              data: [{ id: "collection-1", title: "Binder" }],
            }),
            { headers: { "content-type": "application/json" } }
          )
        if (path === "/collections/collection-1/entries")
          return new Response(
            JSON.stringify({
              data: [{ card: pikachu, quantity: 1 }],
              meta: { total: 1, page: 1, limit: 100 },
            }),
            { headers: { "content-type": "application/json" } }
          )
        gets += 1
        // The loader's read sees the live Trade; every later read — the
        // poll — sees it cancelled, which the API answers as the shared
        // not-found.
        const missing = path === TRADE_PATH && gets > 1
        return new Response(
          JSON.stringify(
            missing
              ? { code: "trade_not_found" }
              : {
                  data: tradeView({
                    status: "negotiating",
                    isParticipant: true,
                    isOwner: true,
                    otherName: "Misty",
                  }),
                }
          ),
          {
            status: missing ? 404 : 200,
            headers: { "content-type": "application/json" },
          }
        )
      })
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    await renderTradePage()
    expect(await screen.findByText("Negotiating")).toBeTruthy()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })

    // The poll's 404 reran the loader, whose fresh read also answers 404,
    // so the page shows the not-found view.
    expect(
      await screen.findByRole("heading", { name: "Trade not found" })
    ).toBeTruthy()
    expect(screen.queryByText("Negotiating")).toBeNull()
  })

  it("refreshes when the other participant accepts while the offer revision is unchanged", async () => {
    clerkState("signed-in")
    let gets = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = new URL(String(input)).pathname
        if (path === "/collections")
          return new Response(
            JSON.stringify({
              data: [{ id: "collection-1", title: "Binder" }],
            }),
            { headers: { "content-type": "application/json" } }
          )
        if (path === "/collections/collection-1/entries")
          return new Response(
            JSON.stringify({
              data: [{ card: pikachu, quantity: 1 }],
              meta: { total: 1, page: 1, limit: 100 },
            }),
            { headers: { "content-type": "application/json" } }
          )
        gets += 1
        // Revision stays put: acceptance and status move without an offer
        // edit, which the offer-only revision cannot see.
        const data =
          path === TRADE_PATH && gets > 1
            ? tradeView({
                status: "locked",
                isParticipant: true,
                isOwner: true,
                otherName: "Misty",
                accepted: true,
                otherAccepted: true,
                revision: "2026-04-04T00:00:00Z",
              })
            : tradeView({
                status: "negotiating",
                isParticipant: true,
                isOwner: true,
                otherName: "Misty",
                accepted: true,
                revision: "2026-04-04T00:00:00Z",
              })
        return new Response(JSON.stringify({ data }), {
          headers: { "content-type": "application/json" },
        })
      })
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    await renderTradePage()
    expect(await screen.findByText("Waiting on Misty to accept.")).toBeTruthy()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })

    expect(await screen.findByText("Locked")).toBeTruthy()
    expect(screen.getAllByText("Accepted the deal.")).toHaveLength(2)
    expect(
      screen.queryByRole("button", { name: "Accept the Trade" })
    ).toBeNull()
  })

  it("updates short items when availability changes without a new revision", async () => {
    clerkState("signed-in")
    let available = 2
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            JSON.stringify({
              data: tradeView({
                status: "locked",
                isParticipant: true,
                isOwner: true,
                otherName: "Misty",
                ownerItems: [
                  tradeItem("item-1", 2, { available, short: available < 2 }),
                ],
              }),
            }),
            { headers: { "content-type": "application/json" } }
          )
      )
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    await renderTradePage()
    expect(
      await screen.findByRole("button", { name: "Confirm handover" })
    ).toBeTruthy()
    expect(screen.queryByText("only 1 of 2 available")).toBeNull()

    available = 1
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })
    expect(await screen.findByText("only 1 of 2 available")).toBeTruthy()

    available = 2
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })
    await waitFor(() =>
      expect(screen.queryByText("only 1 of 2 available")).toBeNull()
    )
  })

  it("does not repeat route reads when a refresh is newer than the last poll", async () => {
    clerkState("signed-in")
    let gets = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        if (new URL(String(input)).pathname !== TRADE_PATH)
          return new Response(JSON.stringify({ data: [] }))
        gets += 1
        return new Response(
          JSON.stringify({
            data: tradeView({
              status: "negotiating",
              isParticipant: true,
              isOwner: true,
              otherName: gets < 3 ? "Misty" : "Brock",
            }),
          }),
          { headers: { "content-type": "application/json" } }
        )
      })
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    const { router } = await renderTradePage()
    expect(
      await screen.findByRole("heading", { name: "Misty", level: 1 })
    ).toBeTruthy()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000)
    })
    await waitFor(() => expect(gets).toBe(2))

    await act(async () => {
      await router.invalidate()
    })
    expect(
      await screen.findByRole("heading", { name: "Brock", level: 1 })
    ).toBeTruthy()
    await new Promise((resolve) => setTimeout(resolve, 100))
    expect(gets).toBe(3)
  })

  it("does not poll a Trade the viewer is not part of", async () => {
    clerkState("guest")
    let gets = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        gets += 1
        return new Response(
          JSON.stringify({ data: tradeView({ status: "negotiating" }) }),
          { headers: { "content-type": "application/json" } }
        )
      })
    )
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    await renderTradePage()
    expect(await screen.findByText("Negotiating")).toBeTruthy()
    expect(screen.getByRole("navigation", { name: "Breadcrumb" })).toBeTruthy()
    expect(screen.queryByRole("link", { name: "Trades" })).toBeNull()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(20_000)
    })
    expect(gets).toBe(1)
  })

  it("shows who still has to accept on each side", async () => {
    clerkState("signed-in")
    stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: false,
            otherName: "Misty",
          }),
        },
      },
    })
    await renderTradePage()

    // The viewer holds the second seat: their own card waits on them, the
    // owner's card waits on Ash.
    expect(await screen.findByText("Waiting on you to accept.")).toBeTruthy()
    expect(screen.getByText("Waiting on Ash Ketchum to accept.")).toBeTruthy()
    expect(screen.queryByText("Accepted the deal.")).toBeNull()
  })

  it("tells the side that already accepted who the Trade waits on", async () => {
    clerkState("signed-in")
    stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "negotiating",
            isParticipant: true,
            isOwner: true,
            otherName: "Misty",
            accepted: true,
            waitingOnOther: true,
          }),
        },
      },
    })
    await renderTradePage()

    expect(await screen.findByText(/Waiting on Misty to accept\./)).toBeTruthy()
    expect(
      screen.queryByRole("button", { name: "Accept the Trade" })
    ).toBeNull()
  })

  it("freezes the Trade once locked: no accept control and no item edits", async () => {
    clerkState("signed-in")
    stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "locked",
            isParticipant: true,
            isOwner: true,
            otherName: "Misty",
            accepted: true,
            otherAccepted: true,
            ownerItems: [tradeItem("item-1", 2, { available: 1, short: true })],
            otherItems: [tradeItem("item-2", 3)],
          }),
        },
      },
    })
    await renderTradePage()

    expect(await screen.findByText("Locked")).toBeTruthy()
    expect(screen.getAllByText("Accepted the deal.")).toHaveLength(2)
    expect(
      screen.queryByRole("button", { name: "Accept the Trade" })
    ).toBeNull()
    expect(screen.queryByRole("link", { name: "Add Card" })).toBeNull()
    expect(screen.queryByRole("button", { name: /Remove Pikachu/ })).toBeNull()
  })

  it("marks a Trade Item that went short with what is actually available", async () => {
    clerkState("signed-in")
    stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "locked",
            isParticipant: true,
            isOwner: true,
            otherName: "Misty",
            ownerItems: [
              tradeItem("item-1", 2, { available: 1, short: true }),
              tradeItem("item-2", 3, { available: 3, short: false }),
            ],
            otherItems: [tradeItem("item-3", 1, { available: 0, short: true })],
          }),
        },
      },
    })
    await renderTradePage()

    // Each side's marker names the offered quantity beside what remains;
    // a satisfied item carries none.
    expect(await screen.findByText("only 1 of 2 available")).toBeTruthy()
    expect(screen.getByText("none of 1 available")).toBeTruthy()
    expect(screen.getAllByText(/of \d+ available/)).toHaveLength(2)
    expect(screen.getAllByText("Pikachu × 3")).toHaveLength(1)
  })

  it("offers a Guest sign-in that returns to the Trade when the read is missing", async () => {
    clerkState("guest")
    stubTradeApi({
      get: { status: 404, body: { code: "trade_not_found" } },
    })
    await renderTradePage()

    expect(
      await screen.findByRole("heading", { name: "Trade not found" })
    ).toBeTruthy()
    const link = screen.getByRole("link", { name: "Sign in" })
    expect(link.getAttribute("href")).toContain(
      `redirect=${encodeURIComponent(PAGE)}`
    )
  })

  it("shows a signed-in reader the same not-found with no sign-in link", async () => {
    clerkState("signed-in")
    stubTradeApi({
      get: { status: 404, body: { code: "trade_not_found" } },
    })
    await renderTradePage()

    expect(
      await screen.findByRole("heading", { name: "Trade not found" })
    ).toBeTruthy()
    expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull()
  })

  it("hides Invite from an owner once the Trade is no longer open", async () => {
    clerkState("signed-in")
    stubTradeApi({
      get: {
        status: 200,
        body: {
          data: tradeView({
            status: "executed",
            isParticipant: true,
            isOwner: true,
            otherName: "Misty",
            inboxId: "inbox-1",
            ownerItems: [tradeItem("item-1", 2)],
            otherItems: [tradeItem("item-2", 3)],
          }),
        },
      },
    })
    await renderTradePage()

    expect(
      await screen.findByRole("heading", { name: "Misty", level: 1 })
    ).toBeTruthy()
    expect(screen.getByText("Executed")).toBeTruthy()
    expect(screen.getByText("The exchange is complete.")).toBeTruthy()
    expect(screen.getByRole("heading", { name: "You", level: 2 })).toBeTruthy()
    expect(
      screen.getByRole("heading", { name: "Misty", level: 2 })
    ).toBeTruthy()
    expect(
      screen.getByRole("link", { name: "View your Trade Inbox" })
    ).toBeTruthy()
    expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Invite" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Share" })).toBeNull()
  })
})

function fakeClerk(sessionId: string | null): ClerkLike & {
  emit: (id: string | null) => void
} {
  const listeners = new Set<Parameters<ClerkLike["addListener"]>[0]>()
  return {
    session: sessionId ? { id: sessionId, getToken: async () => "jwt" } : null,
    addListener(callback) {
      listeners.add(callback)
      callback({ session: this.session })
      return () => listeners.delete(callback)
    },
    emit(id) {
      this.session = id ? { id, getToken: async () => "jwt" } : null
      for (const callback of listeners) callback({ session: this.session })
    },
    signOut: async () => {},
  }
}

describe("Trade loader", () => {
  it("drops a response even when the session switched away and back before it arrived", async () => {
    const clerk = fakeClerk("sess_1")
    clerkAuth.publish(clerk)
    let gets = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        gets += 1
        if (gets === 1) {
          clerk.emit("sess_2")
          clerk.emit("sess_1")
        }
        return new Response(
          JSON.stringify(
            gets === 1 ? { data: tradeView() } : { code: "trade_not_found" }
          ),
          { status: gets === 1 ? 200 : 404 }
        )
      })
    )
    // SAFETY: the loader only reads queryClient and slug.
    const loader = Route.options.loader as any
    const result = await loader({
      context: {
        queryClient: new QueryClient({
          defaultOptions: { queries: { retry: false } },
        }),
      },
      params: { slug: "trade-1" },
    })

    expect(result).toMatchObject({ trade: "missing" })
  })

  it.each(["sess_3", "sess_1"])(
    "rejects the retry too when the session changes again to %s",
    async (lastSession) => {
      const clerk = fakeClerk("sess_1")
      clerkAuth.publish(clerk)
      let gets = 0
      vi.stubGlobal(
        "fetch",
        vi.fn(async () => {
          gets += 1
          clerk.emit(gets === 1 ? "sess_2" : lastSession)
          return new Response(JSON.stringify({ data: tradeView() }))
        })
      )
      // SAFETY: the loader only reads queryClient and slug.
      const loader = Route.options.loader as any
      const result = await loader({
        context: {
          queryClient: new QueryClient({
            defaultOptions: { queries: { retry: false } },
          }),
        },
        params: { slug: "trade-1" },
      })

      expect(gets).toBe(2)
      expect(result).toMatchObject({ trade: null })
    }
  )

  it("reads again when the session changed while the request was in flight", async () => {
    clerkAuth.publish(fakeClerk("sess_1"))
    const queryClient = new QueryClient()
    let gets = 0
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        gets += 1
        // The session is replaced while this answer is still on its way.
        if (gets === 1) clerkAuth.publish(fakeClerk("sess_2"))
        return new Response(
          JSON.stringify(
            gets === 1 ? { data: tradeView() } : { code: "trade_not_found" }
          ),
          {
            status: gets === 1 ? 200 : 404,
            headers: { "content-type": "application/json" },
          }
        )
      })
    )

    // SAFETY: the loader only reads `context.queryClient` and `params.slug`.
    const loader = Route.options.loader as any
    const result = await loader({
      context: { queryClient },
      params: { slug: "trade-1" },
    })

    expect(gets).toBe(2)
    expect(result).toMatchObject({ trade: "missing" })
  })

  it("keeps the title generic while the new session reload is pending", () => {
    const sessionVersion = clerkAuth.currentSessionVersion()
    const loaderData = {
      sessionVersion,
      trade: tradeView({
        status: "negotiating",
        isOwner: true,
        isParticipant: true,
        otherName: "Misty",
      }),
    }
    // SAFETY: the route head only reads loaderData and the session version.
    const head = Route.options.head as any
    const title = () => head({ loaderData }).meta[0].title

    expect(title()).toBe("Misty · Cardstack")

    clerkAuth.publish(fakeClerk("sess_2"))

    expect(title()).toBe("Trade · Cardstack")
  })
})
