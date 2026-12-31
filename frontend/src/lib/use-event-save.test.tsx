import { act, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import {
  CreateEventBody,
  CreateEventResponse,
} from "@/generated/endpoints/events/events.zod"
import { clerkAuth } from "@/lib/clerk-auth"
import { useEventSave } from "./use-event-save"

const original = {
  creationKey: "original-key",
  name: "League",
  date: "2026-06-01",
  deckId: "deck-1",
}
const corrected = {
  ...original,
  creationKey: "corrected-key",
  name: "Corrected Event",
}
const saved = {
  id: "event-1",
  name: "League",
  createdAt: "2026-06-01T00:00:00Z",
  date: "2026-06-01",
  deck: { id: "deck-1", displayName: "Deck", keyPokemon: [], nameOverride: "" },
  playedGameCount: 0,
  roundCount: 0,
  rounds: [],
  version: 1,
}
const storageKey = "cardstack:event-save:v1:session-a:new-event"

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

function setup(
  request = vi.fn<
    (input: typeof original) => Promise<{ status: number; data: unknown }>
  >()
) {
  const onSaved = vi.fn()
  const hook = renderHook(() =>
    useEventSave({
      name: "new-event",
      schema: CreateEventBody,
      responseSchema: CreateEventResponse,
      request,
      onSaved,
    })
  )
  return { ...hook, request, onSaved }
}

it("does not send a competing attempt or clear another pending save", async () => {
  let resolve!: (response: { status: number; data: unknown }) => void
  const hook = setup(
    vi.fn(
      () =>
        new Promise<{ status: number; data: unknown }>((done) => {
          resolve = done
        })
    )
  )
  let pending!: Promise<void>
  act(() => {
    pending = hook.result.current.save(original)
    void hook.result.current.save(corrected)
  })
  expect(hook.request).toHaveBeenCalledExactlyOnceWith(original)
  sessionStorage.setItem(storageKey, JSON.stringify(corrected))
  await act(async () => {
    resolve({ status: 201, data: { data: saved } })
    await pending
  })
  expect(hook.onSaved).toHaveBeenCalledExactlyOnceWith(saved, "")
  expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(corrected)
})

it.each([
  { status: 202, data: { data: saved } },
  { status: 204, data: { data: saved } },
  { status: 400, data: { code: "validation_failed" } },
  { status: 200, data: {} },
  { status: 201, data: { data: {} } },
  { status: 200, data: { data: { id: "event-1" } } },
  { status: 201, data: null },
  { status: 200, data: { data: null } },
  { status: 201, data: { data: "not a record" } },
  { status: 201, data: { data: [] } },
])("keeps an unconfirmed response locked: $status $data", async (response) => {
  const hook = setup()
  hook.request.mockResolvedValueOnce(response)
  await act(() => hook.result.current.save(original))
  expect(hook.onSaved).not.toHaveBeenCalled()
  expect(hook.result.current.locked).toBe(true)
  expect(hook.result.current.error).toContain("Save was not confirmed")
  expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(original)
})

it.each([200, 201])(
  "accepts and unwraps a confirmed HTTP %s save",
  async (status) => {
    const hook = setup()
    hook.request.mockResolvedValueOnce({ status, data: { data: saved } })
    await act(() => hook.result.current.save(original))
    expect(hook.onSaved).toHaveBeenCalledExactlyOnceWith(saved, "")
    expect(hook.result.current.locked).toBe(false)
    expect(sessionStorage.getItem(storageKey)).toBeNull()
  }
)

beforeEach(() => {
  sessionStorage.clear()
  publishSession("session-a")
})
afterEach(() => {
  vi.restoreAllMocks()
  clerkAuth.publish(null)
})

it("retries the exact attempted payload after an unknown response and a remount", async () => {
  const first = setup()
  first.request.mockRejectedValueOnce(new Error("Response lost"))
  await act(() => first.result.current.save(original))
  expect(first.result.current.locked).toBe(true)
  first.unmount()

  const retry = setup()
  retry.request.mockResolvedValueOnce({ status: 201, data: { data: saved } })
  expect(retry.result.current.restored).toEqual(original)
  await act(() => retry.result.current.retry())
  expect(retry.request.mock.calls[0]?.[0]).toEqual(original)
  expect(retry.onSaved).toHaveBeenCalledOnce()
  expect(sessionStorage.getItem(storageKey)).toBeNull()
})

it("permits a new payload and key only after a confirmed input rejection", async () => {
  const hook = setup()
  hook.request.mockResolvedValueOnce({
    status: 400,
    data: {
      code: "match_input_rejected",
      detail: "Delete Game 3 before correcting this result.",
    },
  })
  await act(() => hook.result.current.save(original))
  expect(hook.result.current.error).toContain(
    "Delete Game 3 before correcting this result."
  )
  expect(hook.result.current.locked).toBe(false)
  expect(sessionStorage.getItem(storageKey)).toBeNull()
  hook.request.mockResolvedValueOnce({ status: 201, data: { data: saved } })
  await act(() => hook.result.current.save(corrected))
  expect(hook.request.mock.calls[1]?.[0]).toEqual(corrected)
  expect(hook.onSaved).toHaveBeenCalledOnce()
})

it.each(["session change", "unmount"])(
  "ignores a late save after %s without clearing recovery storage",
  async (change) => {
    let resolve!: (response: { status: number; data: unknown }) => void
    const request = vi.fn<
      (input: typeof original) => Promise<{ status: number; data: unknown }>
    >(
      () =>
        new Promise((done) => {
          resolve = done
        })
    )
    const hook = setup(request)
    let save!: Promise<void>
    act(() => {
      save = hook.result.current.save(original)
    })
    if (change === "session change") act(() => publishSession("session-b"))
    else hook.unmount()
    await act(async () => {
      resolve({ status: 201, data: { data: saved } })
      await save
    })
    expect(hook.onSaved).not.toHaveBeenCalled()
    expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(original)
  }
)

it.each(["read", "write"])(
  "sends nothing when storage %s fails",
  async (operation) => {
    vi.spyOn(
      Storage.prototype,
      operation === "read" ? "getItem" : "setItem"
    ).mockImplementation(() => {
      throw new Error("Storage unavailable")
    })
    const hook = setup()
    await act(() => hook.result.current.save(original))
    expect(hook.request).not.toHaveBeenCalled()
    expect(hook.result.current.error).toContain(
      operation === "read" ? "Could not read" : "Could not keep"
    )
  }
)

it("reports a confirmed save even if cleanup fails", async () => {
  const hook = setup()
  hook.request.mockResolvedValueOnce({ status: 201, data: { data: saved } })
  vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
    throw new Error("Storage unavailable")
  })
  await act(() => hook.result.current.save(original))
  expect(hook.result.current.locked).toBe(true)
  expect(hook.onSaved).toHaveBeenCalledWith(
    saved,
    expect.stringContaining("Saved, but")
  )
})

