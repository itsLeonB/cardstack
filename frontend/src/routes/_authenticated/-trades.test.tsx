import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { afterEach, expect, it, vi } from "vitest"
import { toast } from "sonner"
import { createAuthLostHandler, SESSION_EXPIRED_MESSAGE } from "@/lib/auth-lost"
import { rearmAuthLost, setOnAuthLost, setTokenGetter } from "@/lib/http"
import { Route } from "./trades"

afterEach(() => {
  cleanup()
  setTokenGetter(null)
  setOnAuthLost(null)
  rearmAuthLost()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it.each([
  ["Start a Trade", true],
  ["Cancel", true],
  ["Start a Trade", false],
  ["Cancel", false],
] as const)(
  "reports one failure for %s (session expired: %s)",
  async (name, expired) => {
    const client = new QueryClient()
    let finishSignOut!: (value: void) => void
    const signOut = new Promise<void>((resolve) => {
      finishSignOut = resolve
    })
    const notice = vi.spyOn(toast, "error")
    if (expired)
      setTokenGetter(async ({ skipCache } = {}) => ({
        token: skipCache ? "fresh" : "old",
        sessionId: "one",
      }))
    setOnAuthLost(
      createAuthLostHandler(client, {
        endSession: () => signOut,
        attemptedPath: () => "/trades",
        redirectToLogin: vi.fn(),
      })
    )
    vi.stubGlobal(
      "fetch",
      async (_url: RequestInfo | URL, init?: RequestInit) =>
        init?.method === "GET"
          ? Response.json({
              data: [
                {
                  id: "1",
                  slug: "swap",
                  status: "negotiating",
                  createdAt: "2026-01-01T00:00:00Z",
                },
              ],
            })
          : Response.json({ detail: "Action refused" }, { status: 401 })
    )
    const router = createRouter({
      routeTree: createRootRoute({ component: Route.options.component }),
      history: createMemoryHistory(),
    })
    await router.load()
    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    )
    fireEvent.click(await screen.findByRole("button", { name }))
    await waitFor(() => {
      expect(notice).toHaveBeenCalledWith(
        expired ? SESSION_EXPIRED_MESSAGE : "Action refused"
      )
      expect(client.isMutating()).toBe(0)
    })
    expect(notice).toHaveBeenCalledTimes(1)
    finishSignOut()
  }
)
