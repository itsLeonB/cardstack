import { act, renderHook, waitFor } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import type { ReactNode } from "react"
import { afterEach, expect, it, vi } from "vitest"
import { clerkAuth } from "@/lib/clerk-auth"
import { useDecks } from "./decks"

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

it("hides private Decks on a session change and rejects a late read", async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
  const response = (name: string) => ({
    status: 200 as const,
    data: {
      data: [
        { id: "deck-1", displayName: name, nameOverride: name, keyPokemon: [] },
      ],
    },
  })
  const wireResponse = (name: string) => Response.json(response(name).data)
  const read = vi.fn<typeof fetch>()
  vi.stubGlobal("fetch", read)
  read.mockResolvedValueOnce(wireResponse("Owner A"))
  publishSession("session-a")
  const { result, unmount } = renderHook(useDecks, { wrapper })
  await waitFor(() =>
    expect(result.current.data).toMatchObject(response("Owner A"))
  )

  let finishOld!: (value: Response) => void
  let finishNew!: (value: Response) => void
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
  await act(async () => finishOld(wireResponse("Late Owner A")))
  expect(result.current.data).toBeUndefined()
  await act(async () => finishNew(wireResponse("Owner B")))
  await waitFor(() =>
    expect(result.current.data).toMatchObject(response("Owner B"))
  )
  unmount()
  client.clear()
})