it("keeps a rejected payload locked if cleanup fails", async () => {
  const hook = setup()
  hook.request.mockResolvedValueOnce({
    status: 400,
    data: { code: "match_input_rejected" },
  })
  vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
    throw new Error("Storage unavailable")
  })
  await act(() => hook.result.current.save(original))
  expect(hook.result.current.locked).toBe(true)
  expect(hook.onSaved).not.toHaveBeenCalled()
})

it.each([404, 409])(
  "keeps a draft after HTTP %s until explicit discard",
  async (status) => {
    const first = setup()
    first.request.mockResolvedValueOnce({ status, data: {} })
    await act(() => first.result.current.save(original))
    expect(first.result.current.conflict).toBe(true)
    await act(() => first.result.current.retry())
    expect(first.request).toHaveBeenCalledOnce()
    first.unmount()
    const reopened = setup()
    expect(reopened.result.current.restored).toEqual(original)
    const onDiscard = vi.fn()
    act(() => reopened.result.current.discard(onDiscard))
    expect(onDiscard).toHaveBeenCalledOnce()
    expect(sessionStorage.getItem(storageKey)).toBeNull()
  }
)

it("does not replace another pending save", async () => {
  const hook = setup()
  sessionStorage.setItem(storageKey, JSON.stringify(original))
  await act(() => hook.result.current.save(corrected))
  expect(hook.request).not.toHaveBeenCalled()
  expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(original)
})
