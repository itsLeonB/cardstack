import { act, renderHook, waitFor } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import type { ReactNode } from "react"
import { afterEach, expect, it, vi } from "vitest"
import { clerkAuth } from "@/lib/clerk-auth"
import {
  useMatchDeckChoices,
  usePlayedMatch,
  usePlayedMatches,
} from "./played-matches"

function publishSession(id: string) {
  clerkAuth.publish({
    session: { id, getToken: async () => "token" },
    addListener: (listener) => {
      listener({ session: { id } })
      return () => {}
    },
    signOut: async () => {},
  })
}

afterEach(() => {
  clerkAuth.publish(null)
  vi.unstubAllGlobals()
})

it.each([
  ["history", () => usePlayedMatches(1)],
  ["details", () => usePlayedMatch("match-1")],
  ["Deck choices", () => useMatchDeckChoices()],
] as const)(
  "hides Match %s on account change and rejects a late response",
  async (_name, useRead) => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    )
    const wire = (owner: string) =>
      Response.json({
        data: [{ id: owner }],
        meta: { page: 1, limit: 24, total: 1 },
      })
    const read = vi.fn<typeof fetch>()
    vi.stubGlobal("fetch", read)
    read.mockResolvedValueOnce(wire("owner-a"))
    publishSession("session-a")
    const { result, unmount } = renderHook(
      () => {
        const query = useRead()
        return { data: query.data, refetch: query.refetch }
      },
      { wrapper }
    )
    await waitFor(() =>
      expect(JSON.stringify(result.current.data)).toContain("owner-a")
    )
    let finishOld!: (response: Response) => void
    let finishNew!: (response: Response) => void
    read.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishOld = resolve
        })
    )
    read.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishNew = resolve
        })
    )
    act(() => {
      void result.current.refetch()
    })
    await waitFor(() => expect(finishOld).toBeTypeOf("function"))
    act(() => publishSession("session-b"))
    await waitFor(() => expect(finishNew).toBeTypeOf("function"))
    expect(result.current.data).toBeUndefined()
    await act(async () => finishOld(wire("late-owner-a")))
    expect(result.current.data).toBeUndefined()
    await act(async () => finishNew(wire("owner-b")))
    await waitFor(() =>
      expect(JSON.stringify(result.current.data)).toContain("owner-b")
    )
    expect(JSON.stringify(result.current.data)).not.toContain("owner-a")
    unmount()
    client.clear()
  }
)
